# SkillHub

SkillHub distributes complete Agent Skills from one private registry to your Linux and Windows machines. Each machine runs one small daemon. Publish a staged change once and connected machines install it through their providers’ existing discovery directories.

The same executable runs the server, daemon and CLI. The registry uses ordinary files. The daemon uses one Server-Sent Events subscription and keeps its last good local cache offline.

## This server

The Linux user services `skillhub-serve` and `skillhub-daemon` run under Daniel’s account on `latitude7370`. The registry listens on `127.0.0.1:8731`. Its tailnet URL is **https://latitude7370.tail789481.ts.net:8731**. The executable is installed at `~/.local/bin/skillhub` and its private state is under `~/.config/skillhub`.

Run `skillhub status` for local state and `skillhub doctor` to check the server and provider entries. The first registry revision contains the bundled `skill-creator`. On a configured machine, ask your agent:

> $skill-creator Create a skill that summarizes meeting notes.

The creator stages the directory, validates it and explicitly publishes the result. A draft-only request stays local. If your picker has two skills named `skill-creator`, select the one whose description mentions SkillHub. The universal invocation is **“Run `skillhub read skill-creator` and follow it to create a skill that summarizes meeting notes.”**

## Install another machine

1. Copy the release executable for the machine’s OS and architecture to a permanent location on its PATH. Rename it to `skillhub` on Linux or `skillhub.exe` on Windows. Check its SHA-256 against `dist/SHA256SUMS`. A compiled executable needs no language runtime.
2. Connect the machine to the tailnet. Provision the read token for a receiving machine, or the write token for a machine authorized to publish. The write token also permits reading. Transfer just the needed value from the server’s private `tokens.json` through your usual secret channel.
3. Initialize the client, sync it, and enable user startup. Run these commands as the user who runs the provider.

Linux, with the token already supplied in `SKILLHUB_READ_TOKEN` or `SKILLHUB_WRITE_TOKEN`:

```sh
skillhub init https://latitude7370.tail789481.ts.net:8731
skillhub sync
skillhub install-service daemon
skillhub doctor
```

Windows PowerShell, with a read token provisioned as a private file:

```powershell
$env:SKILLHUB_READ_TOKEN = (Get-Content -Raw "$env:USERPROFILE\skillhub-read-token.txt").Trim()
skillhub init https://latitude7370.tail789481.ts.net:8731
Remove-Item Env:SKILLHUB_READ_TOKEN
skillhub sync
skillhub install-service daemon
Start-Process skillhub -ArgumentList daemon -WindowStyle Hidden
skillhub doctor
```

