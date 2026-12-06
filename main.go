package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const gitTimeout = 3 * time.Minute

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

type limitWriter struct {
	remaining int64
	w         io.Writer
}

func (l *limitWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > l.remaining {
		return 0, errors.New("expanded size limit exceeded")
	}
	l.remaining -= int64(len(b))
	return l.w.Write(b)
}

const usage = `skillhub [--home DIR] [--json] COMMAND [ARGS]

Quick setup:
setup [--port N] [--url URL] [--no-tailscale] [--no-service]
                                 Set up this machine as the registry and print invites
invite [--read|--write] [--url URL]
                                 Print invites (one-line install commands) for new machines
join [INVITE] [--no-service]     Connect using an invite (else $SKILLHUB_INVITE, else stdin)
update [--check]                 Install the latest release and restart services

Manual setup and operation:
init [--server] [URL]            Initialize private configuration and credentials
serve                            Run the authoritative registry
daemon                           Subscribe and synchronize continuously
sync                             Reconcile once (including provider paths)
status | doctor                  Inspect local state or check server and provider health
add KIND PATH [--copy]           Add a provider instance's skills directory
create NAME DESCRIPTION          Create a new draft and return its path
edit NAME                        Open an existing draft or stage the current version
validate NAME | publish NAME     Validate the draft or explicitly publish it
rebase NAME CURRENT_REV          Acknowledge a reconciled draft's new base
import DIRECTORY                 Stage a local skill
import HTTPS_GIT_URL [SUBDIR]    Stage a skill from a repository's default branch
list [--remote]                  Show installed or published skills
search QUERY [--remote]          Search installed (or published) names and descriptions
read NAME [REV]                  Read a cached skill or a historical version
history NAME                     List versions including deletions
delete NAME CURRENT_REV          Delete using a version precondition
rollback NAME REV CURRENT_REV    Publish a previous version as a new revision
install-service daemon|serve     Install automatic user startup
version                          Print the build version
help                             Show this reference`

func syntax(s string) error { return fail(400, s+" (see skillhub help)") }
func number(s string) (uint64, error) {
	n, e := strconv.ParseUint(s, 10, 64)
	if e != nil {
		return 0, syntax("expected a revision number")
	}
	return n, nil
}
func serve(ctx context.Context, c Config) error {
	if e := private(c.file("tokens.json")); e != nil {
		return e
	}
	var k credentials
	if e := readJSON(c.file("tokens.json"), &k); e != nil {
		return e
	}
	host, _, e := net.SplitHostPort(c.Listen)
	if e != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("listen must be a loopback IP and port")
	}
	r, e := openRegistry(c.file("registry"), k)
	if e != nil {
		return e
	}
	defer r.unlock()
	ln, e := net.Listen("tcp", c.Listen)
	if e != nil {
		return e
	}
	defer ln.Close()
	server := http.Server{Handler: r, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			server.Shutdown(stop)
		case <-done:
		}
	}()
	log.Printf("registry listening on %s", ln.Addr())
	e = server.Serve(ln)
	close(done)
	<-stopped
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}

// published is a new version plus whether this machine already installed it.
type published struct {
	Version
	Local string `json:"installed_here"`
}

// syncAfterChange applies a registry change to this machine right away, so the
// publisher does not depend on its own daemon. Failure leaves the daemon to catch up.
func (c Config) syncAfterChange(ctx context.Context) string {
	r, e := c.sync(ctx)
	switch {
	case e != nil:
		return "no: " + e.Error()
	case len(r.Conflicts) > 0:
		return "yes, with provider conflicts: " + strings.Join(r.Conflicts, "; ")
	}
	return "yes"
}

type reading struct {
	Name     string `json:"name"`
	Revision uint64 `json:"revision"`
	Path     string `json:"path,omitempty"`
	Content  string `json:"content"`
}

