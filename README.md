# SkillHub

[![Test and build](https://github.com/Danielw412/skill-hub/actions/workflows/test.yml/badge.svg)](https://github.com/Danielw412/skill-hub/actions/workflows/test.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Create a skill once, publish it once and use it everywhere.**

SkillHub is a small, self-hosted registry and sync daemon for [Agent Skills](https://agentskills.io/specification). Run the registry on one always-on machine. Each Linux or Windows machine runs a client daemon, which installs published skills into the directories that Codex, Claude Code, Antigravity CLI and OpenCode already scan. The skills appear in each provider's existing skill list without per-skill setup or changes to the provider.

```
             publish                               SSE "revision N"
  you / agent ───────▶  skillhub serve  ─────────────────────────────▶  skillhub daemon (each machine)
                        (registry, one host)  ◀── GET manifest/archive ──   │
                                                                          ├─▶ ~/.agents/skills/<name>         (Codex)
                                                                          ├─▶ ~/.claude/skills/<name>         (Claude Code)
                                                                          ├─▶ ~/.gemini/config/skills/<name>  (Antigravity CLI)
                                                                          └─▶ ~/.config/opencode/skills/<name> (OpenCode)
```

## Features

- **One static executable.** The same binary is the registry server, the client daemon and the CLI. It needs no Docker, database, Node.js, Python or runtime Git.
- **Push-based sync.** Each daemon keeps one Server-Sent Events connection open and downloads only changed skills. It reconciles against the full manifest whenever it reconnects. It does not poll.
- **Works offline.** Installed skills stay in a local content-addressed cache. A failed sync or an offline server never removes them.
- **Safe provider integration.** SkillHub uses per-skill symlinks on Linux and directory junctions on Windows, with a copy fallback. An ownership ledger ensures it changes only entries it created. It leaves your existing skills alone.
- **Versioned and conflict-safe.** Every change is an immutable revision. Writes need a version precondition, so concurrent edits are rejected rather than lost. History, rollback and deletion are built in.
- **Agent-friendly CLI.** Every command can run noninteractively, emit JSON and return a meaningful exit code. The bundled `skill-creator` skill teaches agents to author and publish skills.
- **Lightweight.** In a measured idle sample, the registry and one daemon used about 17 MiB of combined RSS and no measurable CPU. Keepalives used about 36 bytes per minute. See [the verification record](docs/verification.md).

## Quick start

You need one always-on machine for the registry. Clients need a private route to it. The documentation uses [Tailscale Serve](https://tailscale.com/kb/1242/tailscale-serve), but any HTTPS reverse proxy on a private network works.

### 1. Install the binary

Download the executable for your platform from [Releases](https://github.com/Danielw412/skill-hub/releases) or [build it from source](#build-from-source). Put it on your `PATH` as `skillhub` (Linux) or `skillhub.exe` (Windows).

### 2. Start the registry (Linux)

```sh
skillhub init --server               # creates config and random read/write tokens
skillhub install-service serve       # systemd user unit for the registry
skillhub install-service daemon      # this machine is also a client
tailscale serve --bg --https=8731 http://127.0.0.1:8731
```

The registry listens only on `127.0.0.1:8731`, and Tailscale provides private HTTPS. The tokens are in `~/.config/skillhub/tokens.json`. Give clients the `read` token if they only receive skills, or the `write` token if they may also publish.

### 3. Connect a client

**Linux**

```sh
export SKILLHUB_WRITE_TOKEN='<token>'   # or SKILLHUB_READ_TOKEN
skillhub init https://<server>.<tailnet>.ts.net:8731
unset SKILLHUB_WRITE_TOKEN
skillhub sync
skillhub install-service daemon
skillhub doctor
```

**Windows (PowerShell, as your normal user)**

```powershell
$env:SKILLHUB_WRITE_TOKEN = "<token>"   # or SKILLHUB_READ_TOKEN
skillhub init https://<server>.<tailnet>.ts.net:8731
Remove-Item Env:SKILLHUB_WRITE_TOKEN
skillhub sync
skillhub install-service daemon
Start-Process skillhub -ArgumentList daemon -WindowStyle Hidden
skillhub doctor
```

`init` stores the token in your private SkillHub home. You can then clear the environment variable. The [deployment guide](docs/deployment.md) explains each step and also covers upgrades, backups, token rotation and uninstalling.

### 4. Create a skill

Ask any configured agent:

> $skill-creator Create a skill that summarizes meeting notes into decisions and action items.

The agent stages, validates and publishes the skill. Every connected machine installs it within moments. You can also create one manually:

```sh
skillhub create meeting-notes "Summarize meeting notes into decisions and action items."
# edit SKILL.md and add scripts/, references/ or assets/ in the printed directory
skillhub validate meeting-notes
skillhub publish meeting-notes
```

Drafts stay local until you run `publish`.

## Supported providers

| Provider | Default skills directory |
| --- | --- |
| Codex | `~/.agents/skills` |
| Claude Code | `$CLAUDE_CONFIG_DIR/skills` or `~/.claude/skills` |
| Antigravity CLI | `~/.gemini/config/skills` |
| OpenCode | `$OPENCODE_CONFIG_DIR/skills`, `$XDG_CONFIG_HOME/opencode/skills` or `~/.config/opencode/skills` |

Custom configuration directories, multiple instances of one provider, containers and arbitrary extra paths are supported. The [providers guide](docs/providers.md) covers refresh behavior and T3 Code. An agent without native discovery can run `skillhub list`, `skillhub search` and `skillhub read`.

## Documentation

| Document | Contents |
| --- | --- |
| [Architecture](docs/architecture.md) | Components, on-disk layout, sync protocol and design tradeoffs |
| [Deployment](docs/deployment.md) | Server, Linux and Windows clients, Tailscale, upgrades, backup and uninstall |
| [CLI reference](docs/cli.md) | Every command, JSON output, exit codes and the authoring workflow |
| [Providers](docs/providers.md) | Discovery paths, custom instances, containers and refresh behavior |
| [HTTP API](docs/api.md) | Endpoints, authentication, preconditions and the event stream |
| [Security](SECURITY.md) | Threat model, safeguards and vulnerability reporting |
| [Verification](docs/verification.md) | Acceptance tests, live checks and the idle resource measurement |

## Build from source

Requires Go 1.22 or newer.

```sh
git clone https://github.com/Danielw412/skill-hub.git
cd skill-hub
go test -race ./...
go build -o skillhub .            # current platform
sh scripts/release.sh             # Linux and Windows on amd64 and arm64, into dist/
```

There are two direct dependencies. `golang.org/x/sys` handles file locking, no-replace renames, Windows junctions and startup entries. `gopkg.in/yaml.v3` parses skill frontmatter.

## Status and limitations

SkillHub is a personal infrastructure tool. It is not designed as a multi-tenant service. Known gaps:

- The Linux build has been tested end to end against real providers. CI runs the full suite, including junction and copy installation, on Windows. Logon startup and provider discovery have not yet been checked on a physical Windows machine.
- Access uses two shared tokens, one for reading and one for writing. Revoking a single device requires rotating the token for its role.
- The registry keeps every version forever and rewrites a compact JSON catalog on each commit. This is suitable for personal or small-team scale.
- Antigravity CLI resolves the installed path correctly. Its interactive slash-command picker has not been confirmed in automated tests.

See [CONTRIBUTING.md](CONTRIBUTING.md) to get involved.

## License

[MIT](LICENSE)
