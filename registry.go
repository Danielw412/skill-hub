package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The bundled skill-creator, seeded into every registry and kept current while unmodified.
//
//go:embed builtin/skill-creator
var builtinFS embed.FS

const builtinName = "skill-creator"

type Version struct {
	Name        string    `json:"name"`
	Revision    uint64    `json:"revision"`
	Description string    `json:"description,omitempty"`
	Hash        string    `json:"sha256,omitempty"`
	Size        int       `json:"size,omitempty"`
	Deleted     bool      `json:"deleted,omitempty"`
	Time        time.Time `json:"time"`
}
type Manifest struct {
	Revision uint64             `json:"revision"`
	Skills   map[string]Version `json:"skills"`
}
type catalog struct {
	Revision uint64               `json:"revision"`
	History  map[string][]Version `json:"history"`
	// Builtin is the archive hash of the bundled skill-creator this registry last installed.
	Builtin string `json:"builtin,omitempty"`
}
type credentials struct {
	Read  string `json:"read"`
	Write string `json:"write"`
}
type registry struct {
	dir     string
	keys    credentials
	mu      sync.Mutex
	data    catalog
	changed chan struct{}
	uploads chan struct{}
	unlock  func()
}

func openRegistry(dir string, keys credentials) (*registry, error) {
	if len(keys.Read) < 32 || len(keys.Write) < 32 || keys.Read == keys.Write {
		return nil, errors.New("distinct read and write tokens of at least 32 characters required")
	}
	unlock, e := locked(dir, "registry.lock", false)
	if e != nil {
		return nil, e
	}
	r := &registry{dir: dir, keys: keys, unlock: unlock, changed: make(chan struct{}), uploads: make(chan struct{}, 2)}
	p := filepath.Join(dir, "registry.json")
	if e = readJSON(p, &r.data); os.IsNotExist(e) {
		r.data.History = map[string][]Version{}
		e = nil
	} else if e == nil && (r.data.History == nil || r.data.Revision == 0) {
		e = errors.New("invalid registry file")
	}
	if e == nil {
		e = r.refreshBuiltin()
	}
	if e != nil {
		unlock()
		return nil, e
	}
	return r, nil
}

