# Architecture

SkillHub is one Go program with three roles. The subcommand chooses the role.

| Role | Command | Runs on | Responsibility |
| --- | --- | --- | --- |
| Registry | `skillhub serve` | One always-on host | Authoritative store of skill versions. Serves the HTTP API and the event stream. |
| Daemon | `skillhub daemon` | Every client machine | Keeps a local cache in step with the registry and maintains provider links. |
| CLI | All other commands | Anywhere | Authoring, publishing, inspection and diagnostics for people and agents. |

```
┌──────────────────────────── registry host ────────────────────────────┐
│  skillhub serve  (127.0.0.1:8731)                                      │
│    registry/registry.json         catalog: every version of every skill│
│    registry/archives/<sha>.tar.gz immutable content-addressed blobs    │
└──────────────▲─────────────────────────────────────────────────────────┘
               │ HTTPS (Tailscale Serve or another private reverse proxy)
     ┌─────────┴──────────┬───────────────────────────┐
     │                    │                           │
 Linux client        Windows client              more clients…
 skillhub daemon     skillhub daemon
   cache/objects/<sha>/<name>   ← one canonical copy per skill version
   ├─ symlink  ~/.agents/skills/<name>
   ├─ symlink  ~/.claude/skills/<name>
   └─ …        (junctions on Windows, copies when configured)
```

## Registry

The registry is a plain `net/http` server. It holds its state in memory and persists it to files under `<home>/registry/`:

- **`registry.json`** is the catalog. It holds a global revision counter and, for each skill name, the ordered list of every `Version` record. A record contains the name, revision, description, SHA-256, size, time and deletion flag. The last record for each name is the *head*. The heads together form the *manifest*.
- **`archives/<sha256>.tar.gz`** stores each published skill directory as a gzip tarball named by its hash. Blobs are never modified or removed, so history and rollback need only a pointer to an existing blob.

A commit holds a single mutex and runs in this order:

