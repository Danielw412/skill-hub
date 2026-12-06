# Security

## Reporting a vulnerability

Please **do not** open a public issue for a security problem. Use GitHub's [private vulnerability reporting](https://github.com/Danielw412/skill-hub/security/advisories/new) instead. Include the affected version (`skillhub version`), your platform and steps to reproduce. This is a personal project maintained on a best-effort basis, so the reply may take a few days.

Only the latest release receives fixes.

## Threat model

SkillHub distributes directories that AI agents may later read and run. Treat every published skill as **executable code**. Anyone holding the write token can effectively put instructions and scripts in front of every connected agent.

SkillHub is designed to protect against:

| Threat | Mitigation |
| --- | --- |
| Unauthenticated access | Every request needs a bearer token, compared in constant time. The registry listens on loopback only and is reached through a private HTTPS proxy. Clients refuse plain HTTP to remote hosts and do not follow redirects. |
| A reader modifying skills | Separate read and write tokens. Every non-GET request needs the write token. |
| Lost updates from concurrent edits | Every mutation needs `If-Match` with the expected head revision. Stale writes get `412`. |
| Malicious archives | Archives are validated on publish and again on download. They may contain only regular files and directories. Absolute paths, `..`, symlinks, hard links, devices, duplicate or case-colliding names, Windows reserved names and `.git` are rejected. There are hard caps on compressed size (8 MiB), expanded size (32 MiB), entry count (1,024) and `SKILL.md` size. Set-ID and ownership bits are dropped. |
| Tampered or truncated downloads | The size and SHA-256 must match the manifest before anything is unpacked. Unpacking happens in a fresh directory that is moved into place only when complete. |
| Oversized or abusive uploads | Request bodies and headers have fixed limits. Only two uploads are processed at once. The server has read, write and idle timeouts. |
| Damage to unrelated files | SkillHub only creates, replaces or removes provider entries recorded in its ownership ledger, and only while they still match what it installed. It never replaces a whole provider directory. Provider roots that are, or sit under, a symlink or junction are refused. Replacements use no-clobber renames and are journaled. |
| Accidental script execution | Sync never executes skill content. Git import disables hooks, templates, prompts and system or global configuration, and never checks out a work tree. |
| Credential leakage | Tokens are stored in `tokens.json` with mode 0600 on Linux and refused if group- or world-readable. On Windows they are kept in the user's profile. Tokens are never logged or included in error messages. Systemd units run with `UMask=0077` and `NoNewPrivileges`. |

Onboarding and updates:

- **Invites** (`skh1_…`) contain the registry URL and a long-lived token. They are not one-time codes. Anyone who sees an invite can connect with that role until the token is rotated. The installers accept invites on stdin or through a hidden prompt, so you can keep them out of shell history.
- **`skillhub update` and the installers** trust the GitHub release of this repository. They verify each binary against the `SHA256SUMS` published in the same release, which detects corruption but not a compromised release. Pin a version with `SKILLHUB_VERSION`, or build from source, if that matters to you.

Out of scope:

- **A compromised write token or publishing machine.** Its holder can distribute arbitrary skills. Keep write tokens on machines you trust, give receive-only devices the read token, and review skills, especially their scripts, before publishing.
- **Hostile local users or processes running as the same OS user.** They can already modify the cache, the ledger and the provider directories.
- **What an agent does with a skill.** Agent sandboxing and approval settings remain the provider's responsibility.
- **The transport.** TLS and network access control come from Tailscale or your reverse proxy.
- **Per-device revocation.** Tokens are shared per role. Rotate a role's token to revoke a device. See [deployment](docs/deployment.md#rotating-tokens).
