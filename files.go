package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func secret() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func validHash(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && strings.ToLower(s) == s
}
func bounded(r io.Reader, max int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("size limit exceeded")
	}
	return b, e
}
func exists(p string) bool { _, e := os.Lstat(p); return !os.IsNotExist(e) }
func safeDirs(p string, create bool) error {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return fmt.Errorf("expected clean absolute path: %s", p)
	}
	parent := filepath.Dir(p)
	if parent != p {
		if e := safeDirs(parent, create); e != nil {
			return e
		}
	}
	i, e := os.Lstat(p)
	if os.IsNotExist(e) && create {
		if e = os.Mkdir(p, 0700); e != nil && !os.IsExist(e) {
			return e
		}
		i, e = os.Lstat(p)
	}
	if e != nil {
		return e
	}
	if !i.IsDir() || isLink(i) {
		return fmt.Errorf("unsafe directory: %s", p)
	}
	return nil
}
func regular(p string) (os.FileInfo, error) {
	if e := safeDirs(filepath.Dir(p), false); e != nil {
		return nil, e
	}
	i, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || isLink(i) {
		return nil, fmt.Errorf("expected a regular file: %s", p)
	}
	return i, nil
}
func readFile(p string, limit int64) ([]byte, error) {
	if _, e := regular(p); e != nil {
		return nil, e
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return bounded(f, limit)
}
func readJSON(p string, v any) error {
	b, e := readFile(p, 64<<20)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func atomicWrite(p string, b []byte, replace bool) error {
	dir := filepath.Dir(p)
	if e := safeDirs(dir, true); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".write-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if replace {
		e = os.Rename(f.Name(), p)
	} else {
		e = moveNew(f.Name(), p)
	}
	if e != nil {
		return e
	}
	return syncDir(dir)
}
func saveJSON(p string, v any, replace bool) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return atomicWrite(p, append(b, '\n'), replace)
}
func locked(dir, name string, wait bool) (func(), error) {
	if e := safeDirs(dir, true); e != nil {
		return nil, e
	}
	p := filepath.Join(dir, name)
	if exists(p) {
		if _, e := regular(p); e != nil {
			return nil, e
		}
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = lockFile(f, wait); e != nil {
		f.Close()
		return nil, fmt.Errorf("%s is busy: %w", name, e)
	}
	return func() { f.Close() }, nil
}
func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}