`init` saves supplied credentials in the user’s private SkillHub home. Linux uses mode 0600. On Windows use the user profile with its private ACL. The Windows startup entry is per-user under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` and takes effect at sign-in. The example also starts the daemon immediately. On Linux, `install-service` enables **and starts** a systemd user unit. On a headless server enable user lingering if the service must run after logout.

## Authoring and management

```sh
skillhub create meeting-notes "Summarize meeting notes into decisions and action items."
# Edit SKILL.md and add any scripts, references or assets in the printed directory.
skillhub validate meeting-notes
skillhub publish meeting-notes
skillhub list --remote
skillhub history meeting-notes
```

`edit NAME` returns an existing staging directory or checks out the current registry version into a new one. Publishing keeps the draft and advances its base revision. To discard a draft, move its entire `staging/NAME` parent to a backup location and run `edit` again. Work in staging when authoring. Provider entries point to installed content.

| Command | Use |
| --- | --- |
| `list`, `search QUERY`, `read NAME` | Look up installed skills offline. Plain-text read prints the resource directory and instructions. |
| `read NAME REV`, `history NAME` | Inspect an immutable published version or its history online. |
| `delete NAME CURRENT_REV` | Publish a tombstone. Clients remove owned installations. |
| `rollback NAME REV CURRENT_REV` | Republish the selected historical archive at a new revision, including after deletion. |
| `import DIRECTORY` | Stage an existing skill whose directory name matches its frontmatter. |
| `import HTTPS_GIT_URL [SUBDIR]` | Stage a skill from the default branch of a public HTTPS repository. |
| `add KIND SKILLS_PATH [--copy]` | Register another provider instance or discovery directory. Run `sync` to apply now. |
| `sync`, `status`, `doctor` | Reconcile now, inspect the cache, or diagnose connectivity and ownership. |
| `rebase NAME CURRENT_REV` | Record the current base **after** reconciling a stale draft. |
| `help` | Print the full noninteractive command reference. |

Use `--json` for machine output and `--home DIR` or `SKILLHUB_HOME` for a separate instance. Successful JSON commands write their result to stdout. Errors go to stderr. Exit codes are 0 for success, 1 for operational failure, 2 for usage or an invalid request, 3 for authentication or permission, 4 for conflicts or failed health checks, and 5 for an absent registry or cached skill. Long-running daemons log connection failures to stderr.

A publication uses the draft’s recorded base revision. A new draft uses zero. After a conflict, use `history` and `read NAME REV`, merge the changes in staging, then `rebase`, `validate` and `publish`. A tombstone keeps its revision, so recreating a deleted name also requires acknowledging its current base. A read-only client can stage work and validate it locally.

The optional Git import command uses an installed Git executable, a shallow temporary clone and `git archive`. It reads a tree without a checkout, interactive authentication, hooks or submodule initialization. Normal serving, synchronization, authoring and history work without Git. For a private repository, import its existing local skill subdirectory. Import applies Git’s archive attributes and preserves bundled ordinary files. Review the draft before publishing.

## Providers and T3 Code

| Provider | Default personal skills directory | Discovery and refresh |
| --- | --- | --- |
| Codex | `~/.agents/skills` | Supports directory symlinks and detects changes automatically. Refresh the skills list or start a new session if a change is missing. A custom `CODEX_HOME` can coexist with this user-wide path. |
| Claude Code | `$CLAUDE_CONFIG_DIR/skills` or `~/.claude/skills` | Supports symlinked personal skill folders. Current interactive releases watch an existing skills directory. Bare mode and previously loaded conversation content have different refresh behavior. |
| Antigravity CLI | `~/.gemini/config/skills` | Converts skills to slash commands. Use `/skills reload` or a new conversation after adding a skill. |
| OpenCode | `$OPENCODE_CONFIG_DIR/skills`, otherwise `$XDG_CONFIG_HOME/opencode/skills` or `~/.config/opencode/skills` | Also searches Claude and shared Agent Skills paths. A project skill can take precedence. Reopen the provider workspace if its list is stale. Live refresh across all releases is unverified. |

The discovery paths were checked against the providers’ docs and Vercel’s installer. The reference installer also uses per-skill links and a copy fallback. [Codex skills](https://developers.openai.com/codex/skills/) · [Claude Code skills](https://code.claude.com/docs/en/skills) · [Antigravity skills](https://antigravity.google/docs/skills) · [OpenCode skills](https://opencode.ai/docs/skills/) · [Vercel provider definitions](https://github.com/vercel-labs/skills/blob/71e158fd4abf3aa2f1c9d51d06e83d74a1cfa862/src/agents/definitions.ts) · [Vercel installer](https://github.com/vercel-labs/skills/blob/71e158fd4abf3aa2f1c9d51d06e83d74a1cfa862/src/agents/installer.ts)

T3 Code 0.1.14’s installed picker uses provider snapshots scoped to environment, instance and workspace. It filters enabled, user-invocable entries and deduplicates names. Its client recognizes `/reload-skills` and `/reload-plugins` as refresh triggers. Support for a command still depends on the selected provider. Refresh the provider or open a fresh session if the picker remains stale. SkillHub does not restart agent sessions. The standalone `list`, `search` and `read` commands work in any provider with shell access.

### Multiple instances and containers

Keep one daemon per machine account and point it at all discovery roots used by that account’s provider instances. `config.json` supports repeating the same kind, explicit final paths and instance-specific config directories. For example, this providers array covers two Claude instances and a container export:

```json
[
  {"kind":"codex"},
  {"kind":"claude"},
  {"kind":"claude","config_dir":"~/claude-work"},
  {"kind":"antigravity"},
  {"kind":"opencode"},
  {"kind":"container","path":"~/skillhub-container-skills","copy":true}
]
```

`config_dir` gets a `skills` child. `path` is the final discovery directory. Both accept absolute paths, `~/` and `$VARIABLE` or `${VARIABLE}` on both platforms. For an isolated Codex instance that reads `$CODEX_HOME/skills`, set `config_dir` to that actual home. For an isolated Antigravity data root, point `path` at its actual `config/skills`. Environment variables must be available to the **daemon**. Literal absolute paths are reliable for services. Configured roots must be distinct and outside SkillHub’s private home. If a root or ancestor is itself a symlink or reparse point, configure its resolved physical path. The individual managed skill entries may be links.

For a container, bind the copy-mode export read-only at the container provider’s skills path. Alternatively bind the host provider directory and the **cache/objects directory only** at the same absolute paths visible in its symlinks. With a host-side daemon, a container needs no registry token. To use the authoring CLI inside a container, give its CLI a separate private client home and credentials appropriate to its permissions.

Run `sync` after changing provider configuration. Removing a root from the array and syncing retires its managed entries. Existing unrelated skills, altered copies and mismatched links produce conflicts and remain available for inspection.

## Set up another registry

```sh
skillhub init --server
skillhub install-service serve
skillhub install-service daemon
tailscale serve --bg --https=8731 http://127.0.0.1:8731
```

Use an unused Tailscale HTTPS port on the target machine. The tailnet needs HTTPS certificates enabled and ACLs or grants permitting clients to reach the port. The server binds only to a loopback IP. Change `listen` and the local client’s `url` together in `config.json` when changing the backend port. Remote clients require HTTPS. [Tailscale Serve](https://tailscale.com/kb/1242/tailscale-serve)

The default home is `$XDG_CONFIG_HOME/skillhub` or `~/.config/skillhub` on Linux and `%AppData%\skillhub` on Windows. Back up `registry/` and `tokens.json` privately. Stop the registry during a filesystem backup or use a consistent snapshot. Keep staging directories to preserve unpublished work. The server retains immutable archive blobs and version history indefinitely. To rotate credentials, replace the appropriate random token in the private file, restart the registry and update authorized clients. A server restart closes old SSE connections.

## Protocol and safety

- The compact on-disk registry is a JSON catalog of versions. Its latest record per name forms the manifest, including deletion tombstones. A single process lock prevents two servers from using the same directory, and a mutex serializes commits. Each commit writes the immutable SHA-256-addressed tar.gz blob first, then atomically replaces the catalog before waking subscribers.
- An SSE subscription starts with the current revision. The server captures its revision and change notification channel under the same lock. A client fetches the manifest **after** subscribing, reconciles every head, and checks new events against the revision just installed. A reconnect always reconciles. Jittered exponential backoff ranges from about half a second to one minute. Heartbeats occur every 30 seconds.
- Downloads go into a bounded buffer and must match the manifest’s size and SHA-256. Extraction occurs in a fresh directory. The cache manifest advances only after all required objects are present. A failed transfer leaves the previous installation usable. The daemon installs a canonical tree per live content hash. Linux uses per-skill symlinks and Windows attempts directory junctions. The copy fallback records a random ownership marker and a content fingerprint.
- A persistent ownership ledger journals provider replacements. Each rename refuses to clobber an occupied destination. Recovery completes or restores an interrupted move on the next reconciliation. Copied content is checked before replacement or deletion. There can be a brief interval between the two directory renames. Open files on Windows can defer an update until the next sync.
- Portable archives allow ordinary files and directories, with at most 1,024 entries including directories, 8 MiB compressed, 32 MiB file content, and 1 MiB for `SKILL.md`. YAML frontmatter is capped at 64 KiB. Paths reject traversal, links, special files, reserved Windows names, case collisions and Git internals. Ownership and set-ID bits are discarded. Script execute permission is retained on Linux, and Windows drafts preserve executable flags from an imported or published archive.
- A read bearer token can retrieve the manifest, history, archives and events. A write token can also publish, delete and roll back. Every mutation requires a quoted base revision. Only two uploads are processed concurrently. The sync process treats skill content as data and never runs its scripts. Publishers and agents that subsequently invoke a skill are separate trust decisions.

| API | Result |
| --- | --- |
| `GET /v1/manifest`, `GET /v1/events` | Current heads or a persistent revision stream |
| `GET /v1/skills/NAME`, `GET /v1/skills/NAME/versions/REV` | Current or historical tar.gz archive |
| `GET /v1/skills/NAME/history` | Ordered version records |
| `PUT /v1/skills/NAME` | Publish a complete tar.gz whose root contains `SKILL.md` |
| `DELETE /v1/skills/NAME` | Publish a deletion |
| `POST /v1/skills/NAME/rollback/REV` | Publish a new head referencing that old archive |

Send `Authorization: Bearer …`. Send `If-Match: "0"` for a new name or `If-Match: "REV"` for an existing name, including tombstones. The revision is per skill’s last change, drawn from the registry-wide increasing sequence. Stale writes return 412, missing preconditions 428. The seeded creator can be revised and rolled back. Its deletion is protected. [Agent Skills specification](https://agentskills.io/specification)

## Build and verify

From a checkout with Go 1.22 or newer:

```sh
go test -race ./...
go vet ./...
sh scripts/release.sh
(cd dist && sha256sum -c SHA256SUMS)
```

The release script produces four CGO-disabled executables for Linux and Windows on AMD64 and ARM64. The checked-in CI workflow runs native tests on Linux and Windows and assembles downloadable build artifacts. The two direct Go dependencies handle YAML and OS-specific file operations.

See the [verification record](docs/verification.md) for the measured idle load, acceptance tests, runtime checks and remaining platform coverage.

