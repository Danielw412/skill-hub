package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testKeys = credentials{strings.Repeat("r", 32), strings.Repeat("w", 32)}

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func require(t *testing.T, ok bool, msg string) {
	t.Helper()
	if !ok {
		t.Fatal(msg)
	}
}
func fixture(t *testing.T) (*registry, string) {
	t.Helper()
	dir := t.TempDir()
	r, e := openRegistry(dir, testKeys)
	check(t, e)
	t.Cleanup(r.unlock)
	return r, dir
}
func testConfig(t *testing.T, url string, providers ...Provider) Config {
	t.Helper()
	c := Config{Home: t.TempDir(), URL: url, Providers: providers, Listen: "127.0.0.1:8731"}
	check(t, saveJSON(c.file("config.json"), c, false))
	check(t, saveJSON(c.file("tokens.json"), testKeys, false))
	return c
}
func archive(t *testing.T, n, body string) []byte {
	t.Helper()
	dir := t.TempDir()
	check(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+n+"\ndescription: |\n  Useful test instructions\n---\n"+body), 0600))
	check(t, os.Mkdir(filepath.Join(dir, "scripts"), 0700))
	check(t, os.WriteFile(filepath.Join(dir, "scripts", "helper"), []byte("test asset"), 0700))
	b, e := pack(dir, false)
	check(t, e)
	return b
}
func eventually(t *testing.T, f func() bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		if f() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for convergence")
}
func contents(p string) string { b, _ := os.ReadFile(p); return string(b) }

// Force a publication between the first manifest snapshot and its response.
func TestSSEStartupRaceReconnectAndOffline(t *testing.T) {
	r, _ := fixture(t)
	first := make(chan struct{})
	release := make(chan struct{})
	var delay sync.Once
	var downloads, streams, manifests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/v1/manifest" {
			manifests.Add(1)
			blocked := false
			delay.Do(func() { blocked = true })
			if blocked {
				snapshot := r.manifest()
				close(first)
				<-release
				jsonResponse(w, 200, snapshot)
				return
			}
		}
		if q.URL.Path == "/v1/events" {
			streams.Add(1)
		}
		if strings.Contains(q.URL.Path, "/versions/") {
			downloads.Add(1)
		}
		r.ServeHTTP(w, q)
	}))
	defer s.Close()
	root := filepath.Join(t.TempDir(), "skills")
	c := testConfig(t, s.URL, Provider{Path: root})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.daemon(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	select {
	case <-first:
	case <-time.After(3 * time.Second):
		t.Fatal("missing initial sync")
	}
	v, e := r.publish("alpha", 0, archive(t, "alpha", "one"))
	check(t, e)
	close(release)
	md := filepath.Join(root, "alpha", "SKILL.md")
	eventually(t, func() bool { return strings.HasSuffix(contents(md), "one") })
	require(t, downloads.Load() == 2, "unchanged creator transferred twice")
	other := testConfig(t, s.URL, Provider{Path: t.TempDir()})
	otherCtx, stop := context.WithCancel(context.Background())
	otherDone := make(chan error, 1)
	go func() { otherDone <- other.daemon(otherCtx) }()
	defer func() { stop(); check(t, <-otherDone) }()
	otherMD := filepath.Join(other.Providers[0].Path, "alpha", "SKILL.md")
	eventually(t, func() bool { return strings.HasSuffix(contents(otherMD), "one") })
	v, e = r.publish("alpha", v.Revision, archive(t, "alpha", "two"))
	check(t, e)
	eventually(t, func() bool {
		return strings.HasSuffix(contents(md), "two") && strings.HasSuffix(contents(otherMD), "two")
	})
	// Break the existing streams, then commit while clients are backing off.
	s.CloseClientConnections()
	v, e = r.publish("alpha", v.Revision, archive(t, "alpha", "three"))
	check(t, e)
	eventually(t, func() bool {
		return streams.Load() >= 4 && strings.HasSuffix(contents(md), "three") && strings.HasSuffix(contents(otherMD), "three")
	})
	before := downloads.Load()
	_, e = c.sync(ctx)
	check(t, e)
	require(t, downloads.Load() == before, "manual sync transferred unchanged archives")
	reads := manifests.Load()
	time.Sleep(150 * time.Millisecond)
	require(t, manifests.Load() == reads, "idle client fetched a manifest")
	_, e = r.mutate("alpha", v.Revision, 0)
	check(t, e)
	eventually(t, func() bool { return !exists(filepath.Dir(md)) && !exists(filepath.Dir(otherMD)) })
	s.CloseClientConnections()
	s.Close()
	_, e = c.sync(ctx)
	require(t, e != nil, "offline sync succeeded")
	read, e := c.read(ctx, "skill-creator", 0)
	check(t, e)
	require(t, strings.Contains(read.Content, "skillhub publish"), "offline cache unavailable")
}

