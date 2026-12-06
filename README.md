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

- **One-command setup.** One command sets up the registry host and prints a join command for every other machine. `skillhub update` upgrades from GitHub Releases.
- **One static executable.** The same binary is the registry server, the client daemon and the CLI. It needs no Docker, database, Node.js, Python or runtime Git.
- **Push-based sync.** Each daemon keeps one Server-Sent Events connection open and downloads only changed skills. It reconciles against the full manifest whenever it reconnects. It does not poll.
- **Works offline.** Installed skills stay in a local content-addressed cache. A failed sync or an offline server never removes them.
- **Safe provider integration.** SkillHub uses per-skill symlinks on Linux and directory junctions on Windows, with a copy fallback. An ownership ledger ensures it changes only entries it created. It leaves your existing skills alone.
- **Versioned and conflict-safe.** Every change is an immutable revision. Writes need a version precondition, so concurrent edits are rejected rather than lost. History, rollback and deletion are built in.
- **Agent-friendly CLI.** Every command can run noninteractively, emit JSON and return a meaningful exit code. The bundled `skill-creator` skill, adapted from OpenAI's, teaches any agent to design, validate and publish well-structured skills. Registries keep it current automatically unless you have customized it.
- **Lightweight.** In a measured idle sample, the registry and one daemon used about 17 MiB of combined RSS and no measurable CPU. Keepalives used about 36 bytes per minute. See [the verification record](docs/verification.md).

## Quick start

You need one always-on Linux machine for the registry and a private network to reach it. Setup automates [Tailscale Serve](https://tailscale.com/kb/1242/tailscale-serve) if it is installed. Any HTTPS reverse proxy also works.

### 1. Registry host: one command

```sh
curl -fsSL https://github.com/Danielw412/skill-hub/releases/latest/download/install.sh | sh -s -- --server
```

This command:

- Downloads and verifies the release binary.
- Creates random access tokens.
- Starts the registry and a local sync daemon as systemd user services.
- Publishes the registry on your tailnet over HTTPS.
- Prints a one-line join command for each other machine.

```text
Connect a machine that can also create and publish skills:
  Linux:    curl -fsSL …/install.sh | sh -s -- skh1_eyJ1cmwi…
  Windows:  $env:SKILLHUB_INVITE='skh1_eyJ1cmwi…'; irm …/install.ps1 | iex
```

Run `skillhub invite` at any time to show them again.

### 2. Every other machine: paste the printed command

On Linux, paste the printed `curl` line. On Windows, paste the printed PowerShell line into a normal (non-administrator) PowerShell window.

The command installs SkillHub, connects it to your registry and installs your skills into every provider. It also starts background sync, which restarts automatically at login. The *invite* (`skh1_…`) holds the registry address and an access token. Treat it like a password. To keep it out of shell history, run the installer without it, and it prompts for the invite instead.

### 3. Create a skill

Ask any configured agent:

> $skill-creator Create a skill that summarizes meeting notes into decisions and action items.

The agent stages, validates and publishes the skill. Every connected machine installs it within moments. You can also do it by hand:

```sh
skillhub create meeting-notes "Summarize meeting notes into decisions and action items."
# edit SKILL.md and add scripts/, references/ or assets/ in the printed directory
skillhub validate meeting-notes
skillhub publish meeting-notes
```

Drafts stay local until you run `publish`.

### Updating

```sh
skillhub update
```

This downloads the latest release, verifies its checksum, replaces the binary and restarts the services. Re-running the install command does the same.

For manual installation, a non-Tailscale proxy, backups and uninstalling, see the [deployment guide](docs/deployment.md).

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

[MIT](LICENSE), except for the bundled skill in [`builtin/skill-creator/`](builtin/skill-creator), which is adapted from OpenAI's skill-creator and distributed under the [Apache License 2.0](builtin/skill-creator/LICENSE.txt).
