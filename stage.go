package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

type draft struct {
	Path string `json:"path"`
	Base uint64 `json:"base"`
	// Unpublished reports, for an existing draft, whether it differs from the installed
	// copy of its base revision. It is omitted when that copy is not available to compare.
	Unpublished *bool `json:"unpublished,omitempty"`
}

func (c Config) draft(n string) (draft, error) {
	d := draft{Path: c.file("staging", n, n)}
	e := readJSON(c.file("staging", n, "base.json"), &d.Base)
	return d, e
}
func (c Config) newDraft(n string, base uint64, fill func(string) error) (draft, error) {
	parent := c.file("staging")
	dst := filepath.Join(parent, n)
	if exists(dst) {
		return draft{}, fail(409, "draft exists; use edit to inspect it")
	}
	if e := safeDirs(parent, true); e != nil {
		return draft{}, e
	}
	tmp, e := os.MkdirTemp(parent, ".stage-")
	if e != nil {
		return draft{}, e
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, n)
	if e = os.Mkdir(dir, 0700); e == nil {
		e = fill(dir)
	}
	if e == nil {
		e = saveJSON(filepath.Join(tmp, "base.json"), base, false)
	}
	if e == nil {
		e = moveNew(tmp, dst)
	}
	return draft{Path: filepath.Join(dst, n), Base: base}, e
}
func (c Config) create(n, desc string) (draft, error) {
	b, e := yaml.Marshal(metadata{Name: n, Description: desc})
	if e != nil {
		return draft{}, e
	}
	b = append(append([]byte("---\n"), b...), []byte("---\n")...)
	if _, e = frontmatter(b, n); e != nil {
		return draft{}, e
	}
	return c.newDraft(n, 0, func(dir string) error { return os.WriteFile(filepath.Join(dir, "SKILL.md"), b, 0600) })
}
func (c Config) edit(ctx context.Context, n string) (draft, error) {
	if exists(c.file("staging", n)) {
		d, e := c.draft(n)
		if e == nil {
			d.Unpublished = c.draftChanged(n, d)
		}
		return d, e
	}
	m, e := c.remote(ctx)
	if e != nil {
		return draft{}, e
	}
	v := m.Skills[n]
	if v.Hash == "" {
		return draft{}, fail(404, "no current skill to edit")
	}
	b, e := c.download(ctx, v)
	if e != nil {
		return draft{}, e
	}
	return c.stageArchive(n, v.Revision, b)
}

// draftChanged compares a draft with the cached copy of its base revision.
func (c Config) draftChanged(n string, d draft) *bool {
	m, e := c.local()
	v := m.Skills[n]
	if e != nil || v.Revision != d.Base || v.Hash == "" {
		return nil
	}
	a, e := fingerprint(d.Path, false)
	if e != nil {
		return nil
	}
	b, e := fingerprint(c.object(v), false)
	if e != nil {
		return nil
	}
	changed := a != b
	return &changed
}
func (c Config) stageArchive(name string, base uint64, b []byte) (draft, error) {
	return c.newDraft(name, base, func(dir string) error {
		var modes map[string]bool
		if runtime.GOOS == "windows" {
			modes = map[string]bool{}
		}
		_, err := unpackModes(b, dir, name, modes)
		if err == nil && len(modes) != 0 {
			err = saveJSON(filepath.Join(filepath.Dir(dir), "executable.json"), modes, false)
		}
		return err
	})
}
func (c Config) validated(n string) (draft, []byte, error) {
	d, e := c.draft(n)
	if e != nil {
		return d, nil, e
	}
	var modes map[string]bool
	if runtime.GOOS == "windows" {
		if e = readJSON(c.file("staging", n, "executable.json"), &modes); e != nil && !os.IsNotExist(e) {
			return d, nil, e
		}
	}
	b, e := packModes(d.Path, false, modes)
	if e == nil {
		_, e = unpack(b, "", n)
	}
	return d, b, e
}
func (c Config) publishDraft(ctx context.Context, n string) (Version, error) {
	d, b, e := c.validated(n)
	var v Version
	if e != nil {
		return v, e
	}
	response, e := c.call(ctx, "PUT", "skills/"+n, b, &d.Base, 1<<20)
	if e != nil {
		return v, e
	}
	if e = json.Unmarshal(response, &v); e != nil {
		return v, e
	}
	return v, saveJSON(c.file("staging", n, "base.json"), v.Revision, true)
}
func (c Config) importDraft(source, sub string) (draft, error) {
	var data []byte
	var expected string
	var e error
	if strings.HasPrefix(source, "https://") {
		data, e = gitArchive(source, sub)
		if sub != "" {
			expected = filepath.Base(sub)
		}
	} else {
		if sub != "" {
			return draft{}, errors.New("a subdirectory argument is only used with an HTTPS Git repository")
		}
		var dir string
		dir, e = filepath.Abs(source)
		if e == nil {
			expected = filepath.Base(dir)
			data, e = pack(dir, false)
		}
	}
	if e != nil {
		return draft{}, e
	}
	m, e := unpack(data, "", expected)
	if e != nil {
		return draft{}, e
	}
	return c.stageArchive(m.Name, 0, data)
}

// Git is an optional transport. Read a tree without checking it out or invoking project programs.
func gitArchive(raw, sub string) ([]byte, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("use an HTTPS Git URL without credentials")
	}
	if sub != "" {
		if e = safeRel(sub); e != nil {
			return nil, e
		}
	}
	tmp, e := os.MkdirTemp("", "skillhub-import-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := func(args ...string) *exec.Cmd {
		g := exec.CommandContext(ctx, "git", args...)
		g.Dir = tmp
		g.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + tmp, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_ATTR_NOSYSTEM=1", "SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
		return g
	}
	if e = cmd("clone", "--template=", "--no-checkout", "--single-branch", "--depth=1", "--", raw, "repo").Run(); e != nil {
		return nil, fmt.Errorf("git clone failed: %w", e)
	}
	tree := "HEAD^{tree}"
	if sub != "" {
		tree = "HEAD:" + sub
	}
	g := cmd("-C", "repo", "archive", "--format=tar", tree)
	out := &cappedBuffer{max: maxArchive}
	gz := gzip.NewWriter(out)
	limited := &limitWriter{remaining: maxExpanded + 3<<20, w: gz}
	g.Stdout = limited
	if e = g.Run(); e != nil {
		return nil, fmt.Errorf("git archive failed: %w", e)
	}
	if e = gz.Close(); e != nil {
		return nil, e
	}
	return bytes.Clone(out.Bytes()), nil
}
