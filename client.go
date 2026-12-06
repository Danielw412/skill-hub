package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var httpClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext, ResponseHeaderTimeout: 20 * time.Second, IdleConnTimeout: 60 * time.Second, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c Config) request(ctx context.Context, method, path string, body []byte, base *uint64) (*http.Response, error) {
	token, e := c.token(method != "GET")
	if e != nil {
		return nil, e
	}
	q, e := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.URL, "/")+"/v1/"+path, bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	q.Header.Set("Authorization", "Bearer "+token)
	if base != nil {
		q.Header.Set("If-Match", fmt.Sprintf("\"%d\"", *base))
	}
	if body != nil {
		q.Header.Set("Content-Type", "application/gzip")
	}
	res, e := httpClient.Do(q)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		defer res.Body.Close()
		b, _ := bounded(res.Body, 4096)
		var v struct{ Error string }
		_ = json.Unmarshal(b, &v)
		if v.Error == "" {
			v.Error = http.StatusText(res.StatusCode)
		}
		return nil, fail(res.StatusCode, v.Error)
	}
	return res, nil
}
func (c Config) call(ctx context.Context, method, path string, body []byte, base *uint64, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, e := c.request(ctx, method, path, body, base)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	return bounded(res.Body, limit)
}
func (c Config) remote(ctx context.Context) (Manifest, error) {
	var m Manifest
	b, e := c.call(ctx, "GET", "manifest", nil, nil, 32<<20)
	if e != nil {
		return m, e
	}
	if e = decodeStrict(b, &m); e != nil {
		return m, e
	}
	return m, checkManifest(m)
}
func checkManifest(m Manifest) error {
	if m.Revision == 0 || m.Skills == nil {
		return errors.New("incomplete manifest")
	}
	for n, v := range m.Skills {
		if !nameOK(n) || n != v.Name || v.Revision == 0 || v.Revision > m.Revision || (!v.Deleted && (!validHash(v.Hash) || v.Size <= 0 || v.Size > maxArchive)) {
			return errors.New("invalid manifest entry")
		}
	}
	return nil
}
func (c Config) local() (Manifest, error) {
	var m Manifest
	e := readJSON(c.file("cache", "manifest.json"), &m)
	if os.IsNotExist(e) {
		return Manifest{Skills: map[string]Version{}}, nil
	}
	if e == nil {
		e = checkManifest(m)
	}
	return m, e
}
func (c Config) object(v Version) string { return c.file("cache", "objects", v.Hash, v.Name) }
func (c Config) download(ctx context.Context, v Version) ([]byte, error) {
	b, e := c.call(ctx, "GET", fmt.Sprintf("skills/%s/versions/%d", v.Name, v.Revision), nil, nil, maxArchive)
	if e == nil && (len(b) != v.Size || digest(b) != v.Hash) {
		e = errors.New("archive hash or size mismatch")
	}
	return b, e
}
func (c Config) installObject(ctx context.Context, v Version) (bool, error) {
	dst := c.object(v)
	if exists(dst) {
		return false, safeDirs(dst, false)
	}
	b, e := c.download(ctx, v)
	if e != nil {
		return false, e
	}
	parent := filepath.Dir(dst)
	if e = safeDirs(parent, true); e != nil {
		return false, e
	}
	tmp, e := os.MkdirTemp(parent, ".unpack-")
	if e != nil {
		return false, e
	}
	defer os.RemoveAll(tmp)
	if _, e = unpack(b, tmp, v.Name); e != nil {
		return false, e
	}
	if e = moveNew(tmp, dst); e != nil {
		return false, e
	}
	return true, nil
}

type syncResult struct {
	Revision   uint64   `json:"revision"`
	Downloaded int      `json:"downloaded"`
	Conflicts  []string `json:"conflicts,omitempty"`
}

