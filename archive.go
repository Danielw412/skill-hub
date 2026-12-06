package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const maxArchive = 8 << 20
const maxExpanded = 32 << 20
const maxEntries = 1024
const maxSkillMD = 1 << 20
const ownerFile = ".skillhub-owner"

var nameRE = regexp.MustCompile(`^[\pL\pN]+(-[\pL\pN]+)*$`)

func nameOK(n string) bool {
	return utf8.RuneCountInString(n) <= 64 && strings.ToLower(n) == n && nameRE.MatchString(n) && safeRel(n) == nil
}
func safeRel(s string) error {
	if s == "" || len(s) > 1024 || strings.Count(s, "/") >= 64 || !utf8.ValidString(s) || path.Clean(s) != s || strings.HasPrefix(s, "/") || strings.ContainsAny(s, `\:*?"<>|`) {
		return fmt.Errorf("unsafe archive path %q", s)
	}
	for _, c := range strings.Split(s, "/") {
		stem := strings.ToUpper(strings.TrimRight(strings.Split(c, ".")[0], " "))
		bad := c == "." || c == ".." || len(c) > 255 || strings.HasSuffix(c, ".") || strings.HasSuffix(c, " ") || strings.EqualFold(c, ".git") || strings.EqualFold(c, ownerFile)
		switch stem {
		case "CON", "CONIN$", "CONOUT$", "PRN", "AUX", "NUL", "CLOCK$":
			bad = true
		}
		if strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT") {
			bad = bad || strings.Contains("|1|2|3|4|5|6|7|8|9|¹|²|³|", "|"+stem[3:]+"|")
		}
		if strings.IndexFunc(c, func(r rune) bool { return r < 32 || r == 127 }) >= 0 || bad {
			return fmt.Errorf("unsafe archive component %q", c)
		}
	}
	return nil
}

type metadata struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license,omitempty"`
	Compatibility string            `yaml:"compatibility,omitempty"`
	Metadata      map[string]string `yaml:"metadata,omitempty"`
	AllowedTools  string            `yaml:"allowed-tools,omitempty"`
}

