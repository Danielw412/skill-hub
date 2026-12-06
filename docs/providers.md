# Providers

SkillHub does not plug into a provider's process. It places each skill in the personal skills directory that the provider already scans, so the skill shows up in the provider's own skill list, slash commands or picker.

## Default directories

`skillhub init` configures these four providers. A root that does not exist yet is created, with private permissions, the first time a skill is installed there.

| Kind | Linux path | Windows path |
| --- | --- | --- |
| `codex` | `~/.agents/skills` | `%USERPROFILE%\.agents\skills` |
| `claude` | `$CLAUDE_CONFIG_DIR/skills`, else `~/.claude/skills` | same, under `%USERPROFILE%` |
| `antigravity` | `~/.gemini/config/skills` | `%USERPROFILE%\.gemini\config\skills` |
| `opencode` | `$OPENCODE_CONFIG_DIR/skills`, else `$XDG_CONFIG_HOME/opencode/skills`, else `~/.config/opencode/skills` | same, under `%USERPROFILE%` |

These paths were checked against each provider's documentation and against the provider definitions in [vercel-labs/skills](https://github.com/vercel-labs/skills):

- [Codex skills](https://developers.openai.com/codex/skills/)
- [Claude Code skills](https://code.claude.com/docs/en/skills)
- [Antigravity skills](https://antigravity.google/docs/skills)
- [OpenCode skills](https://opencode.ai/docs/skills/)

OpenCode also scans `~/.claude/skills` and `~/.agents/skills`. It may list a skill more than once, which does no harm.

## Configuring providers

Providers live in the `providers` array of `config.json`:

```json
{
  "url": "https://hub.example.ts.net:8731",
  "listen": "127.0.0.1:8731",
  "providers": [
    {"kind": "codex"},
    {"kind": "claude"},
    {"kind": "claude", "config_dir": "~/claude-work"},
    {"kind": "antigravity"},
    {"kind": "opencode"},
    {"kind": "container", "path": "/srv/agents/skills", "copy": true}
  ]
}
```

| Field | Meaning |
| --- | --- |
| `kind` | One of the four built-in kinds, or any label when `path` or `config_dir` is given. |
| `config_dir` | The provider's configuration directory. SkillHub uses its `skills` child. |
| `path` | The exact skills directory. Use `path` or `config_dir`, not both. |
| `copy` | Install full copies instead of links. Use this for containers, network shares and tools that do not follow links. |

Paths may use `~/`, `$VAR` and `${VAR}` on both platforms. An unset variable is an error, not an empty string. Variables are expanded **in the daemon's environment**, which for a service may differ from your shell's. Literal absolute paths are the most reliable choice for service-run daemons.

Use `skillhub add KIND PATH [--copy]` to append an entry without editing JSON. Run `skillhub sync` after any change.

Rules enforced on every sync:

- Roots must be absolute, distinct and not nested inside one another or inside the SkillHub home.
- A root and its ancestors must not be symlinks or junctions. Configure the resolved physical path instead. The managed entries *inside* a root may be links.
- Removing a root from the list retires the entries SkillHub created there on the next sync.

## Multiple instances

Run **one daemon per OS user** and list every skills directory that user's provider instances use. Some examples:

- A second Claude Code profile with `CLAUDE_CONFIG_DIR=~/claude-work` → `{"kind":"claude","config_dir":"~/claude-work"}`
- A Codex instance with its own `CODEX_HOME` that reads `$CODEX_HOME/skills` → `{"kind":"codex","config_dir":"/abs/path/to/codex-home"}`
- An Antigravity data root at a custom location → `{"kind":"antigravity","path":"/abs/path/config/skills"}`

Before adding a path, check whether it already resolves to a configured root through a symlink. If so, adding it is redundant and SkillHub rejects it as unsafe. Every instance then shares the same canonical cache.

## Containers

Pick one of two approaches:

1. **Copy export (simplest).** Add `{"kind":"container","path":"/srv/skillhub-export","copy":true}` and bind-mount that directory read-only at the container provider's skills path:

   ```sh
   docker run -v /srv/skillhub-export:/root/.claude/skills:ro …
   ```

2. **Links.** Bind the host provider directory **and** `<home>/cache/objects` read-only at the same absolute paths inside the container, so the symlink targets resolve there too. Do not bind the rest of the SkillHub home, because it contains tokens.

In both cases the daemon runs on the host, so the container needs no registry token. To author skills inside a container, give it its own SkillHub home with `skillhub --home /path init …` and the token appropriate to its permissions.

## Refresh behavior

The daemon updates files within about a second of a publish. Whether a running agent session notices depends on the provider. SkillHub **never** restarts sessions.

| Provider | Behavior | If a change is missing |
| --- | --- | --- |
| Codex | Follows symlinked skill directories and detects changes | Refresh the skills list or start a new session |
| Claude Code | Interactive sessions watch an existing skills directory | Start a new conversation. A skill already loaded into a conversation keeps its old text. |
| Antigravity CLI | Turns skills into slash commands | `/skills reload` or a new conversation |
| OpenCode | Builds its list per workspace | Reopen the workspace or start a new session |

### T3 Code

[T3 Code](https://github.com/pingdotgg/t3code) shows each provider's skills in its picker from per-instance provider snapshots. It needs no modification. Refresh the provider, or start a new thread, if the picker is stale. Codex ships its own system `skill-creator`, so the picker may show two entries with that name. The SkillHub one's description mentions SkillHub.

## Universal fallback

Any agent that can run shell commands can use skills without native discovery:

> Run `skillhub read meeting-notes` and follow it.

`skillhub list` and `skillhub search QUERY` help the agent find the right skill. `read` prints the skill's directory, so the agent can open bundled scripts and references.

## Adding a provider kind

Built-in kinds are just default paths. Any provider that scans a directory of `<name>/SKILL.md` folders already works with an explicit `path`. To add a built-in default, add a `case` in `Provider.root()` in [`config.go`](../config.go). If the new kind should be enabled by default, also add it to `initConfig`, then add the path to this page.

## Verification status

| Provider | Verified on Linux |
| --- | --- |
| Codex CLI 0.174 | `skills/list` returns the SkillHub-managed skill |
| Claude Code 2.1 | The init command list includes the skill and its description |
| OpenCode 2.4 | `GET /api/skill` returns the managed path after a workspace session starts |
| Antigravity CLI | The configured path resolves to the installed skill. The interactive picker is not yet confirmed. |

None of these checks has been repeated on Windows. Please [open an issue](https://github.com/Danielw412/skill-hub/issues) with your results.
