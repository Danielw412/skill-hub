package main

// Streamlined onboarding: setup (registry host), invite, join (client) and
// update (self-update from GitHub Releases).

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const invitePrefix = "skh1_"

// Release source. Variables so tests (and forks, via SKILLHUB_REPO) can redirect them.
var (
	releaseRepo = "Danielw412/skill-hub"
	githubAPI   = "https://api.github.com"
	githubWeb   = "https://github.com"
	// smokeTest runs a downloaded binary before it replaces the current one.
	smokeTest = func(path, tag string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, e := exec.CommandContext(ctx, path, "version").Output()
		if e != nil {
			return fmt.Errorf("downloaded binary does not run: %w", e)
		}
		if got := strings.TrimSpace(string(out)); got != tag {
			return fmt.Errorf("downloaded binary reports version %q, expected %q", got, tag)
		}
		return nil
	}
	ghClient = &http.Client{Timeout: 5 * time.Minute}
	tagRE    = regexp.MustCompile(`^v[0-9A-Za-z.+-]{1,64}$`)
)

func repo() string {
	if r := os.Getenv("SKILLHUB_REPO"); r != "" {
		return r
	}
	return releaseRepo
}

// An invite carries everything a client needs: the registry URL and one token.
type invite struct {
	URL   string `json:"url"`
	Read  string `json:"read,omitempty"`
	Write string `json:"write,omitempty"`
}

func encodeInvite(v invite) string {
	b, _ := json.Marshal(v)
	return invitePrefix + base64.RawURLEncoding.EncodeToString(b)
}
func decodeInvite(s string) (invite, error) {
	var v invite
	if len(s) > 16384 {
		return v, fail(400, "invite too long")
	}
	// Keep only the invite alphabet. This tolerates line wraps from copy and paste,
	// byte-order marks and UTF-16 NULs that some shells add when piping text.
	s = strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, s)
	if !strings.HasPrefix(s, invitePrefix) || len(s) > 4096 {
		return v, fail(400, "not a SkillHub invite (expected skh1_...); run `skillhub invite` on the registry host")
	}
	b, e := base64.RawURLEncoding.DecodeString(s[len(invitePrefix):])
	if e == nil {
		e = decodeStrict(b, &v)
	}
	if e != nil {
		return v, fail(400, "damaged invite; copy it again")
	}
	if e = validURL(v.URL); e != nil {
		return v, fail(400, e.Error())
	}
	if (v.Read == "") == (v.Write == "") || len(v.Read+v.Write) < 32 {
		return v, fail(400, "invite must carry exactly one token")
	}
	return v, nil
}

func installCommands(code string) (linux, windows string) {
	base := githubWeb + "/" + repo() + "/releases/latest/download/"
	return "curl -fsSL " + base + "install.sh | sh -s -- " + code,
		"$env:SKILLHUB_INVITE='" + code + "'; irm " + base + "install.ps1 | iex"
}

type invitation struct {
	Role    string `json:"role"`
	Code    string `json:"code"`
	Linux   string `json:"linux"`
	Windows string `json:"windows"`
}

func invitations(c Config, which string) ([]invitation, error) {
	if c.PublicURL == "" {
		return nil, fail(400, "no public URL recorded; run `skillhub invite --url https://HOST:PORT` or `skillhub setup`")
	}
	var k credentials
	if e := private(c.file("tokens.json")); e != nil {
		return nil, e
	}
	if e := readJSON(c.file("tokens.json"), &k); e != nil {
		return nil, e
	}
	var out []invitation
	for _, role := range []string{"read", "write"} {
		if which != "" && which != role {
			continue
		}
		v := invite{URL: c.PublicURL}
		if role == "read" {
			v.Read = k.Read
		} else {
			v.Write = k.Write
		}
		if v.Read+v.Write == "" {
			return nil, fmt.Errorf("tokens.json has no %s token; run invite on the registry host", role)
		}
		code := encodeInvite(v)
		l, w := installCommands(code)
		out = append(out, invitation{role, code, l, w})
	}
	return out, nil
}

type invites struct {
	URL     string       `json:"url"`
	Invites []invitation `json:"invites"`
	Notes   []string     `json:"notes,omitempty"`
	Heading string       `json:"-"`
}