func frontmatter(b []byte, expected string) (metadata, error) {
	var m metadata
	if len(b) > maxSkillMD || !utf8.Valid(b) {
		return m, errors.New("SKILL.md must be UTF-8 and at most 1 MiB")
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(b, []byte("---\n")) {
		return m, errors.New("missing YAML frontmatter")
	}
	lines := bytes.SplitAfter(b[4:], []byte("\n"))
	size := 0
	found := false
	for _, line := range lines {
		if string(bytes.TrimSuffix(line, []byte("\n"))) == "---" {
			found = true
			break
		}
		size += len(line)
	}
	if !found || size > 64<<10 {
		return m, errors.New("invalid or oversized YAML frontmatter")
	}
	var node yaml.Node
	if e := yaml.Unmarshal(b[4:4+size], &node); e != nil {
		return m, e
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return m, errors.New("frontmatter must be a mapping")
	}
	mapping := node.Content[0].Content
	for j := 0; j < len(mapping); j += 2 {
		k, v := mapping[j], mapping[j+1]
		if k.Tag != "!!str" {
			return m, errors.New("invalid frontmatter key")
		}
		switch k.Value {
		case "name", "description", "license", "compatibility", "allowed-tools":
			if v.Tag != "!!str" {
				return m, fmt.Errorf("%s must be a string", k.Value)
			}
			if k.Value == "compatibility" && (utf8.RuneCountInString(v.Value) > 500 || strings.TrimSpace(v.Value) == "") {
				return m, errors.New("compatibility must contain 1–500 characters")
			}
		case "metadata":
			if v.Kind != yaml.MappingNode {
				return m, errors.New("metadata must be a mapping")
			}
			for _, field := range v.Content {
				if field.Tag != "!!str" {
					return m, errors.New("metadata keys and values must be strings")
				}
			}
		default:
			return m, fmt.Errorf("unknown frontmatter field %q", k.Value)
		}
	}
	if e := node.Decode(&m); e != nil {
		return m, e
	}
	if !nameOK(m.Name) || (expected != "" && m.Name != expected) {
		return m, fmt.Errorf("invalid or mismatched skill name %q", m.Name)
	}
	if strings.TrimSpace(m.Description) == "" || utf8.RuneCountInString(m.Description) > 1024 {
		return m, errors.New("description must contain 1–1024 characters")
	}
	return m, nil
}

type cappedBuffer struct {
	bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		return 0, errors.New("compressed archive exceeds 8 MiB")
	}
	return b.Buffer.Write(p)
}
func pack(dir string, skipOwner bool) ([]byte, error) {
	return packModes(dir, skipOwner, nil)
}
func packModes(dir string, skipOwner bool, executable map[string]bool) ([]byte, error) {
	out := &cappedBuffer{max: maxArchive}
	gz := gzip.NewWriter(out)
	err := writeTree(gz, dir, skipOwner, executable)
	if err == nil {
		err = gz.Close()
	}
	return out.Bytes(), err
}
func fingerprint(dir string, skipOwner bool) (string, error) {
	h := sha256.New()
	err := writeTree(h, dir, skipOwner, nil)
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

// transient reports interpreter caches and OS clutter that appear when scripts run or a
// folder is browsed. They are never part of a skill: packing and copy fingerprints skip them.
func transient(d fs.DirEntry) bool {
	n := d.Name()
	if d.IsDir() {
		return n == "__pycache__"
	}
	return strings.HasSuffix(n, ".pyc") || n == ".DS_Store" || strings.EqualFold(n, "Thumbs.db") || strings.EqualFold(n, "desktop.ini")
}
func writeTree(out io.Writer, dir string, skipOwner bool, executable map[string]bool) error {
	if err := safeDirs(dir, false); err != nil {
		return err
	}
	tw := tar.NewWriter(out)
	var total int64
	count := 0
	e := filepath.WalkDir(dir, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == dir {
			return nil
		}
		if transient(d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(dir, p)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if rel == ownerFile && skipOwner {
			return nil
		}
		if e = safeRel(rel); e != nil {
			return e
		}
		count++
		if count > maxEntries {
			return errors.New("too many archive entries")
		}
		i, e := d.Info()
		if e != nil {
			return e
		}
		h := tar.Header{Name: rel, Mode: 0644, Typeflag: tar.TypeReg}
		if isLink(i) {
			return fmt.Errorf("links are forbidden: %s", rel)
		}
		if i.IsDir() {
			h.Mode = 0755
			h.Typeflag = tar.TypeDir
			return tw.WriteHeader(&h)
		}
		if !i.Mode().IsRegular() {
			return fmt.Errorf("unsupported file: %s", rel)
		}
		total += i.Size()
		if total > maxExpanded {
			return errors.New("skill exceeds 32 MiB")
		}
		h.Size = i.Size()
		if i.Mode()&0111 != 0 || executable[rel] {
			h.Mode = 0755
		}
		if e = tw.WriteHeader(&h); e != nil {
			return e
		}
		f, e := os.Open(p)
		if e != nil {
			return e
		}
		defer f.Close()
		fi, e := f.Stat()
		if e != nil || !os.SameFile(i, fi) {
			return fmt.Errorf("file changed during packing: %s", p)
		}
		_, e = io.CopyN(tw, f, h.Size)
		return e
	})
	if e == nil {
		e = tw.Close()
	}
	return e
}

// unpack only writes into a caller-owned, fresh directory. An empty destination validates in memory.
func unpack(b []byte, dir, expected string) (metadata, error) {
	return unpackModes(b, dir, expected, nil)
}
func unpackModes(b []byte, dir, expected string, executable map[string]bool) (metadata, error) {
	var m metadata
	if len(b) > maxArchive {
		return m, errors.New("archive exceeds 8 MiB")
	}
	input := bytes.NewReader(b)
	gz, e := gzip.NewReader(input)
	if e != nil {
		return m, e
	}
	defer gz.Close()
	gz.Multistream(false)
	limit := &io.LimitedReader{R: gz, N: maxExpanded + 3<<20}
	tr := tar.NewReader(limit)
	names := map[string]string{}
	files := map[string]bool{}
	explicit := map[string]bool{}
	var md []byte
	var total int64
	for count := 0; ; count++ {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return m, e
		}
		if count >= maxEntries {
			return m, errors.New("too many entries")
		}
		n := h.Name
		isDir := h.Typeflag == tar.TypeDir
		if isDir {
			n = strings.TrimSuffix(n, "/")
		}
		if e = safeRel(n); e != nil {
			return m, e
		}
		if explicit[n] || (!isDir && names[strings.ToUpper(n)] != "") {
			return m, fmt.Errorf("duplicate or conflicting entry: %s", n)
		}
		explicit[n] = true
		for p := n; p != "."; p = path.Dir(p) {
			key := strings.ToUpper(p)
			if old := names[key]; (old != "" && old != p) || files[p] {
				return m, fmt.Errorf("conflicting path: %s", p)
			}
			names[key] = p
		}
		if len(names) > maxEntries {
			return m, errors.New("too many files and directories")
		}
		if !isDir && h.Typeflag != tar.TypeReg {
			return m, fmt.Errorf("unsupported archive entry: %s", n)
		}
		files[n] = !isDir
		if executable != nil && !isDir && h.Mode&0111 != 0 {
			executable[n] = true
		}
		total += h.Size
		if h.Size < 0 || h.Size > maxExpanded || total > maxExpanded || (isDir && h.Size != 0) {
			return m, errors.New("invalid expanded size")
		}
		dst := filepath.Join(dir, filepath.FromSlash(n))
		if dir != "" {
			parent := filepath.Dir(dst)
			if isDir {
				parent = dst
			}
			if e = os.MkdirAll(parent, 0700); e != nil {
				return m, e
			}
		}
		if isDir {
			continue
		}
		var w io.Writer = io.Discard
		var buf bytes.Buffer
		if n == "SKILL.md" {
			if h.Size > maxSkillMD {
				return m, errors.New("oversized SKILL.md")
			}
			w = &buf
		}
		var f *os.File
		if dir != "" {
			mode := os.FileMode(0600)
			if h.Mode&0111 != 0 {
				mode = 0700
			}
			f, e = os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if e != nil {
				return m, e
			}
			w = io.MultiWriter(w, f)
		}
		_, e = io.CopyN(w, tr, h.Size)
		if f != nil {
			ce := f.Close()
			if e == nil {
				e = ce
			}
		}
		if e != nil {
			return m, e
		}
		if n == "SKILL.md" {
			md = buf.Bytes()
		}
	}
	tail, e := bounded(limit, 1024*1024)
	if e != nil || limit.N == 0 || input.Len() != 0 || len(bytes.Trim(tail, "\x00")) != 0 {
		return m, errors.New("invalid archive trailer or checksum")
	}
	return frontmatter(md, expected)
}