// builtinArchive packs the embedded skill-creator exactly as a client would pack a draft.
// Packing is deterministic, so the same bundled content always has the same hash.
func builtinArchive(scratch string) ([]byte, error) {
	tmp, e := os.MkdirTemp(scratch, ".seed-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(tmp)
	root := "builtin/" + builtinName
	e = fs.WalkDir(builtinFS, root, func(p string, d fs.DirEntry, e error) error {
		if e != nil || p == root {
			return e
		}
		dst := filepath.Join(tmp, filepath.FromSlash(strings.TrimPrefix(p, root+"/")))
		if d.IsDir() {
			return os.Mkdir(dst, 0700)
		}
		b, e := builtinFS.ReadFile(p)
		if e == nil {
			e = os.WriteFile(dst, b, 0600)
		}
		return e
	})
	if e != nil {
		return nil, e
	}
	return pack(tmp, false)
}

// refreshBuiltin seeds the bundled skill-creator into a new registry, and replaces it with
// the version bundled in this binary while nobody has edited it. A creator someone
// published or rolled back is theirs and is never overwritten.
func (r *registry) refreshBuiltin() error {
	b, e := builtinArchive(r.dir)
	if e != nil {
		return fmt.Errorf("bundled skill-creator: %w", e)
	}
	want := digest(b)
	h := r.data.History[builtinName]
	var base uint64
	if len(h) > 0 {
		head := h[len(h)-1]
		// Registries created before the hash was recorded have only the seeded version.
		untouched := head.Hash == r.data.Builtin || (r.data.Builtin == "" && len(h) == 1)
		if !untouched || head.Hash == want {
			return nil
		}
		base = head.Revision
	}
	old := r.data.Builtin
	r.data.Builtin = want
	v, e := r.publish(builtinName, base, b)
	if e != nil {
		r.data.Builtin = old
		return fmt.Errorf("install bundled skill-creator: %w", e)
	}
	if base != 0 {
		log.Printf("updated the bundled skill-creator to revision %d", v.Revision)
	}
	return nil
}
func (r *registry) head(n string) Version {
	h := r.data.History[n]
	if len(h) == 0 {
		return Version{}
	}
	return h[len(h)-1]
}
func (r *registry) manifest() Manifest {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := Manifest{r.data.Revision, map[string]Version{}}
	for n := range r.data.History {
		m.Skills[n] = r.head(n)
	}
	return m
}

type problem struct {
	Code    int
	Message string
}

func (p *problem) Error() string            { return p.Message }
func fail(code int, s string) error         { return &problem{code, s} }
func (r *registry) blob(hash string) string { return filepath.Join(r.dir, "archives", hash+".tar.gz") }
func (r *registry) publish(n string, base uint64, b []byte) (Version, error) {
	m, e := unpack(b, "", n)
	if e != nil {
		return Version{}, fail(400, e.Error())
	}
	v := Version{Name: n, Description: m.Description, Hash: digest(b), Size: len(b)}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.head(n).Revision != base {
		return v, fail(412, "skill changed since staging; inspect latest version")
	}
	for other := range r.data.History {
		if other != n && strings.EqualFold(n, other) {
			return v, fail(409, "skill names must be distinct on case-insensitive filesystems")
		}
	}
	p := r.blob(v.Hash)
	if !exists(p) {
		if e = atomicWrite(p, b, false); e != nil {
			return v, e
		}
	}
	return r.commit(v)
}
func (r *registry) commit(v Version) (Version, error) {
	old := r.data.History[v.Name]
	v.Revision = r.data.Revision + 1
	v.Time = time.Now().UTC()
	r.data.History[v.Name] = append(old, v)
	r.data.Revision++
	if e := saveJSON(filepath.Join(r.dir, "registry.json"), r.data, true); e != nil {
		r.data.Revision--
		if len(old) == 0 {
			delete(r.data.History, v.Name)
		} else {
			r.data.History[v.Name] = old
		}
		return Version{}, e
	}
	close(r.changed)
	r.changed = make(chan struct{})
	return v, nil
}
func (r *registry) mutate(n string, base, restore uint64) (Version, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head := r.head(n)
	if head.Revision != base {
		return Version{}, fail(412, "skill changed; inspect current revision")
	}
	if restore != 0 {
		for _, v := range r.data.History[n] {
			if v.Revision == restore && !v.Deleted {
				return r.commit(v)
			}
		}
		return Version{}, fail(404, "restorable version not found")
	}
	if head.Revision == 0 || head.Deleted {
		return Version{}, fail(404, "skill not found")
	}
	if n == builtinName {
		return Version{}, fail(409, "the bundled creator must remain available")
	}
	return r.commit(Version{Name: n, Deleted: true})
}
func jsonResponse(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func (r *registry) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	auth := q.Header.Get("Authorization")
	writer := subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+r.keys.Write)) == 1
	if !writer && subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+r.keys.Read)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		jsonResponse(w, 401, map[string]string{"error": "valid bearer token required"})
		return
	}
	if q.Method != "GET" && !writer {
		jsonResponse(w, 403, map[string]string{"error": "write permission required"})
		return
	}
	e := r.route(w, q)
	if e != nil {
		code := 500
		msg := "registry I/O failed"
		var p *problem
		if errors.As(e, &p) {
			code = p.Code
			msg = p.Message
		}
		jsonResponse(w, code, map[string]string{"error": msg})
	}
}
func (r *registry) route(w http.ResponseWriter, q *http.Request) error {
	if q.Method == "GET" {
		switch q.URL.Path {
		case "/v1/manifest":
			jsonResponse(w, 200, r.manifest())
			return nil
		case "/v1/events":
			r.events(w, q.Context())
			return nil
		}
	}
	parts := strings.Split(strings.TrimPrefix(q.URL.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "v1" || parts[1] != "skills" || !nameOK(parts[2]) {
		return fail(404, "unknown API route")
	}
	n := parts[2]
	if q.Method == "GET" {
		r.mu.Lock()
		h := append([]Version(nil), r.data.History[n]...)
		r.mu.Unlock()
		if len(h) == 0 {
			return fail(404, "skill not found")
		}
		if len(parts) == 4 && parts[3] == "history" {
			jsonResponse(w, 200, h)
			return nil
		}
		v := h[len(h)-1]
		if len(parts) != 3 {
			if len(parts) != 5 || parts[3] != "versions" {
				return fail(404, "unknown route")
			}
			x, e := strconv.ParseUint(parts[4], 10, 64)
			if e != nil {
				return fail(400, "invalid revision")
			}
			v = Version{}
			for _, s := range h {
				if s.Revision == x {
					v = s
					break
				}
			}
		}
		if v.Hash == "" {
			return fail(404, "archive not found")
		}
		f, e := os.Open(r.blob(v.Hash))
		if e != nil {
			return e
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Length", strconv.Itoa(v.Size))
		w.Header().Set("ETag", fmt.Sprintf("%q", v.Hash))
		_, _ = io.Copy(w, f)
		return nil
	}
	cond := q.Header.Get("If-Match")
	if cond == "" {
		return fail(428, "provide If-Match with the quoted base revision (0 for new skills)")
	}
	base, e := strconv.ParseUint(strings.Trim(cond, "\""), 10, 64)
	if e != nil || fmt.Sprintf("\"%d\"", base) != cond {
		return fail(400, "invalid If-Match")
	}
	var v Version
	switch {
	case len(parts) == 3 && q.Method == "PUT":
		select {
		case r.uploads <- struct{}{}:
			defer func() { <-r.uploads }()
		default:
			return fail(503, "upload limit reached; retry later")
		}
		body, e := bounded(http.MaxBytesReader(w, q.Body, maxArchive), maxArchive)
		if e != nil {
			return fail(413, "upload too large or incomplete")
		}
		v, e = r.publish(n, base, body)
		if e != nil {
			return e
		}
	case len(parts) == 3 && q.Method == "DELETE":
		v, e = r.mutate(n, base, 0)
	case len(parts) == 5 && parts[3] == "rollback" && q.Method == "POST":
		var rev uint64
		rev, e = strconv.ParseUint(parts[4], 10, 64)
		if e != nil || rev == 0 {
			return fail(400, "invalid revision")
		}
		v, e = r.mutate(n, base, rev)
	default:
		return fail(405, "unsupported operation")
	}
	if e != nil {
		return e
	}
	jsonResponse(w, 200, v)
	return nil
}
func (r *registry) events(w http.ResponseWriter, ctx context.Context) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ctrl := http.NewResponseController(w)
	send := func(s string) bool {
		_ = ctrl.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, e := io.WriteString(w, s)
		return e == nil && ctrl.Flush() == nil
	}
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		r.mu.Lock()
		rev, ch := r.data.Revision, r.changed
		r.mu.Unlock()
		if !send(fmt.Sprintf("id: %d\nevent: revision\ndata: %d\n\n", rev, rev)) {
			return
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case <-ch:
				break wait
			case <-tick.C:
				if !send(": keepalive\n\n") {
					return
				}
			}
		}
	}
}