func (v invites) Text() string {
	var b strings.Builder
	if v.Heading != "" {
		b.WriteString(v.Heading + "\n\n")
	}
	for _, n := range v.Notes {
		b.WriteString("Note: " + n + "\n")
	}
	if len(v.Notes) > 0 {
		b.WriteString("\n")
	}
	for _, i := range v.Invites {
		title := "Connect a machine that receives skills (read-only):"
		if i.Role == "write" {
			title = "Connect a machine that can also create and publish skills:"
		}
		fmt.Fprintf(&b, "%s\n  Linux:    %s\n  Windows:  %s\n\n", title, i.Linux, i.Windows)
	}
	if len(v.Invites) > 0 {
		b.WriteString("Invites contain access tokens. Share them only over a private channel.\nShow them again with `skillhub invite`.\n")
	}
	return b.String()
}

func inviteCmd(c Config, a []string) (any, error) {
	which := ""
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case "--read":
			which = "read"
		case "--write":
			which = "write"
		case "--url":
			if i+1 >= len(a) {
				return nil, syntax("--url needs a value")
			}
			i++
			u := strings.TrimSuffix(a[i], "/")
			if e := validURL(u); e != nil {
				return nil, fail(400, e.Error())
			}
			c.PublicURL = u
			if e := saveJSON(c.file("config.json"), c, true); e != nil {
				return nil, e
			}
		default:
			return nil, syntax("invite [--read|--write] [--url URL]")
		}
	}
	list, e := invitations(c, which)
	return invites{URL: c.PublicURL, Invites: list}, e
}