func TestInterruptedDownloadAndProviderOwnership(t *testing.T) {
	r, _ := fixture(t)
	var fault atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.Contains(q.URL.Path, "/alpha/versions/") && fault.Load() != 0 {
			if fault.Load() == 1 {
				w.Header().Set("Content-Length", "500")
			}
			w.Write([]byte("damaged transfer"))
			return
		}
		r.ServeHTTP(w, q)
	}))
	defer s.Close()
	roots := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	p := []Provider{{Kind: "claude", Path: roots[0]}, {Kind: "claude", Path: roots[1], Copy: true}, {Path: roots[2]}}
	c := testConfig(t, s.URL, p...)
	unmanaged := filepath.Join(roots[2], "alpha")
	check(t, os.Mkdir(unmanaged, 0700))
	check(t, os.WriteFile(filepath.Join(unmanaged, "mine"), []byte("private"), 0600))
	v, e := r.publish("alpha", 0, archive(t, "alpha", "stable"))
	check(t, e)
	ctx := context.Background()
	res, e := c.sync(ctx)
	check(t, e)
	require(t, len(res.Conflicts) == 1, "expected unmanaged conflict")
	v, e = r.publish("alpha", v.Revision, archive(t, "alpha", "new"))
	check(t, e)
	for _, f := range []int32{1, 2} {
		fault.Store(f)
		_, e = c.sync(ctx)
		require(t, e != nil, "accepted broken download")
		for _, root := range roots[:2] {
			require(t, strings.HasSuffix(contents(filepath.Join(root, "alpha", "SKILL.md")), "stable"), "working skill damaged")
		}
	}
	fault.Store(0)
	_, e = c.sync(ctx)
	check(t, e)
	mine := filepath.Join(roots[1], "alpha", "my-file")
	check(t, os.WriteFile(mine, []byte("added locally"), 0600))
	_, e = r.mutate("alpha", v.Revision, 0)
	check(t, e)
	res, e = c.sync(ctx)
	check(t, e)
	require(t, len(res.Conflicts) > 0, "edited copy should conflict")
	require(t, contents(mine) == "added locally" && contents(filepath.Join(unmanaged, "mine")) == "private" && !exists(filepath.Join(roots[0], "alpha")), "ownership loss")
}

