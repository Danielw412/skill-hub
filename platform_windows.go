package main

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"os"
	"strings"
	"syscall"
)

func lockFile(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
}
func moveNew(a, b string) error {
	x, e := windows.UTF16PtrFromString(a)
	if e != nil {
		return e
	}
	y, e := windows.UTF16PtrFromString(b)
	if e != nil {
		return e
	}
	return windows.MoveFileEx(x, y, windows.MOVEFILE_WRITE_THROUGH)
}
func syncDir(string) error { return nil }
func isLink(i os.FileInfo) bool {
	return i.Sys().(*syscall.Win32FileAttributeData).FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// A mount-point reparse buffer uses byte offsets into two NUL-terminated UTF-16 paths.
func dirLink(src, dst string) error {
	if strings.HasPrefix(src, `\\`) {
		return os.Symlink(src, dst)
	}
	sub, e := windows.UTF16FromString(`\??\` + src)
	if e != nil {
		return e
	}
	printName, e := windows.UTF16FromString(src)
	if e != nil {
		return e
	}
	data := make([]byte, 16+2*(len(sub)+len(printName)))
	if len(data) > 16384 {
		return syscall.ENAMETOOLONG
	}
	put := binary.LittleEndian.PutUint16
	binary.LittleEndian.PutUint32(data, windows.IO_REPARSE_TAG_MOUNT_POINT)
	put(data[4:], uint16(len(data)-8))
	put(data[10:], uint16(2*(len(sub)-1)))
	put(data[12:], uint16(2*len(sub)))
	put(data[14:], uint16(2*(len(printName)-1)))
	for i, c := range append(sub, printName...) {
		put(data[16+2*i:], c)
	}
	if e = os.Mkdir(dst, 0700); e != nil {
		return e
	}
	p, e := windows.UTF16PtrFromString(dst)
	if e != nil {
		os.Remove(dst)
		return e
	}
	h, e := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if e == nil {
		var n uint32
		e = windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &n, nil)
		windows.CloseHandle(h)
	}
	if e != nil {
		os.Remove(dst)
	}
	return e
}
