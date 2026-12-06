package main

import (
	"errors"
	"os"
	"path/filepath"
)

func service(c Config, mode string) (any, error) {
	if mode != "serve" && mode != "daemon" {
		return nil, errors.New("choose serve or daemon")
	}
	bin, e := os.Executable()
	if e != nil {
		return nil, e
	}
	bin, e = filepath.EvalSymlinks(bin)
	if e != nil {
		return nil, e
	}
	return installService(c, bin, mode)
}
