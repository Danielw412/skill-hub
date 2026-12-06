package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

func unitArg(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "$", "$$", "\n", "\\n", "\r", "\\r").Replace(s) + "\""
}
func installService(c Config, bin, mode string) (any, error) {
	h, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	unit := "skillhub-" + mode + ".service"
	p := filepath.Join(h, "systemd", "user", unit)
	b := []byte("[Unit]\nDescription=SkillHub " + mode + "\nAfter=network.target\n\n[Service]\nExecStart=" + unitArg(bin) + " --home " + unitArg(c.Home) + " " + mode + "\nRestart=on-failure\nRestartSec=3\nUMask=0077\nNoNewPrivileges=yes\n\n[Install]\nWantedBy=default.target\n")
	if exists(p) {
		old, e := readFile(p, 1<<20)
		if e != nil || string(old) != string(b) {
			return nil, fmt.Errorf("existing unit differs: %s", p)
		}
	} else if e = atomicWrite(p, b, false); e != nil {
		return nil, e
	}
	for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", unit}} {
		cmd := exec.Command("systemctl", args...)
		if out, e := cmd.CombinedOutput(); e != nil {
			return nil, fmt.Errorf("unit saved at %s; systemctl: %s: %w", p, strings.TrimSpace(string(out)), e)
		}
	}
	return p, nil
}

// restartServices restarts the systemd user units that exist so they pick up a new binary.
func restartServices(home, exe string) ([]string, error) {
	h, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	var done []string
	for _, mode := range []string{"serve", "daemon"} {
		unit := "skillhub-" + mode + ".service"
		if !exists(filepath.Join(h, "systemd", "user", unit)) {
			continue
		}
		if out, e := exec.Command("systemctl", "--user", "try-restart", unit).CombinedOutput(); e != nil {
			return done, fmt.Errorf("restart %s: %s", unit, strings.TrimSpace(string(out)))
		}
		done = append(done, unit)
	}
	return done, nil
}

// lingerNote enables lingering so user services survive logout, or explains how to.
func lingerNote() string {
	u, e := user.Current()
	if e != nil || exists(filepath.Join("/var/lib/systemd/linger", u.Username)) {
		return ""
	}
	if exec.Command("loginctl", "enable-linger", u.Username).Run() == nil {
		return ""
	}
	return "run `sudo loginctl enable-linger " + u.Username + "` so the registry keeps running after you log out"
}