func TestRegistryAuthorizationPreconditionsAndPersistence(t *testing.T) {
	r, dir := fixture(t)
	_, e := openRegistry(dir, testKeys)
	require(t, e != nil, "second server acquired lock")
	call := func(method, path, token, base string, body []byte) int {
		w := httptest.NewRecorder()
		q := httptest.NewRequest(method, path, bytes.NewReader(body))
		if token != "" {
			q.Header.Set("Authorization", "Bearer "+token)
		}
		if base != "" {
			q.Header.Set("If-Match", base)
		}
		r.ServeHTTP(w, q)
		return w.Code
	}
	b := archive(t, "alpha", "version")
	for _, tt := range []struct {
		method, path, token, base string
		want                      int
	}{{"GET", "/v1/manifest", "", "", 401}, {"GET", "/v1/manifest", testKeys.Read, "", 200}, {"PUT", "/v1/skills/alpha", testKeys.Read, "\"0\"", 403}, {"PUT", "/v1/skills/alpha", testKeys.Write, "", 428}, {"DELETE", "/v1/skills/alpha", testKeys.Read, "\"0\"", 403}} {
		require(t, call(tt.method, tt.path, tt.token, tt.base, b) == tt.want, "unexpected HTTP status")
	}
	statuses := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { statuses <- call("PUT", "/v1/skills/alpha", testKeys.Write, "\"0\"", b) }()
	}
	a, z := <-statuses, <-statuses
	require(t, (a == 200 && z == 412) || (a == 412 && z == 200), "competing writes not serialized")
	v := r.manifest().Skills["alpha"]
	del, e := r.mutate("alpha", v.Revision, 0)
	check(t, e)
	_, e = r.publish("alpha", 0, b)
	require(t, e != nil, "stale create crossed deletion")
	rest, e := r.mutate("alpha", del.Revision, v.Revision)
	check(t, e)
	require(t, rest.Revision > del.Revision && rest.Hash == v.Hash, "rollback did not create a revision")
	r.unlock()
	r2, e := openRegistry(dir, testKeys)
	check(t, e)
	defer r2.unlock()
	require(t, r2.manifest().Skills["alpha"].Hash == digest(b), "missing committed version after reopen")
}

