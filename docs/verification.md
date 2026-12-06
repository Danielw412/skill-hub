# Verification record

Verified on a Linux AMD64 host on December 5, 2026, with a release built by Go 1.26.10 with CGO disabled. Each release binary contains the server, daemon and CLI.

## Synchronization and CLI

The integration suite starts real loopback HTTP servers and clients with separate temporary homes, credentials, staging areas and provider directories. It transfers complete gzip archives over HTTP and uses real SSE subscriptions and filesystem operations.

| Acceptance case | Verification |
| --- | --- |
| Create, update and delete on connected clients | `TestSSEStartupRaceReconnectAndOffline` runs two daemons and verifies file contents and disappearance of deleted provider entries. It forces a publication between a manifest snapshot and its delivery to the first client. |
| Reconnect after missed changes | The test drops the live HTTP connections and commits while clients are disconnected. Both daemons reconnect and converge without a manual sync. |
| Transfer only changes and remain usable offline | The test counts archive requests, verifies unchanged syncs fetch zero archives, takes the server offline, and reads the cached creator. |
| Preserve working skills on transfer failure | `TestInterruptedDownloadAndProviderOwnership` exercises truncated HTTP bodies and wrong hashes, then checks that linked and copied installations still contain the prior version. |
| Preserve unrelated provider files | The same test places an existing unmanaged directory under the incoming skill name and adds a local file to a managed copy. Both survive registry updates and deletion. |
| Multiple provider instances and custom roots | The tests install into separate instances of the same provider, a forced-copy destination and a manually specified path. `TestProviderPaths` checks environment expansion and root overlap rejection. |
| Concurrent edits and immutable history | `TestRegistryAuthorizationPreconditionsAndPersistence` races two writers at the same base. Exactly one succeeds. It also checks deletion, stale recreation, rollback and reopening the registry. |
| Safe extraction and authorization | Archive tests cover path escape, unsafe components, special files, hard links, symlinks, duplicate or conflicting names, bad checksums, oversized input and entry limits. Registry tests check anonymous requests, read-only writes and missing preconditions. |
| Recover an interrupted provider replacement | `TestRecoverProviderRename` resumes a journaled replacement after the previous copy has moved aside. |
| Noninteractive management | `TestManagementCLI` exercises initialization, creation, editing, validation, publication, import, custom paths, local and historical reads, search, status, doctor, sync, history, conflict handling, deletion, rebase and rollback with JSON output. |
| Optional Git import | A temporary client staged and validated `skills/algorithmic-art` directly from the default branch of the public Anthropic skills repository. |
| Built-in instructions | The creator passed the supplied skill validator. A fresh registry seeds it and two independent clients receive it without per-skill setup. |

On this host, the test suite also passed under the Go race detector. The release script built Linux AMD64, Linux ARM64, Windows AMD64 and Windows ARM64. File-format inspection confirmed static Linux ELF and Windows PE executables of the intended architectures, and all four release checksums passed.

## Live deployment

- Both systemd user services were enabled and started. User lingering was already enabled. `skillhub doctor` reported matching local and server revisions and healthy entries in the four default provider roots.
- Tailscale Serve exposes a dedicated private HTTPS port. An anonymous request returned 401. A read token retrieved the manifest and the SSE stream through HTTPS.
- A fresh, read-only client on this machine used the tailnet URL and a separate temporary provider root. Its first sync downloaded one archive and installed the creator. Its second sync downloaded zero.
- Codex CLI 0.174.0 returned the enabled managed creator from `skills/list` in the T3 Codex instance with its custom shadow home. It also returned Codex’s own system skill of the same name. T3’s picker can deduplicate these entries. The SkillHub description or `skillhub read skill-creator` identifies the shared one.
- Claude Code 2.1.337 returned the SkillHub creator and its description in its initialization command list.
- OpenCode 2.4.5 returned `~/.config/opencode/skills/skill-creator/SKILL.md` from `GET /api/skill` after initializing a disposable workspace session. A standalone API query before workspace initialization returned an empty list.
- The active T3 Antigravity instance’s `config/skills` resolves to `~/.gemini/config/skills`, and following its creator entry opened the canonical `SKILL.md`. A disposable TUI opened at workspace trust onboarding, so slash-command completion remains unverified. In a trusted workspace, use `/skills reload` and look for `/skill-creator`.

These checks used provider discovery and metadata interfaces. The T3 picker itself was not exercised interactively. No agent session was restarted.

## Idle footprint

The live user services had one connected daemon, four provider roots, one skill and no registry writes. The SSE keepalive interval was 30 seconds. Two samples 65.06 seconds apart were taken from `/proc/PID/status`, `/proc/PID/stat` and `ss -tinp`.

| Process | RSS at start | RSS at end | User + system CPU tick change |
| --- | ---: | ---: | ---: |
| Registry | 8,960 KiB | 9,036 KiB | 0 |
| Daemon | 8,124 KiB | 8,204 KiB | 0 |

The clock resolution was 100 ticks/second. CPU consumption below that resolution cannot be quantified from this sample. The persistent connection received **36 bytes** of TCP payload and sent **0 bytes** during the interval, consistent with two chunked SSE comments. A separate idle HTTP connection closed. These are loopback TCP payload counters and exclude IP, TCP, TLS and Tailscale overhead. RSS depends on skill sizes, recent uploads, Go version and garbage collection.

## Remaining verification and tradeoffs

- Linux AMD64 was run here. On GitHub Actions, the full suite, including the integration tests that create provider junctions and copies, also passes under the race detector on `windows-latest`. ARM64 artifacts are cross-compiled only. Windows logon startup and provider discovery on a physical Windows machine are still unverified.
- A multi-host trial still needs a second physical machine. The integration tests use independent clients on one host, and the deployment test uses the real tailnet TLS endpoint. For a physical trial, start a daemon on the second machine, publish a uniquely named draft on the first, inspect its provider entry on the second, then disconnect the second, update and reconnect. Delete the test skill using its latest revision. Existing unrelated skills should still be present.
- On Windows, use `Get-Item -Force <provider-skills>\<skill-name> | Select-Object LinkType,Target` to inspect a junction. Add a second provider path with `--copy` to verify fallback ownership. After sign-out and sign-in, `skillhub status` should report a running daemon. To remove automatic startup, remove only the `SkillHub-daemon` value from the current user’s Run key.
- Run the daemon and cache on private local storage. A Linux filesystem must support no-replace renames and file locking. Network shares vary in their locking, directory replacement and junction behavior. SkillHub trusts the local user to protect the private cache, ledger, staging area and provider roots from concurrent hostile modification.
- The server keeps history and rewrites a compact catalog on each commit. This trades write scalability for simple backups and recovery on a personal registry. The current roles use shared read and write tokens. Individual device revocation requires rotating the relevant role token.
- Installers must provision the executable and credentials once per environment. This implementation relies on native discovery and the universal CLI. It ships no T3 modification or MCP server.

