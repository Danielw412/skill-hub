package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInviteRoundTrip(t *testing.T) {
	v := invite{URL: "https://hub.example.ts.net:8731", Write: testKeys.Write}
	got, e := decodeInvite("  " + encodeInvite(v) + "\r\n")
	check(t, e)
	require(t, got == v, "invite changed in round trip")
	for _, bad := range []invite{
		{URL: "http://hub.example.com", Read: testKeys.Read},     // remote plain HTTP
		{URL: v.URL, Read: testKeys.Read, Write: testKeys.Write}, // two tokens
		{URL: v.URL}, // no token
		{URL: "https://user:pw@hub.example.com", Read: testKeys.Read}, // embedded credentials
	} {
		_, e = decodeInvite(encodeInvite(bad))
		require(t, e != nil, fmt.Sprintf("accepted bad invite %+v", bad))
	}
	// Encoding noise from shells and terminals is ignored.
	code := encodeInvite(v)
	utf16 := "\ufeff" + strings.Join(strings.Split(code, ""), "\x00")
	for _, noisy := range []string{utf16, code[:20] + "\r\n" + code[20:], "\xef\xbb\xbf" + code} {
		got, e = decodeInvite(noisy)
		check(t, e)
		require(t, got == v, "noisy invite decoded differently")
	}
	for _, s := range []string{"", "hello", "skh1_", "skh1_" + strings.Repeat("A", 5000)} {
		_, e = decodeInvite(s)
		require(t, e != nil, "accepted malformed invite "+s)
	}
}

func isolateProviders(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "OPENCODE_CONFIG_DIR", "XDG_CONFIG_HOME", "SKILLHUB_READ_TOKEN", "SKILLHUB_WRITE_TOKEN", "SKILLHUB_INVITE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	return h
}

func TestJoinAndInvite(t *testing.T) {
	h := isolateProviders(t)
	r, _ := fixture(t)
	s := httptest.NewServer(r)
	defer s.Close()
	ctx := context.Background()

	// The registry host records its public URL and prints invites.
	server := Config{Home: t.TempDir(), URL: s.URL, Listen: "127.0.0.1:8731", Providers: []Provider{}}
	check(t, saveJSON(server.file("config.json"), server, false))
	check(t, saveJSON(server.file("tokens.json"), testKeys, false))
	_, e := inviteCmd(server, nil)
	require(t, e != nil, "invite without a public URL")
	out, e := inviteCmd(server, []string{"--url", s.URL + "/", "--read"})
	check(t, e)
	list := out.(invites).Invites
	require(t, len(list) == 1 && list[0].Role == "read", "expected one read invite")
	require(t, strings.Contains(list[0].Linux, "install.sh | sh -s -- skh1_") && strings.Contains(list[0].Windows, "install.ps1 | iex"), "install commands")
	saved, e := loadConfig(server.Home)
	check(t, e)
	require(t, saved.PublicURL == s.URL, "public URL not recorded")

	// A wrong token is rejected before anything is written.
	home := filepath.Join(t.TempDir(), "client")
	bad := encodeInvite(invite{URL: s.URL, Read: strings.Repeat("x", 32)})
	_, e = join(ctx, home, []string{bad, "--no-service"}, nil)
	require(t, e != nil && !exists(filepath.Join(home, "config.json")), "bad invite left configuration behind")

	// Joining through stdin installs skills into the default provider roots.
	res, e := join(ctx, home, []string{"--no-service"}, strings.NewReader(list[0].Code+"\n"))
	check(t, e)
	j := res.(joined)
	require(t, j.Role == "read" && j.Skills == 1 && len(j.Providers) == 4, fmt.Sprintf("unexpected join result %+v", j))
	for _, p := range []string{".agents/skills", ".claude/skills", ".gemini/config/skills", ".config/opencode/skills"} {
		require(t, exists(filepath.Join(h, p, "skill-creator", "SKILL.md")), "creator missing under "+p)
	}
	require(t, strings.Contains(j.Text(), "Installed 1 skill(s)"), "join summary")

	// Re-joining the same registry upgrades the stored token; another registry is refused.
	write := encodeInvite(invite{URL: s.URL, Write: testKeys.Write})
	res, e = join(ctx, home, []string{write, "--no-service"}, nil)
	check(t, e)
	require(t, res.(joined).Role == "write", "token not upgraded")
	c, e := loadConfig(home)
	check(t, e)
	tok, e := c.token(true)
	check(t, e)
	require(t, tok == testKeys.Write, "write token not saved")
	s2 := httptest.NewServer(r)
	defer s2.Close()
	_, e = join(ctx, home, []string{encodeInvite(invite{URL: s2.URL, Read: testKeys.Read}), "--no-service"}, nil)
	require(t, e != nil && strings.Contains(e.Error(), "already uses"), "joined a second registry over the first")
}

func TestSelfUpdate(t *testing.T) {
	asset := "skillhub-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	payload := []byte("new binary " + asset)
	sums := digest(payload) + "  " + asset + "\n" + strings.Repeat("0", 64) + "  other\n"
	served := payload
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprint(w, `{"tag_name":"v9.9.9"}`)
		case "/o/r/releases/download/v9.9.9/SHA256SUMS":
			fmt.Fprint(w, sums)
		case "/o/r/releases/download/v9.9.9/" + asset:
			w.Write(served)
		default:
			http.NotFound(w, q)
		}
	}))
	defer gh.Close()
	oldAPI, oldWeb, oldSmoke := githubAPI, githubWeb, smokeTest
	defer func() { githubAPI, githubWeb, smokeTest = oldAPI, oldWeb, oldSmoke }()
	githubAPI, githubWeb = gh.URL, gh.URL
	t.Setenv("SKILLHUB_REPO", "o/r")
	smoked := ""
	smokeTest = func(p, tag string) error { smoked = tag; return nil }
	ctx := context.Background()

	tag, e := latestTag(ctx)
	check(t, e)
	require(t, tag == "v9.9.9", "latest tag")

	exe := filepath.Join(t.TempDir(), "skillhub")
	check(t, os.WriteFile(exe, []byte("old"), 0755))
	served = []byte("tampered")
	e = installRelease(ctx, exe, tag)
	require(t, e != nil && contents(exe) == "old", "tampered download replaced the binary")

	served = payload
	check(t, installRelease(ctx, exe, tag))
	require(t, bytes.Equal([]byte(contents(exe)), payload) && smoked == "v9.9.9", "binary not replaced after verification")
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".skillhub-update-*"))
	require(t, len(leftovers) == 0, "temporary update file left behind")

	r := updateResult{From: "v9.9.9", To: "v9.9.9"}
	require(t, strings.Contains(r.Text(), "up to date"), "up-to-date text")
}