func (c Config) sync(ctx context.Context) (syncResult, error) {
	var result syncResult
	unlock, e := locked(c.Home, "sync.lock", true)
	if e != nil {
		return result, e
	}
	defer unlock()
	// A manual sync and a running daemon must use the same configured roots.
	c, e = loadConfig(c.Home)
	if e != nil {
		return result, e
	}
	roots, e := c.roots()
	if e != nil {
		return result, e
	}
	old, e := c.local()
	if e != nil {
		return result, e
	}
	m, e := c.remote(ctx)
	if e != nil {
		return result, e
	}
	if m.Revision < old.Revision {
		return result, errors.New("registry revision regressed; verify server identity")
	}
	for n, v := range old.Skills {
		cur, ok := m.Skills[n]
		if !ok || cur.Revision < v.Revision || (cur.Revision == v.Revision && cur != v) {
			return result, errors.New("inconsistent registry history; cache preserved")
		}
	}
	for _, v := range m.Skills {
		if !v.Deleted {
			fresh, e := c.installObject(ctx, v)
			if e != nil {
				return result, e
			}
			if fresh {
				result.Downloaded++
			}
		}
	}
	if e = saveJSON(c.file("cache", "manifest.json"), m, true); e != nil {
		return result, e
	}
	result.Revision = m.Revision
	result.Conflicts, e = c.reconcile(roots, m)
	if e != nil {
		return result, e
	}
	if e = saveJSON(c.file("last-sync.json"), result, true); e != nil {
		return result, e
	}
	if len(result.Conflicts) == 0 {
		e = c.prune(m)
	}
	return result, e
}

// Objects live exclusively in the private cache; the provider ledger has already converged.
func (c Config) prune(m Manifest) error {
	dir := c.file("cache", "objects")
	items, e := os.ReadDir(dir)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	keep := map[string]bool{}
	for _, v := range m.Skills {
		keep[v.Hash] = true
	}
	for _, i := range items {
		if validHash(i.Name()) && !keep[i.Name()] {
			if e = os.RemoveAll(filepath.Join(dir, i.Name())); e != nil {
				return e
			}
		}
	}
	return nil
}
func (c Config) stream(ctx context.Context) error {
	res, e := c.request(ctx, "GET", "events", nil, nil)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		return errors.New("server did not return SSE")
	}
	watchdog := time.AfterFunc(100*time.Second, func() { res.Body.Close() })
	defer watchdog.Stop()
	s := bufio.NewScanner(res.Body)
	var rev, seen uint64
	for s.Scan() {
		line := s.Text()
		watchdog.Reset(100 * time.Second)
		if strings.HasPrefix(line, "data: ") {
			rev, e = strconv.ParseUint(line[6:], 10, 64)
			if e != nil || rev == 0 {
				return errors.New("invalid SSE revision")
			}
		}
		if line == "" && rev > seen {
			r, e := c.sync(ctx)
			if e != nil {
				return e
			}
			seen = r.Revision
			if len(r.Conflicts) > 0 {
				log.Printf("provider conflicts: %s", strings.Join(r.Conflicts, ", "))
			}
		}
	}
	if e = s.Err(); e != nil {
		return e
	}
	return io.EOF
}
func (c Config) daemon(ctx context.Context) error {
	unlock, e := locked(c.Home, "daemon.lock", false)
	if e != nil {
		return e
	}
	defer unlock()
	// Lets `skillhub update` restart a daemon that no service manager supervises.
	if e = saveJSON(c.file("daemon.pid"), os.Getpid(), true); e != nil {
		log.Printf("record daemon PID: %v", e)
	}
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		e = c.stream(ctx)
		if ctx.Err() != nil {
			break
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		wait := delay/2 + time.Duration(rand.Int63n(int64(delay/2)+1))
		log.Printf("stream disconnected (%v); retry in %s", e, wait.Round(time.Millisecond))
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		delay = min(60*time.Second, delay*2)
	}
	return nil
}
