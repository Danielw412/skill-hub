package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	winreg "golang.org/x/sys/windows/registry"
)

// installService adds a per-user startup entry and, for the daemon, starts it now.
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
	if e = k.SetStringValue(name, value); e != nil {
		return nil, e
	}
	if mode == "daemon" && !daemonRunning(c.Home) {
		if e = startBackground(bin, "--home", c.Home, mode); e != nil {
			return name, fmt.Errorf("startup entry saved, but starting now failed: %w", e)
		}
	}
	return name, nil
}

// startBackground launches a detached process with no console window.
func startBackground(bin string, args ...string) error {
	cmd := exec.Command(bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if e := cmd.Start(); e != nil {
		return e
	}
	return cmd.Process.Release()
}

// restartServices replaces a running daemon with one started from exe.
func restartServices(home, exe string) ([]string, error) {
	defer os.Remove(exe + ".old")
	if !daemonRunning(home) {
		return nil, nil
	}
	var pid int
	if e := readJSON(filepath.Join(home, "daemon.pid"), &pid); e != nil || pid <= 0 {
		return nil, errors.New("the daemon is running but its PID is unknown; sign out and back in to restart it")
	}
	if p, e := os.FindProcess(pid); e == nil {
		p.Kill()
		p.Release()
	}
	for i := 0; i < 100 && daemonRunning(home); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if daemonRunning(home) {
		return nil, errors.New("the old daemon did not stop; sign out and back in to restart it")
	}
	if e := startBackground(exe, "--home", home, "daemon"); e != nil {
		return nil, e
	}
	return []string{"daemon"}, nil
}

func lingerNote() string { return "" }
