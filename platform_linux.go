package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockFile(f *os.File, wait bool) error {
	op := unix.LOCK_EX
	if !wait {
		op |= unix.LOCK_NB
	}
	return unix.Flock(int(f.Fd()), op)
}
func moveNew(a, b string) error {
	return unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_NOREPLACE)
}
func syncDir(p string) error {
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func isLink(i os.FileInfo) bool     { return i.Mode()&os.ModeSymlink != 0 }
func dirLink(src, dst string) error { return os.Symlink(src, dst) }
