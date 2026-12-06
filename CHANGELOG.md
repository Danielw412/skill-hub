# Changelog

All notable changes are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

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
