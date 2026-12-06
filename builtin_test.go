package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reopen(t *testing.T, dir string) *registry {
	t.Helper()
	r, e := openRegistry(dir, testKeys)
	check(t, e)
	r.unlock()
	return r
}

// rewriteCatalog edits registry.json while no registry has it open.
func rewriteCatalog(t *testing.T, dir string, edit func(*catalog)) {
	t.Helper()
	var c catalog
	check(t, readJSON(filepath.Join(dir, "registry.json"), &c))
	edit(&c)
	check(t, saveJSON(filepath.Join(dir, "registry.json"), c, true))
}

func TestBundledCreatorSeedsWholeDirectory(t *testing.T) {
	dir := t.TempDir()
	r := reopen(t, dir)
	head := r.head(builtinName)
	require(t, head.Revision == 1 && r.data.Builtin == head.Hash, "seed not recorded")
	b, e := os.ReadFile(r.blob(head.Hash))
	check(t, e)
	out := t.TempDir()
	m, e := unpack(b, out, builtinName)
	check(t, e)
	require(t, strings.Contains(m.Description, "SkillHub"), "description should mention SkillHub")
	for _, f := range []string{"SKILL.md", "LICENSE.txt", "agents/openai.yaml", "references/skillhub-cli.md", "references/workflows.md", "references/output-patterns.md", "references/sample-requests.md"} {
		require(t, exists(filepath.Join(out, filepath.FromSlash(f))), "bundled creator is missing "+f)
	}
	// Every reference linked from SKILL.md must exist.
	md := contents(filepath.Join(out, "SKILL.md"))
	for _, part := range strings.Split(md, "](references/")[1:] {
		ref := part[:strings.Index(part, ")")]
		require(t, exists(filepath.Join(out, "references", ref)), "broken link to references/"+ref)
	}
	// Packing is deterministic, so restarting never republishes.
	r = reopen(t, dir)
	require(t, r.data.Revision == 1, "restart republished the bundled creator")
}

func TestBundledCreatorUpgradesOnlyWhenUntouched(t *testing.T) {
	dir := t.TempDir()
	r := reopen(t, dir)
	current := r.head(builtinName).Hash

	// A registry created by an older release: one seeded version and no recorded hash.
	old := archive(t, builtinName, "old bundled instructions")
	check(t, atomicWrite(r.blob(digest(old)), old, false))
	rewriteCatalog(t, dir, func(c *catalog) {
		v := c.History[builtinName][0]
		v.Hash, v.Size = digest(old), len(old)
		c.History[builtinName] = []Version{v}
		c.Builtin = ""
	})
	r = reopen(t, dir)
	head := r.head(builtinName)
	require(t, head.Hash == current && head.Revision == 2 && len(r.data.History[builtinName]) == 2, "untouched legacy creator was not upgraded")
	require(t, r.data.Builtin == current, "upgrade not recorded")

	// The user customizes it. A later release with different bundled content leaves it alone.
	r, e := openRegistry(dir, testKeys)
	check(t, e)
	custom, e := r.publish(builtinName, head.Revision, archive(t, builtinName, "my own creator"))
	check(t, e)
	r.unlock()
	rewriteCatalog(t, dir, func(c *catalog) { c.Builtin = digest(old) })
	r = reopen(t, dir)
	require(t, r.head(builtinName).Hash == custom.Hash, "customized creator was overwritten")

	// A legacy registry whose creator was already edited is also left alone.
	rewriteCatalog(t, dir, func(c *catalog) { c.Builtin = "" })
	r = reopen(t, dir)
	require(t, r.head(builtinName).Hash == custom.Hash, "edited legacy creator was overwritten")
}
