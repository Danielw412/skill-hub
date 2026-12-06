package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func withEntries(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	md := []byte("---\nname: alpha\ndescription: Test\n---\n")
	check(t, w.WriteHeader(&tar.Header{Name: "SKILL.md", Mode: 0644, Size: int64(len(md))}))
	_, e := w.Write(md)
	check(t, e)
	for i := range entries {
		check(t, w.WriteHeader(&entries[i]))
	}
	check(t, w.Close())
	check(t, gz.Close())
	return buf.Bytes()
}
func TestRejectUnsafeArchiveEntries(t *testing.T) {
	for _, entries := range [][]tar.Header{
		{{Name: "../escape"}}, {{Name: "/absolute"}}, {{Name: `a\file`}}, {{Name: "scripts/file:stream"}}, {{Name: "NUL.txt"}}, {{Name: "COM¹.txt"}}, {{Name: "dir. "}}, {{Name: ".git/config"}}, {{Name: ownerFile}}, {{Name: "A/b"}, {Name: "a/c"}}, {{Name: "file"}, {Name: "file/child"}}, {{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "target"}}, {{Name: "link", Typeflag: tar.TypeLink, Linkname: "SKILL.md"}}, {{Name: "SKILL.md"}}, {{Name: "fifo", Typeflag: tar.TypeFifo}},
	} {
		t.Run(entries[0].Name, func(t *testing.T) {
			_, e := unpack(withEntries(t, entries...), t.TempDir(), "alpha")
			require(t, e != nil, "unsafe archive accepted")
		})
	}
	b := withEntries(t)
	b[len(b)-5] ^= 1
	_, e := unpack(b, t.TempDir(), "alpha")
	require(t, e != nil, "accepted invalid gzip checksum")
}
func TestArchiveLimitsAndFrontmatter(t *testing.T) {
	entries := make([]tar.Header, maxEntries)
	for i := range entries {
		entries[i].Name = "file" + strconv.Itoa(i)
	}
	_, e := unpack(withEntries(t, entries...), "", "alpha")
	require(t, e != nil, "accepted too many files")
	_, e = unpack(make([]byte, maxArchive+1), "", "alpha")
	require(t, e != nil, "accepted oversized upload")
	tmp := t.TempDir()
	check(t, os.WriteFile(filepath.Join(tmp, "big"), nil, 0600))
	check(t, os.Truncate(filepath.Join(tmp, "big"), maxExpanded+1))
	_, e = pack(tmp, false)
	require(t, e != nil, "packed oversized file")
	good := []byte("---\r\nname: alpha\r\ndescription: >\r\n  Useful when\r\n  testing things.\r\nmetadata:\r\n  author: 'A'\r\n---\r\n")
	m, e := frontmatter(good, "alpha")
	check(t, e)
	require(t, m.Description == "Useful when testing things.\n", "folded YAML lost")
	for _, b := range [][]byte{bytes.ReplaceAll(good, []byte("alpha"), []byte("alpha--beta")), bytes.ReplaceAll(good, []byte("'A'"), []byte("123")), bytes.ReplaceAll(good, []byte("metadata:"), []byte("compatibility: ''\nmetadata:"))} {
		_, e = frontmatter(b, "alpha")
		require(t, e != nil, "accepted invalid frontmatter")
	}
}