1. Validate the archive before taking the lock. See [archive rules](#archive-rules).
2. Check the request's `If-Match` revision against the current head. A mismatch returns `412 Precondition Failed`.
3. Write the blob if it is not already present.
4. Increment the global revision, append the version and atomically replace `registry.json` with a temporary file, fsync and rename.
5. Wake every SSE subscriber.

If the catalog write fails, the in-memory change is rolled back. A process lock prevents two servers from using the same directory. A new registry seeds itself with the bundled `skill-creator`, the whole `builtin/skill-creator/` directory embedded in the binary, and records the archive hash in the catalog. Packing is deterministic, so the same bundled content always has the same hash. At startup, if the registry's current `skill-creator` is still the version SkillHub last installed, and this binary bundles different content, the registry publishes the new version as an ordinary revision. If anyone has published or rolled back `skill-creator` themselves, it is left alone. The skill can be revised and rolled back but not deleted.

Deletion appends a *tombstone*, which is a version with `deleted: true` and no hash. Rollback appends a new version that points at an older blob. Both advance the global revision like any publish.

## Sync protocol

The daemon's main loop looks like this:

```
loop:
  open GET /v1/events                         (1) subscribe first
  receive "revision: R0"                      (2) server's revision at subscribe time
  GET /v1/manifest → reconcile everything     (3) catches anything missed while offline
  for each "revision: R" event:
      if R > installed revision → reconcile   (4) live updates
  on disconnect → jittered exponential backoff (≈0.5 s … 60 s) → loop
```

The subscription opens **before** the manifest is fetched. A change committed between the two steps therefore either appears in the manifest or arrives as an event. The server captures the revision and the change channel under the same lock, so it cannot miss a notification. Every reconnect performs a full reconciliation, so a dropped event causes at most a delay. The server sends an SSE comment every 30 seconds to keep proxies and NAT entries alive. A watchdog closes a stream that stays silent for 100 seconds.

A *reconcile* runs as follows:

1. Fetch the manifest.
2. For every live head whose hash is missing from `cache/objects/`, download the archive. Reject the download if its size or SHA-256 does not match the manifest. Unpack it into a fresh temporary directory and move it into place.
3. Only after all objects are present, atomically write `cache/manifest.json`.
4. Update provider entries. See [provider linking](#provider-linking).
5. Record the result in `last-sync.json`.

A failure at any step leaves the previous cache and provider entries untouched. A download whose hash is already cached costs nothing, so unchanged skills are never transferred again.

## Provider linking

Every configured provider has a *root*, which is the directory the provider scans for skills. For each live skill, SkillHub maintains `<root>/<name>`:

- **Linux** uses a symlink to `cache/objects/<sha>/<name>`.
- **Windows** uses an NTFS directory junction, which needs no administrator rights or Developer Mode. If junction creation fails, it falls back to a copy.
- **Copy mode** (`"copy": true`) places a full copy of the files in the root. Use it for containers, network filesystems or providers that do not follow links.

`managed.json`, the ownership ledger, records each entry SkillHub created and what it should currently contain. SkillHub only replaces or deletes an entry that the ledger says it owns **and** that still matches what it installed. A link must still point at the expected target. A copy must keep its ownership marker and content fingerprint. Any other situation is reported as a *conflict* and left alone. Examples are an unmanaged skill with the same name, a copy you edited locally or a link you repointed. SkillHub never replaces a whole provider directory.

A replacement swaps two directory renames. Each rename refuses to overwrite an existing destination. The swap is journaled in the ledger first, so an interrupted swap is finished or undone on the next sync.

## Staging

Authoring happens in `<home>/staging/<name>/`:

```
staging/<name>/
  <name>/            the editable skill directory (SKILL.md, scripts/, references/, assets/)
  base.json          the registry revision this draft is based on (0 for a new skill)
  executable.json    Windows only: preserved executable bits
```

`publish` packs the draft and sends it with `If-Match: "<base>"`. If someone else published in the meantime, the registry returns 412. Merge the changes, then run `rebase NAME CURRENT_REV` and publish again. Drafts are never synced, so unfinished work is never distributed.

## Archive rules

Archives are validated identically when packed on the client and when received by the server. They may contain only regular files and directories, with this layout and these limits:

- `SKILL.md` must be at the root. Its YAML frontmatter must have a `name` equal to the skill name and a `description` of 1 to 1,024 characters. It may also have the specification's optional `license`, `compatibility`, `allowed-tools` and `metadata` fields. Unknown fields are rejected.
- An archive may hold at most 1,024 entries, 8 MiB compressed, 32 MiB uncompressed, 1 MiB for `SKILL.md` and 64 KiB of frontmatter.
- Archives must not contain absolute paths, `..`, symlinks, hard links, devices, FIFOs, duplicate or case-colliding names, Windows-reserved names such as `CON` or `NUL`, trailing dots or spaces, or `.git`.
- Ownership and set-ID bits are discarded. Only the executable bit is kept.

Skill names follow the Agent Skills specification: lowercase letters, digits and hyphens, up to 64 characters.

## Local file layout

The default home is `~/.config/skillhub` on Linux and `%AppData%\skillhub` on Windows. Override it with `--home DIR` or `SKILLHUB_HOME`.

```
config.json        server URL, listen address and provider list
tokens.json        read and/or write tokens (mode 0600 on Linux)
registry/          registry hosts only; see above
cache/
  manifest.json    the manifest the cache currently reflects
  objects/<sha>/<name>/   installed canonical skill trees (do not edit; use staging)
managed.json       provider ownership ledger and replacement journal
last-sync.json     result of the most recent reconcile
staging/           local drafts
*.lock             process locks (daemon, sync, CLI, registry)
```

## Design choices

| Choice | Reason | Cost |
| --- | --- | --- |
| SSE instead of polling or WebSockets | One long-lived HTTP response, works through ordinary reverse proxies and has a tiny client in the standard library | One idle TCP connection per client |
| JSON catalog rewritten on each commit | Trivial to back up, inspect and recover. No database. | Writes are O(history), which is fine for thousands of versions, not millions |
| Content-addressed blobs | Deduplication, cheap rollback and download verification come free | Old blobs are never garbage-collected |
| Shared read and write tokens | Simple to provision and understand | Revoking one device means rotating that role's token |
| Links instead of copies | One canonical copy, instant switch between versions | Some containers and tools need copy mode |
| One binary for all roles | One artifact to install and upgrade | The server code ships to clients, which adds a few MB |
