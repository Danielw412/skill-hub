# Changelog

All notable changes are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-06

### Changed

- The bundled `skill-creator` is now a full skill adapted from OpenAI's skill-creator (Apache License 2.0). It covers answering questions about skills, design principles, frontmatter rules, progressive disclosure, workflow and output patterns, portable scripts, importing, conflicts, and a CLI guide. Codex shows it as "SkillHub Skill Creator".
- Registries upgrade the bundled `skill-creator` automatically when it has not been customized. Edited versions are never overwritten.
- `publish`, `delete` and `rollback` apply the change to the local machine immediately. `publish` reports this as `installed_here`.
- Publishing a draft from a read-only machine now exits 3 (not authorized), with a hint to rejoin with a publisher invite.

### Added

- `search QUERY --remote` searches the whole registry.
- With `--json`, `skillhub edit` reports `unpublished` for an existing draft, saying whether it differs from the published version it is based on.

### Fixed

- Packing and copy fingerprints ignore `__pycache__`, `*.pyc`, `.DS_Store`, `Thumbs.db` and `desktop.ini`. Testing a script no longer leaks caches into a published skill, and running a script inside a copy-mode installation no longer blocks its updates.

## [0.1.1] - 2026-12-06

### Fixed

- Windows installer aborted on fresh machines under Windows PowerShell 5.1, which treats native stderr output as a terminating error.
- Windows PowerShell 5.1 mangled invites piped to `skillhub join`. `join` now reads `SKILLHUB_INVITE`, and invite parsing ignores encoding noise and line breaks.

### Added

- CI runs both installers end to end, including under Windows PowerShell 5.1. It covers join, junctions, daemon start and the upgrade path.

## [0.1.0] - 2026-12-06

### Added

- One-command installers (`install.sh`, `install.ps1`) published with each release. They verify the download's checksum and set up the machine.
- `skillhub setup`: makes this machine the registry host in one step, with tokens, services, Tailscale Serve, lingering and printed invites.
- Invites (`skh1_…`) and `skillhub invite`: carry the registry URL and one token in a single string.
- `skillhub join`: connects a machine with an invite, after testing it, and runs configure, sync and service installation in one step.
- `skillhub update`: verified self-update from GitHub Releases, followed by a service restart.
- On Windows, `install-service daemon` now also starts the daemon immediately.
- MIT license, public documentation (architecture, deployment, CLI, providers, API, security) and contribution guide.
- `skillhub version` command. Release builds embed the version from the Git tag.
- Tag-triggered release workflow that publishes binaries and checksums.

## Initial implementation

- Filesystem-backed registry with immutable content-addressed archives, monotonic revisions, history, deletion and rollback.
- Bearer-token authentication with separate read and write roles, and `If-Match` preconditions on every mutation.
- Server-Sent Events change stream. The client daemon subscribes before reconciling and reconnects with jittered exponential backoff.
- Content-addressed client cache with size and hash verification and offline operation.
- Provider integration for Codex, Claude Code, Antigravity CLI and OpenCode, using symlinks, Windows junctions or copies, plus an ownership ledger and journaled replacement.
- Noninteractive CLI with JSON output and stable exit codes. It includes staging, validation, publishing, local and Git import, search, read, history, rollback, sync, status, doctor and service installation.
- Bundled provider-agnostic `skill-creator` skill.

[Unreleased]: https://github.com/Danielw412/skill-hub/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/Danielw412/skill-hub/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/Danielw412/skill-hub/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/Danielw412/skill-hub/releases/tag/v0.1.0