type joined struct {
	URL       string   `json:"url"`
	Role      string   `json:"role"`
	Home      string   `json:"home"`
	Revision  uint64   `json:"revision"`
	Skills    int      `json:"skills"`
	Providers []string `json:"providers"`
	Service   any      `json:"service,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
}

func (j joined) Text() string {
	var b strings.Builder
	role := "read-only"
	if j.Role == "write" {
		role = "read and publish"
	}
	fmt.Fprintf(&b, "Joined %s (%s).\nInstalled %d skill(s) at registry revision %d into:\n", j.URL, role, j.Skills, j.Revision)
	for _, p := range j.Providers {
		b.WriteString("  " + p + "\n")
	}
	if j.Service != nil {
		b.WriteString("Background sync is running and starts automatically at login.\n")
	} else {
		b.WriteString("Background sync was not installed; run `skillhub daemon` or `skillhub install-service daemon`.\n")
	}
	for _, c := range j.Conflicts {
		b.WriteString("Left untouched (not managed by SkillHub): " + c + "\n")
	}
	b.WriteString("\nTry it: ask your agent \"$skill-creator Create a skill that ...\"\n")
	return b.String()
}

func readInvite(r io.Reader) string {
	s := bufio.NewScanner(io.LimitReader(r, 8192))
	if s.Scan() {
		return s.Text()
	}
	return ""
}

func join(ctx context.Context, home string, a []string, stdin io.Reader) (any, error) {
	code, svc := "", true
	for _, s := range a {
		switch {
		case s == "--no-service":
			svc = false
		case code == "" && !strings.HasPrefix(s, "-"):
			code = s
		default:
			return nil, syntax("join [INVITE] [--no-service]")
		}
	}
	if code == "" {
		code = os.Getenv("SKILLHUB_INVITE")
	}
	if code == "" {
		if f, ok := stdin.(*os.File); ok {
			if st, e := f.Stat(); e == nil && st.Mode()&os.ModeCharDevice != 0 {
				fmt.Fprint(os.Stderr, "Paste your SkillHub invite: ")
			}
		}
		code = readInvite(stdin)
	}
	v, e := decodeInvite(code)
	if e != nil {
		return nil, e
	}
	k := credentials{v.Read, v.Write}
	url := strings.TrimSuffix(v.URL, "/")
	// Prove the invite works before writing anything.
	probe := Config{Home: home, URL: url, creds: &k}
	if _, e = probe.remote(ctx); e != nil {
		return nil, fmt.Errorf("cannot use this invite with %s: %w", url, e)
	}
	c, e := loadConfig(home)
	switch {
	case e == nil:
		if c.URL != url {
			return nil, fail(409, "this machine already uses "+c.URL+"; pass --home DIR for a second registry")
		}
		if e = saveJSON(c.file("tokens.json"), k, true); e != nil {
			return nil, e
		}
	case errors.Is(e, fs.ErrNotExist):
		if c, e = initConfig(home, url, false, &k); e != nil {
			return nil, e
		}
	default:
		return nil, e
	}
	r, e := c.sync(ctx)
	if e != nil {
		return nil, e
	}
	out := joined{URL: url, Role: "read", Home: home, Revision: r.Revision, Conflicts: r.Conflicts}
	if k.Write != "" {
		out.Role = "write"
	}
	if m, e := c.local(); e == nil {
		for _, s := range m.Skills {
			if !s.Deleted {
				out.Skills++
			}
		}
	}
	roots, _ := c.roots()
	for p := range roots {
		out.Providers = append(out.Providers, p)
	}
	sort.Strings(out.Providers)
	if svc {
		if out.Service, e = service(c, "daemon"); e != nil {
			return out, fmt.Errorf("joined, but automatic startup failed: %w", e)
		}
	}
	return out, nil
}

func setup(ctx context.Context, home string, a []string) (any, error) {
	port, publicURL, useTailscale, svc := 8731, "", true, true
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case "--no-tailscale":
			useTailscale = false
		case "--no-service":
			svc = false
		case "--port", "--url":
			if i+1 >= len(a) {
				return nil, syntax(a[i] + " needs a value")
			}
			i++
			if a[i-1] == "--url" {
				publicURL = strings.TrimSuffix(a[i], "/")
				if e := validURL(publicURL); e != nil {
					return nil, fail(400, e.Error())
				}
			} else if n, e := strconv.Atoi(a[i]); e != nil || n < 1 || n > 65535 {
				return nil, syntax("invalid port")
			} else {
				port = n
			}
		default:
			return nil, syntax("setup [--port N] [--url PUBLIC_URL] [--no-tailscale] [--no-service]")
		}
	}
	var notes []string
	c, e := loadConfig(home)
	if errors.Is(e, fs.ErrNotExist) {
		c, e = initConfig(home, fmt.Sprintf("http://127.0.0.1:%d", port), true, nil)
	}
	if e != nil {
		return nil, e
	}
	var k credentials
	if e = private(c.file("tokens.json")); e == nil {
		e = readJSON(c.file("tokens.json"), &k)
	}
	if e != nil || k.Read == "" || k.Write == "" {
		return nil, fail(409, "this home is a client, not a registry; use a different --home for setup")
	}
	_, listenPort, _ := strings.Cut(c.Listen, ":")
	if svc {
		for _, mode := range []string{"serve", "daemon"} {
			if _, e = service(c, mode); e != nil {
				return nil, fmt.Errorf("install %s service: %w", mode, e)
			}
		}
		if n := lingerNote(); n != "" {
			notes = append(notes, n)
		}
		// Wait briefly for the freshly started registry so the summary reflects reality.
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, e = c.remote(ctx); e == nil || time.Now().After(deadline) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if e != nil {
			notes = append(notes, "the registry did not answer yet: "+e.Error())
		}
	}
	if publicURL == "" && useTailscale {
		publicURL, notes = tailscaleServe(ctx, listenPort, c.Listen, notes)
	}
	if publicURL != "" && publicURL != c.PublicURL {
		c.PublicURL = publicURL
		if e = saveJSON(c.file("config.json"), c, true); e != nil {
			return nil, e
		}
	}
	out := invites{URL: c.PublicURL, Notes: notes, Heading: "SkillHub registry is set up.\n  Local:   " + c.URL}
	if c.PublicURL != "" {
		out.Heading += "\n  Network: " + c.PublicURL
		out.Invites, e = invitations(c, "")
	} else {
		out.Notes = append(out.Notes, "no network URL known; expose "+c.Listen+" over HTTPS, then run `skillhub invite --url https://HOST:PORT`")
	}
	return out, e
}

// tailscaleServe publishes the registry on the tailnet and returns its HTTPS URL.
func tailscaleServe(ctx context.Context, port, listen string, notes []string) (string, []string) {
	ts, e := exec.LookPath("tailscale")
	if e != nil {
		return "", append(notes, "tailscale not found; skipping automatic private HTTPS")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, e := exec.CommandContext(ctx, ts, "status", "--json").Output()
	var st struct{ Self struct{ DNSName string } }
	if e == nil {
		e = json.Unmarshal(out, &st)
	}
	host := strings.TrimSuffix(st.Self.DNSName, ".")
	if e != nil || host == "" {
		return "", append(notes, "tailscale is not connected; run `tailscale up`, then `skillhub setup` again")
	}
	args := []string{"serve", "--bg", "--https=" + port, "http://" + listen}
	if b, e := exec.CommandContext(ctx, ts, args...).CombinedOutput(); e != nil {
		notes = append(notes, fmt.Sprintf("`tailscale serve` failed (%s). Run `sudo tailscale set --operator=$USER` once, or run: sudo tailscale %s", strings.TrimSpace(string(b)), strings.Join(args, " ")))
	}
	return "https://" + host + ":" + port, notes
}

// --- self-update -----------------------------------------------------------

type updateResult struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Path      string   `json:"path"`
	Updated   bool     `json:"updated"`
	Restarted []string `json:"restarted,omitempty"`
}

