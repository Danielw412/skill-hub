package main

import (
	"errors"
	"fmt"
	winreg "golang.org/x/sys/windows/registry"
	"syscall"
)

func installService(c Config, bin, mode string) (any, error) {
	k, _, e := winreg.CreateKey(winreg.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, winreg.SET_VALUE|winreg.QUERY_VALUE)
	if e != nil {
		return nil, e
	}
	defer k.Close()
	name := "SkillHub-" + mode
	value := syscall.EscapeArg(bin) + " --home " + syscall.EscapeArg(c.Home) + " " + mode
	old, _, e := k.GetStringValue(name)
	if e != nil && !errors.Is(e, winreg.ErrNotExist) {
		return nil, e
	}
	if old != "" && old != value {
		return nil, fmt.Errorf("existing startup entry differs: %s", name)
	}
	return name, k.SetStringValue(name, value)
}