func TestManagementCLI(t *testing.T) {
	r, _ := fixture(t)
	s := httptest.NewServer(r)
	defer s.Close()
	home := t.TempDir()
	t.Setenv("SKILLHUB_READ_TOKEN", testKeys.Read)
	t.Setenv("SKILLHUB_WRITE_TOKEN", testKeys.Write)
	invoke := func(code int, args ...string) []byte {
		t.Helper()
		var o, b bytes.Buffer
		rc := cli(context.Background(), append([]string{"--home", home, "--json"}, args...), &o, &b)
		if rc != code {
			t.Fatalf("%s: exit %d, out %s, err %s", args, rc, o.String(), b.String())
		}
		if code != 0 {
			return b.Bytes()
		}
		require(t, json.Valid(o.Bytes()), "invalid JSON output")
		return o.Bytes()
	}
	invoke(0, "init", s.URL)
	c, e := loadConfig(home)
	check(t, e)
	c.Providers = nil
	check(t, saveJSON(c.file("config.json"), c, true))
	root := t.TempDir()
	invoke(0, "add", "custom", root, "--copy")
	var d draft
	check(t, json.Unmarshal(invoke(0, "create", "alpha", "Use for teaching"), &d))
	require(t, !exists(filepath.Join(root, "alpha")), "draft leaked")
	invoke(0, "edit", "alpha")
	invoke(0, "validate", "alpha")
	// Running a script while testing leaves caches behind; they must not be published.
	check(t, os.MkdirAll(filepath.Join(d.Path, "scripts", "__pycache__"), 0700))
	check(t, os.WriteFile(filepath.Join(d.Path, "scripts", "__pycache__", "x.cpython-312.pyc"), []byte("junk"), 0600))
	check(t, os.WriteFile(filepath.Join(d.Path, ".DS_Store"), []byte("junk"), 0600))
	var v published
	check(t, json.Unmarshal(invoke(0, "publish", "alpha"), &v))
	// publish installs on this machine immediately, without waiting for a daemon.
	require(t, v.Local == "yes" && exists(filepath.Join(root, "alpha", "SKILL.md")), "publish did not install locally: "+v.Local)
	require(t, !exists(filepath.Join(root, "alpha", "scripts", "__pycache__")) && !exists(filepath.Join(root, "alpha", ".DS_Store")), "transient files were published")
	var reopened draft
	check(t, json.Unmarshal(invoke(0, "edit", "alpha"), &reopened))
	require(t, reopened.Unpublished != nil && !*reopened.Unpublished, "fresh draft reported as changed")
	check(t, os.WriteFile(filepath.Join(d.Path, "notes.md"), []byte("local work"), 0600))
	check(t, json.Unmarshal(invoke(0, "edit", "alpha"), &reopened))
	require(t, reopened.Unpublished != nil && *reopened.Unpublished, "local work not detected")
	check(t, os.Remove(filepath.Join(d.Path, "notes.md")))
	invoke(0, "search", "teaching", "--remote")
	invoke(2, "search", "teaching", "--bogus")
	invoke(0, "sync")
	invoke(0, "status")
	invoke(0, "doctor")
	invoke(0, "list", "--remote")
	invoke(0, "search", "teaching")
	invoke(0, "read", "alpha")
	invoke(0, "read", "alpha", fmt.Sprint(v.Revision))
	invoke(0, "history", "alpha")
	imported := filepath.Join(t.TempDir(), "beta")
	check(t, os.Mkdir(imported, 0700))
	check(t, os.WriteFile(filepath.Join(imported, "SKILL.md"), []byte("---\nname: beta\ndescription: Example\n---\n"), 0600))
	invoke(0, "import", imported)
	invoke(4, "import", imported)
	invoke(4, "delete", "alpha", "0")
	var del Version
	check(t, json.Unmarshal(invoke(0, "delete", "alpha", fmt.Sprint(v.Revision)), &del))
	invoke(4, "publish", "alpha")
	invoke(0, "rollback", "alpha", fmt.Sprint(v.Revision), fmt.Sprint(del.Revision))
	head := r.manifest().Skills["alpha"]
	invoke(0, "rebase", "alpha", fmt.Sprint(head.Revision))
	invoke(0, "publish", "alpha")
	invoke(2, "create", "../alpha", "unsafe")
	invoke(5, "read", "missing")
}
func TestRecoverProviderRename(t *testing.T) {
	c := testConfig(t, "http://127.0.0.1:8731")
	root := t.TempDir()
	dst := filepath.Join(root, "alpha")
	tx, e := os.MkdirTemp(root, ".skillhub-tx-")
	check(t, e)
	src := filepath.Join(t.TempDir(), "alpha")
	check(t, os.Mkdir(src, 0700))
	b := archive(t, "alpha", "test")
	_, e = unpack(b, src, "alpha")
	check(t, e)
	old, e := materialize(src, dst, true)
	check(t, e)
	next, e := materialize(src, filepath.Join(tx, "next"), true)
	check(t, e)
	l := ledger{dst: managed{Current: old, Next: next, Transaction: filepath.Base(tx)}}
	check(t, c.saveLedger(l))
	check(t, moveNew(dst, filepath.Join(tx, "previous")))
	check(t, c.finish(l, dst))
	require(t, matches(dst, next, true) && !exists(tx), "could not recover interrupted replacement")
}

func TestProviderPaths(t *testing.T) {
	providerHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", providerHome)
	t.Setenv("SKILL_TEST_ROOT", providerHome)
	for _, p := range []Provider{{Kind: "claude"}, {Kind: "claude", ConfigDir: "$SKILL_TEST_ROOT"}, {Kind: "custom", Path: filepath.Join(providerHome, "skills")}} {
		root, e := p.root()
		check(t, e)
		require(t, root == filepath.Join(providerHome, "skills"), "wrong provider path")
	}
	c := Config{Home: t.TempDir(), Providers: []Provider{{Path: providerHome}, {Path: filepath.Join(providerHome, "nested")}}}
	_, e := c.roots()
	require(t, e != nil, "accepted overlapping roots")
}
func TestArchiveResponseBounded(t *testing.T) {
	_, e := bounded(strings.NewReader("1234"), 3)
	require(t, e != nil, "ignored body limit")
	_, e = bounded(io.LimitReader(strings.NewReader("1234"), 2), 3)
	check(t, e)
	require(t, !errors.Is(e, io.EOF), "unexpected EOF")
}