func (u updateResult) Text() string {
	switch {
	case u.From == u.To:
		return "skillhub " + u.From + " is up to date.\n"
	case !u.Updated:
		return "skillhub " + u.To + " is available (installed: " + u.From + "). Run `skillhub update`.\n"
	}
	s := "Updated " + u.Path + " from " + u.From + " to " + u.To + ".\n"
	if len(u.Restarted) > 0 {
		s += "Restarted: " + strings.Join(u.Restarted, ", ") + ".\n"
	}
	return s
}

func ghGet(ctx context.Context, url string, limit int64) ([]byte, error) {
	q, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, e
	}
	q.Header.Set("User-Agent", "skillhub-updater")
	res, e := ghClient.Do(q)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return bounded(res.Body, limit)
}

func latestTag(ctx context.Context) (string, error) {
	b, e := ghGet(ctx, githubAPI+"/repos/"+repo()+"/releases/latest", 1<<20)
	if e != nil {
		return "", e
	}
	var r struct {
		Tag string `json:"tag_name"`
	}
	if e = json.Unmarshal(b, &r); e != nil || !tagRE.MatchString(r.Tag) {
		return "", errors.New("unexpected release metadata")
	}
	return r.Tag, nil
}

func selfUpdate(ctx context.Context, home string, a []string) (any, error) {
	checkOnly := false
	for _, s := range a {
		if s != "--check" {
			return nil, syntax("update [--check]")
		}
		checkOnly = true
	}
	exe, e := os.Executable()
	if e == nil {
		exe, e = filepath.EvalSymlinks(exe)
	}
	if e != nil {
		return nil, e
	}
	tag, e := latestTag(ctx)
	if e != nil {
		return nil, e
	}
	out := updateResult{From: version, To: tag, Path: exe}
	if tag == version || checkOnly {
		return out, nil
	}
	if e = installRelease(ctx, exe, tag); e != nil {
		return out, e
	}
	out.Updated = true
	out.Restarted, e = restartServices(home, exe)
	return out, e
}

// installRelease downloads the release asset for this platform, verifies it
// against the release's SHA256SUMS, checks that it runs, and swaps it in.
func installRelease(ctx context.Context, exe, tag string) error {
	asset := "skillhub-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	base := githubWeb + "/" + repo() + "/releases/download/" + tag + "/"
	sums, e := ghGet(ctx, base+"SHA256SUMS", 64<<10)
	if e != nil {
		return e
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = f[0]
		}
	}
	if !validHash(want) {
		return fmt.Errorf("release %s has no checksum for %s", tag, asset)
	}
	bin, e := ghGet(ctx, base+asset, 128<<20)
	if e != nil {
		return e
	}
	if digest(bin) != want {
		return errors.New("downloaded binary does not match SHA256SUMS; nothing was changed")
	}
	f, e := os.CreateTemp(filepath.Dir(exe), ".skillhub-update-*"+filepath.Ext(exe))
	if e != nil {
		return fmt.Errorf("cannot write next to %s: %w", exe, e)
	}
	tmp := f.Name()
	_, e = f.Write(bin)
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e == nil {
		e = os.Chmod(tmp, 0755)
	}
	if e == nil {
		e = smokeTest(tmp, tag)
	}
	if e == nil {
		e = swapExecutable(tmp, exe)
	}
	if e != nil {
		os.Remove(tmp)
	}
	return e
}

// swapExecutable replaces exe with next. Windows cannot overwrite a running
// executable, but it can rename it, so the old file is moved aside first.
func swapExecutable(next, exe string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(next, exe)
	}
	old := exe + ".old"
	os.Remove(old)
	if e := os.Rename(exe, old); e != nil {
		return e
	}
	if e := os.Rename(next, exe); e != nil {
		os.Rename(old, exe)
		return e
	}
	return nil
}

func daemonRunning(home string) bool {
	unlock, e := locked(home, "daemon.lock", false)
	if e == nil {
		unlock()
	}
	return e != nil
}