func (c Config) read(ctx context.Context, n string, rev uint64) (reading, error) {
	out := reading{Name: n, Revision: rev}
	if rev == 0 {
		unlock, err := locked(c.Home, "sync.lock", true)
		if err != nil {
			return out, err
		}
		defer unlock()
		m, e := c.local()
		if e != nil {
			return out, e
		}
		v := m.Skills[n]
		if v.Hash == "" {
			return out, fail(404, "skill is not cached; run sync or check the name")
		}
		out.Path = c.object(v)
		out.Revision = v.Revision
		b, e := readFile(filepath.Join(out.Path, "SKILL.md"), maxSkillMD)
		out.Content = string(b)
		return out, e
	}
	h, e := c.call(ctx, "GET", "skills/"+n+"/history", nil, nil, 32<<20)
	if e != nil {
		return out, e
	}
	var vs []Version
	if e = json.Unmarshal(h, &vs); e != nil {
		return out, e
	}
	for _, v := range vs {
		if v.Revision == rev && !v.Deleted {
			b, e := c.download(ctx, v)
			if e != nil {
				return out, e
			}
			tmp, e := os.MkdirTemp("", "skillhub-read-")
			if e != nil {
				return out, e
			}
			defer os.RemoveAll(tmp)
			if _, e = unpack(b, tmp, n); e != nil {
				return out, e
			}
			md, e := os.ReadFile(filepath.Join(tmp, "SKILL.md"))
			out.Content = string(md)
			return out, e
		}
	}
	return out, fail(404, "version not found")
}
func (c Config) status() (map[string]any, error) {
	m, e := c.local()
	if e != nil {
		return nil, e
	}
	roots, e := c.roots()
	if e != nil {
		return nil, e
	}
	s := syncResult{}
	if e = readJSON(c.file("last-sync.json"), &s); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	unlock, e := locked(c.Home, "daemon.lock", false)
	if e == nil {
		unlock()
	}
	return map[string]any{"version": version, "home": c.Home, "server": c.URL, "revision": m.Revision, "last_sync": s, "providers": roots, "daemon_running": e != nil}, nil
}
func (c Config) doctor(ctx context.Context) (any, error) {
	s, e := c.status()
	if e != nil {
		return nil, e
	}
	var problems []string
	roots, _ := c.roots()
	for root := range roots {
		if e = safeDirs(root, false); e != nil {
			problems = append(problems, e.Error())
		}
	}
	m, e := c.remote(ctx)
	if e != nil {
		problems = append(problems, e.Error())
	} else {
		s["server_revision"] = m.Revision
		if m.Revision != s["revision"] {
			problems = append(problems, "cache is behind server; run sync")
		}
	}
	local, e := c.local()
	if e != nil {
		return nil, e
	}
	l := ledger{}
	if e = readJSON(c.file("managed.json"), &l); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	for n, v := range local.Skills {
		if v.Deleted {
			continue
		}
		dir := c.object(v)
		if _, e := regular(filepath.Join(dir, "SKILL.md")); e != nil {
			problems = append(problems, e.Error())
		}
		for root := range roots {
			dst := filepath.Join(root, n)
			if !matches(dst, l[dst].Current, true) {
				problems = append(problems, "missing or altered provider entry: "+dst)
			}
		}
	}
	s["problems"] = problems
	if len(problems) > 0 {
		return s, fail(409, "doctor found problems")
	}
	return s, nil
}
func run(ctx context.Context, home string, args []string) (any, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		return usage, nil
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		return version, nil
	}
	cmd, a := args[0], args[1:]
	switch cmd {
	case "setup":
		return setup(ctx, home, a)
	case "join":
		return join(ctx, home, a, os.Stdin)
	case "update":
		return selfUpdate(ctx, home, a)
	}
	if cmd == "init" {
		raw := "http://127.0.0.1:8731"
		server := false
		hasURL := false
		for _, s := range a {
			if s == "--server" {
				server = true
			} else if !hasURL {
				raw = s
				hasURL = true
			} else {
				return nil, syntax("init [--server] [URL]")
			}
		}
		_, e := initConfig(home, raw, server, nil)
		return home, e
	}
	c, e := loadConfig(home)
	if e != nil {
		return nil, fmt.Errorf("load config (run init first): %w", e)
	}
	// Validate arity and names before constructing filesystem or API paths.
	arities := map[string][2]int{"serve": {0, 0}, "daemon": {0, 0}, "sync": {0, 0}, "status": {0, 0}, "doctor": {0, 0}, "create": {2, 2}, "edit": {1, 1}, "publish": {1, 1}, "validate": {1, 1}, "list": {0, 1}, "search": {1, 2}, "read": {1, 2}, "history": {1, 1}, "delete": {2, 2}, "rollback": {3, 3}, "rebase": {2, 2}, "import": {1, 2}, "add": {2, 3}, "install-service": {1, 1}, "invite": {0, 3}}
	bounds, ok := arities[cmd]
	if !ok || len(a) < bounds[0] || len(a) > bounds[1] {
		return nil, syntax("invalid command or argument count: " + cmd)
	}
	switch cmd {
	case "create", "edit", "validate", "publish", "read", "history", "delete", "rollback", "rebase":
		if !nameOK(a[0]) {
			return nil, syntax("invalid skill name")
		}
	}
	switch cmd {
	case "create", "edit", "validate", "publish", "rebase", "import", "add":
		unlock, e := locked(home, "cli.lock", true)
		if e != nil {
			return nil, e
		}
		defer unlock()
	}
	switch cmd {
	case "serve":
		return nil, serve(ctx, c)
	case "daemon":
		return nil, c.daemon(ctx)
	case "sync":
		r, e := c.sync(ctx)
		if e == nil && len(r.Conflicts) > 0 {
			e = fail(409, "provider conflicts; inspect listed paths")
		}
		return r, e
	case "status":
		return c.status()
	case "doctor":
		return c.doctor(ctx)
	case "install-service":
		return service(c, a[0])
	case "invite":
		return inviteCmd(c, a)
	case "create":
		return c.create(a[0], a[1])
	case "edit":
		return c.edit(ctx, a[0])
	case "publish":
		v, e := c.publishDraft(ctx, a[0])
		if e != nil {
			return nil, e
		}
		return published{Version: v, Local: c.syncAfterChange(ctx)}, nil
	case "validate":
		d, _, e := c.validated(a[0])
		return d, e
	case "import":
		sub := ""
		if len(a) == 2 {
			sub = a[1]
		}
		return c.importDraft(a[0], sub)
	case "rebase":
		n, e := number(a[1])
		if e != nil {
			return nil, e
		}
		d, e := c.draft(a[0])
		if e != nil {
			return nil, e
		}
		m, e := c.remote(ctx)
		if e != nil {
			return nil, e
		}
		if m.Skills[a[0]].Revision != n {
			return nil, fail(412, "current revision differs")
		}
		d.Base = n
		return d, saveJSON(c.file("staging", a[0], "base.json"), n, true)
	case "add":
		c, e = loadConfig(home)
		if e != nil {
			return nil, e
		}
		p := Provider{Kind: a[0], Path: a[1]}
		if len(a) == 3 {
			if a[2] != "--copy" {
				return nil, syntax("expected --copy")
			}
			p.Copy = true
		}
		root, e := p.root()
		if e != nil {
			return nil, e
		}
		if err := safeDirs(root, false); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, old := range c.Providers {
			other, _ := old.root()
			if other == root {
				return nil, fail(409, "provider root already configured")
			}
		}
		c.Providers = append(c.Providers, p)
		if _, e = c.roots(); e != nil {
			return nil, e
		}
		return p, saveJSON(c.file("config.json"), c, true)
	case "list", "search":
		var m Manifest
		flag := ""
		if cmd == "list" && len(a) == 1 {
			flag = a[0]
		} else if cmd == "search" && len(a) == 2 {
			flag = a[1]
		}
		if flag != "" && flag != "--remote" {
			return nil, syntax(cmd + " accepts --remote")
		}
		if flag != "" {
			m, e = c.remote(ctx)
		} else {
			m, e = c.local()
		}
		if e != nil {
			return nil, e
		}
		vs := []Version{}
		for _, v := range m.Skills {
			if !v.Deleted && (cmd == "list" || strings.Contains(strings.ToLower(v.Name+" "+v.Description), strings.ToLower(a[0]))) {
				vs = append(vs, v)
			}
		}
		sort.Slice(vs, func(i, j int) bool { return vs[i].Name < vs[j].Name })
		return vs, nil
	case "read":
		var rev uint64
		if len(a) == 2 {
			rev, e = number(a[1])
			if e != nil {
				return nil, e
			}
		}
		return c.read(ctx, a[0], rev)
	case "history", "rollback", "delete":
		method, path := "GET", "skills/"+a[0]
		var base *uint64
		if cmd == "history" {
			path += "/history"
		} else {
			n, e := number(a[len(a)-1])
			if e != nil {
				return nil, e
			}
			base = &n
			method = "DELETE"
			if cmd == "rollback" {
				r, e := number(a[1])
				if e != nil || r == 0 {
					return nil, syntax("invalid rollback revision")
				}
				path += "/rollback/" + a[1]
				method = "POST"
			}
		}
		b, e := c.call(ctx, method, path, nil, base, 32<<20)
		if e != nil {
			return nil, e
		}
		if method != "GET" {
			c.syncAfterChange(ctx)
		}
		return json.RawMessage(b), nil
	}
	return nil, syntax("unknown command")
}
func cli(ctx context.Context, args []string, out, errOut io.Writer) int {
	home, e := configHome()
	jsonMode := false
	var rest []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			jsonMode = true
		case "--home":
			if i+1 >= len(args) {
				e = syntax("--home needs a directory")
			} else {
				i++
				home, e = filepath.Abs(args[i])
			}
		default:
			rest = append(rest, args[i])
		}
	}
	var v any
	if e == nil {
		v, e = run(ctx, home, rest)
	}
	if e != nil {
		code := 1
		var p *problem
		if errors.As(e, &p) {
			switch p.Code {
			case 400:
				code = 2
			case 401, 403:
				code = 3
			case 409, 412, 428:
				code = 4
			case 404:
				code = 5
			}
		}
		if jsonMode {
			json.NewEncoder(errOut).Encode(map[string]any{"error": e.Error(), "code": code, "detail": v})
		} else {
			fmt.Fprintln(errOut, e)
			if v != nil {
				b, _ := json.MarshalIndent(v, "", "  ")
				fmt.Fprintln(errOut, string(b))
			}
		}
		return code
	}
	if v == nil {
		return 0
	}
	if !jsonMode {
		if t, ok := v.(interface{ Text() string }); ok {
			fmt.Fprint(out, t.Text())
			return 0
		}
		switch t := v.(type) {
		case string:
			fmt.Fprintln(out, t)
			return 0
		case reading:
			if t.Path != "" {
				fmt.Fprintln(out, t.Path)
			}
			fmt.Fprint(out, t.Content)
			return 0
		case draft:
			fmt.Fprintln(out, t.Path)
			return 0
		case []Version:
			for _, s := range t {
				fmt.Fprintf(out, "%s\t%d\t%s\n", s.Name, s.Revision, s.Description)
			}
			return 0
		}
	}
	enc := json.NewEncoder(out)
	if !jsonMode {
		enc.SetIndent("", "  ")
	}
	if e = enc.Encode(v); e != nil {
		return 1
	}
	return 0
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	os.Exit(cli(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
