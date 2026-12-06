package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Provider struct {
	Kind      string `json:"kind"`
	Path      string `json:"path,omitempty"`
	ConfigDir string `json:"config_dir,omitempty"`
	Copy      bool   `json:"copy,omitempty"`
}
type Config struct {
	URL       string     `json:"url"`
	Providers []Provider `json:"providers"`
	Listen    string     `json:"listen"`
	// PublicURL is the address other machines use to reach this registry.
	// setup records it so that invite can embed it.
	PublicURL string `json:"public_url,omitempty"`
	Home      string `json:"-"`
	// creds overrides tokens.json; join uses it to test an invite before saving anything.
	creds *credentials
}

func configHome() (string, error) {
	p := os.Getenv("SKILLHUB_HOME")
	if p == "" {
		var e error
		p, e = os.UserConfigDir()
		if e != nil {
			return "", e
		}
		p = filepath.Join(p, "skillhub")
	}
	return filepath.Abs(p)
}
func (c Config) file(parts ...string) string {
	return filepath.Join(append([]string{c.Home}, parts...)...)
}
func private(p string) error {
	i, e := regular(p)
	if e != nil {
		return e
	}
	if runtime.GOOS != "windows" && i.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("restrict permissions on %s to 0600", p)
	}
	return nil
}
func (c Config) token(write bool) (string, error) {
	key := "SKILLHUB_READ_TOKEN"
	if write {
		key = "SKILLHUB_WRITE_TOKEN"
	}
	if v := os.Getenv(key); v != "" {
		return v, nil
	}
	p := c.file("tokens.json")
	var k credentials
	if c.creds != nil {
		k = *c.creds
	} else if exists(p) {
		if e := private(p); e != nil {
			return "", e
		}
		if e := readJSON(p, &k); e != nil {
			return "", e
		}
	}
	if write && k.Write != "" {
		return k.Write, nil
	}
	if !write {
		if k.Read != "" {
			return k.Read, nil
		}
		if k.Write != "" {
			return k.Write, nil
		}
		if v := os.Getenv("SKILLHUB_WRITE_TOKEN"); v != "" {
			return v, nil
		}
	}
	if write {
		return "", fail(403, "this machine has no publish token (it joined with a read-only invite); run `skillhub join` with a publisher invite")
	}
	return "", fail(401, fmt.Sprintf("missing credential: set %s or run `skillhub join`", key))
}
func validURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("expected a server URL without credentials, query or fragment")
	}
	if u.Scheme == "https" {
		return nil
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "http" && (u.Hostname() == "localhost" || ip.IsLoopback()) {
		return nil
	}
	return errors.New("use HTTPS for a remote server")
}
func loadConfig(home string) (Config, error) {
	c := Config{Home: home}
	b, e := readFile(c.file("config.json"), 1<<20)
	if e != nil {
		return c, e
	}
	if e = decodeStrict(b, &c); e != nil {
		return c, e
	}
	return c, validURL(c.URL)
}
func initConfig(home, raw string, server bool, supplied *credentials) (Config, error) {
	c := Config{Home: home, URL: strings.TrimSuffix(raw, "/"), Listen: "127.0.0.1:8731", Providers: []Provider{{Kind: "codex"}, {Kind: "claude"}, {Kind: "antigravity"}, {Kind: "opencode"}}}
	if e := validURL(raw); e != nil {
		return c, e
	}
	if u, _ := url.Parse(raw); server && u.Scheme == "http" && u.Port() != "" {
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			c.Listen = u.Host
		}
	}
	unlock, e := locked(home, "init.lock", true)
	if e != nil {
		return c, e
	}
	defer unlock()
	if exists(c.file("config.json")) {
		return c, errors.New("config already exists")
	}
	var k credentials
	if server {
		k.Read, e = secret()
		if e == nil {
			k.Write, e = secret()
		}
	} else if supplied != nil {
		k = *supplied
	} else {
		k = credentials{os.Getenv("SKILLHUB_READ_TOKEN"), os.Getenv("SKILLHUB_WRITE_TOKEN")}
	}
	if e != nil {
		return c, e
	}
	if k.Read != "" || k.Write != "" {
		if e = saveJSON(c.file("tokens.json"), k, false); e != nil {
			return c, e
		}
	}
	return c, saveJSON(c.file("config.json"), c, false)
}
func expandPath(s string) (string, error) {
	h, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	var missing string
	s = os.Expand(s, func(k string) string {
		v := os.Getenv(k)
		if v == "" {
			missing = k
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("unset path variable %s", missing)
	}
	if s == "~" {
		s = h
	} else if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		s = filepath.Join(h, s[2:])
	}
	if !filepath.IsAbs(s) {
		return "", errors.New("provider path must be absolute")
	}
	return filepath.Clean(s), nil
}
func (p Provider) root() (string, error) {
	if p.Path != "" {
		if p.ConfigDir != "" {
			return "", errors.New("choose path or config_dir")
		}
		return expandPath(p.Path)
	}
	if p.ConfigDir != "" {
		return expandPath(filepath.Join(p.ConfigDir, "skills"))
	}
	base := ""
	switch p.Kind {
	case "codex":
		base = "~/.agents"
	case "claude":
		base = os.Getenv("CLAUDE_CONFIG_DIR")
		if base == "" {
			base = "~/.claude"
		}
	case "antigravity":
		base = "~/.gemini/config"
	case "opencode":
		base = os.Getenv("OPENCODE_CONFIG_DIR")
		if base == "" {
			base = os.Getenv("XDG_CONFIG_HOME")
			if base == "" {
				base = "~/.config"
			}
			base = filepath.Join(base, "opencode")
		}
	default:
		return "", fmt.Errorf("unknown provider %q; supply an explicit path", p.Kind)
	}
	return expandPath(filepath.Join(base, "skills"))
}
func within(parent, child string) bool {
	rel, e := filepath.Rel(parent, child)
	return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
func (c Config) roots() (map[string]bool, error) {
	roots := map[string]bool{}
	for _, p := range c.Providers {
		s, e := p.root()
		if e != nil {
			return nil, e
		}
		if within(c.Home, s) || within(s, c.Home) || filepath.Dir(s) == s {
			return nil, fmt.Errorf("provider path overlaps private state or filesystem root: %s", s)
		}
		for other, copyMode := range roots {
			if within(other, s) || within(s, other) {
				if other != s || copyMode != p.Copy {
					return nil, fmt.Errorf("overlapping provider paths: %s and %s", s, other)
				}
			}
		}
		roots[s] = p.Copy
	}
	return roots, nil
}
