package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type entry struct {
	Target      string `json:"target"`
	Owner       string `json:"owner,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	ForceCopy   bool   `json:"force_copy,omitempty"`
}
type managed struct {
	Current     *entry `json:"current,omitempty"`
	Next        *entry `json:"next,omitempty"`
	Transaction string `json:"transaction,omitempty"`
}
type ledger map[string]managed

func matches(dst string, x *entry, deep bool) bool {
	if x == nil {
		return false
	}
	i, e := os.Lstat(dst)
	if e != nil {
		return false
	}
	if x.Owner == "" {
		if !isLink(i) {
			return false
		}
		s, e := os.Readlink(dst)
		return e == nil && s == x.Target
	}
	if isLink(i) || !i.IsDir() {
		return false
	}
	b, e := readFile(filepath.Join(dst, ownerFile), 128)
	if e != nil || string(b) != x.Owner {
		return false
	}
	if deep {
		hash, e := fingerprint(dst, true)
		return e == nil && hash == x.Fingerprint
	}
	return true
}
func materialize(src, dst string, force bool) (*entry, error) {
	x := &entry{Target: src, ForceCopy: force}
	if !force && dirLink(src, dst) == nil {
		return x, nil
	}
	data, e := pack(src, false)
	if e != nil {
		return nil, e
	}
	if e = os.Mkdir(dst, 0700); e != nil {
		return nil, e
	}
	if _, e = unpack(data, dst, filepath.Base(src)); e != nil {
		return nil, e
	}
	x.Owner, e = secret()
	if e != nil {
		return nil, e
	}
	x.Fingerprint, e = fingerprint(dst, false)
	if e != nil {
		return nil, e
	}
	e = atomicWrite(filepath.Join(dst, ownerFile), []byte(x.Owner), false)
	return x, e
}
func (c Config) saveLedger(l ledger) error { return saveJSON(c.file("managed.json"), l, true) }

// Recover an interrupted replacement. Both renames refuse to clobber an occupied name.
func (c Config) finish(l ledger, dst string) error {
	rec := l[dst]
	root := filepath.Dir(dst)
	if !strings.HasPrefix(rec.Transaction, ".skillhub-tx-") || filepath.Base(rec.Transaction) != rec.Transaction {
		return errors.New("invalid provider transaction")
	}
	tx := filepath.Join(root, rec.Transaction)
	if e := safeDirs(tx, false); e != nil {
		return e
	}
	backup := filepath.Join(tx, "previous")
	next := filepath.Join(tx, "next")
	if exists(dst) && !(matches(dst, rec.Next, false) && !exists(next)) {
		if exists(backup) || !matches(dst, rec.Current, true) {
			return fmt.Errorf("unmanaged or edited entry: %s", dst)
		}
		if e := moveNew(dst, backup); e != nil {
			return e
		}
	}
	if exists(backup) && !matches(backup, rec.Current, true) {
		if !exists(dst) {
			_ = moveNew(backup, dst)
		}
		return fmt.Errorf("ownership changed: %s", dst)
	}
	if rec.Next != nil && !exists(dst) {
		if !matches(next, rec.Next, true) {
			if exists(backup) {
				_ = moveNew(backup, dst)
			}
			return errors.New("incomplete staged provider entry")
		}
		if e := moveNew(next, dst); e != nil {
			if exists(backup) && !exists(dst) {
				_ = moveNew(backup, dst)
			}
			return e
		}
	}
	if rec.Next != nil && !matches(dst, rec.Next, false) {
		return fmt.Errorf("provider entry changed: %s", dst)
	}
	if exists(backup) {
		if rec.Current.Owner == "" {
			if e := os.Remove(backup); e != nil {
				return e
			}
		} else if e := os.RemoveAll(backup); e != nil {
			return e
		}
	}
	if rec.Next == nil {
		delete(l, dst)
	} else {
		l[dst] = managed{Current: rec.Next}
	}
	if e := c.saveLedger(l); e != nil {
		return e
	}
	return os.Remove(tx)
}
func (c Config) reconcile(roots map[string]bool, m Manifest) ([]string, error) {
	l := ledger{}
	if e := readJSON(c.file("managed.json"), &l); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	if l == nil {
		return nil, errors.New("invalid ownership ledger")
	}
	type wanted struct {
		target string
		copy   bool
	}
	desired := map[string]wanted{}
	paths := map[string]bool{}
	for root, copyMode := range roots {
		for n, v := range m.Skills {
			if v.Deleted {
				continue
			}
			dst := filepath.Join(root, n)
			paths[dst] = true
			desired[dst] = wanted{c.object(v), copyMode}
		}
	}
	for dst := range l {
		paths[dst] = true
	}
	var issues []string
	for dst := range paths {
		root := filepath.Dir(dst)
		want, keep := desired[dst]
		rec := l[dst]
		if !nameOK(filepath.Base(dst)) || within(c.Home, root) || within(root, c.Home) {
			return nil, fmt.Errorf("invalid ledger path %s", dst)
		}
		if e := safeDirs(root, keep); e != nil {
			if !keep && os.IsNotExist(e) {
				delete(l, dst)
				if e = c.saveLedger(l); e != nil {
					return nil, e
				}
				continue
			}
			issues = append(issues, e.Error())
			continue
		}
		if rec.Transaction != "" {
			if e := c.finish(l, dst); e != nil {
				issues = append(issues, e.Error())
				continue
			}
			rec = l[dst]
		}
		if exists(dst) {
			if !matches(dst, rec.Current, false) {
				issues = append(issues, "unmanaged or edited entry: "+dst)
				continue
			}
			if keep && rec.Current.Target == want.target && rec.Current.ForceCopy == want.copy {
				continue
			}
			if !matches(dst, rec.Current, true) {
				issues = append(issues, "modified managed copy: "+dst)
				continue
			}
		} else if !keep {
			delete(l, dst)
			if e := c.saveLedger(l); e != nil {
				return nil, e
			}
			continue
		}
		tx, e := os.MkdirTemp(root, ".skillhub-tx-")
		if e != nil {
			issues = append(issues, e.Error())
			continue
		}
		if keep {
			rec.Next, e = materialize(want.target, filepath.Join(tx, "next"), want.copy)
			if e != nil {
				os.RemoveAll(tx)
				issues = append(issues, e.Error())
				continue
			}
		}
		rec.Transaction = filepath.Base(tx)
		l[dst] = rec
		if e = c.saveLedger(l); e != nil {
			os.RemoveAll(tx)
			return nil, e
		}
		if e = c.finish(l, dst); e != nil {
			issues = append(issues, e.Error())
		}
	}
	sort.Strings(issues)
	return issues, nil
}
