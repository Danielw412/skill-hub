# CLI reference

```
skillhub [--home DIR] [--json] COMMAND [ARGS]
```

| Global option | Effect |
| --- | --- |
| `--home DIR` | Use another SkillHub home. You can also set `SKILLHUB_HOME`. This lets you run several isolated instances on one machine. |
| `--json` | Compact machine-readable output on stdout. Errors go to stderr as `{"error","code","detail"}`. |

No command prompts for input, so every command is safe to run from scripts and agents.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Operational failure (I/O, network, server error) |
| 2 | Usage error or invalid request (bad arguments, invalid skill) |
| 3 | Authentication or permission failure |
| 4 | Conflict: stale revision, provider conflict or failed health check |
| 5 | Not found (skill, revision or cached copy) |

## Quick setup

| Command | Description |
| --- | --- |
| `setup [--port N] [--url URL] [--no-tailscale] [--no-service]` | Make this machine the registry host. Creates tokens, installs and starts the `serve` and `daemon` services, publishes the port with `tailscale serve` (unless `--no-tailscale`), records the public URL and prints invites. Safe to rerun. |
| `invite [--read\|--write] [--url URL]` | Print invites and one-line install commands for new machines. `--url` sets and saves the public URL. |
| `join [INVITE] [--no-service]` | Connect this machine with an invite. If `INVITE` is omitted, reads it from stdin. Tests the invite first, then configures, syncs and installs the daemon service. Rerunning with a new invite for the same registry replaces the token. |
| `update [--check]` | Install the latest GitHub release after verifying its SHA-256 and running it once, then restart services. `--check` only reports. |

## Setup and services

| Command | Description |
| --- | --- |
| `init [URL]` | Create a client configuration for registry `URL`. The default URL is `http://127.0.0.1:8731`. Tokens are read from `SKILLHUB_READ_TOKEN` and `SKILLHUB_WRITE_TOKEN` and saved privately. Fails if a configuration already exists. |
| `init --server [URL]` | Same, but also generates fresh read and write tokens for a registry. |
| `serve` | Run the registry in the foreground. |
| `daemon` | Run the sync daemon in the foreground. Only one daemon runs per home. |
| `install-service serve\|daemon` | Linux: create, enable and start a systemd user unit. Windows: add a per-user startup entry and start the daemon now. Refuses to overwrite a different existing entry. |
| `add KIND PATH [--copy]` | Add a provider skills directory to `config.json`. `KIND` is a label such as `claude` or `container`. Run `sync` afterwards to apply. |
| `version` | Print the build version. |
| `help` | Print the command summary. |

## Sync and diagnostics

| Command | Description |
| --- | --- |
| `sync` | Reconcile once with the registry and update every provider entry. Returns the revision, the number of archives downloaded and any conflicts (exit 4 if there are conflicts). |
| `status` | Local state: home, server URL, cached revision, last sync, whether the daemon is running, and `providers`, which maps each provider root to whether it uses copy mode. Works offline. |
| `doctor` | `status` plus checks: server reachable, cache up to date, provider roots safe, every managed entry present and unaltered. Exit 4 if anything is wrong. |

## Reading skills

These commands read the local cache, so they work offline and in any agent with shell access. They are the fallback when a provider cannot discover skills natively.

| Command | Description |
| --- | --- |
| `list` | Installed skills: name, revision and description. |
| `list --remote` | Skills currently published on the registry. |
| `search QUERY [--remote]` | Case-insensitive substring search over names and descriptions of installed skills, or with `--remote` of everything published. |
| `read NAME` | Print the installed skill's directory path, then its `SKILL.md`. Read files under that path for scripts, references and assets. |
| `read NAME REV` | Fetch and print `SKILL.md` from a historical revision (online). |
| `history NAME` | Every version of a skill, including deletions (online). |

## Authoring

| Command | Description |
| --- | --- |
| `create NAME DESCRIPTION` | Create a new draft containing a starter `SKILL.md` and print its directory. |
| `edit NAME` | Print the existing draft's directory, or check out the current published version into a new draft. With `--json`, an existing draft also reports `unpublished`: whether it differs from the installed copy of its base revision. This is omitted when that copy cannot be compared. |
| `import DIRECTORY` | Stage an existing local skill. The directory name must equal its frontmatter `name`. |
| `import HTTPS_GIT_URL [SUBDIR]` | Stage a skill from the default branch of a public HTTPS Git repository (requires `git`). |
| `validate NAME` | Check the draft against the Agent Skills specification and SkillHub's archive rules. |
| `publish NAME` | Upload the draft. It becomes the new head, this machine installs it immediately (`installed_here` in the output), and every connected client follows within seconds. Interpreter caches and OS clutter (`__pycache__`, `*.pyc`, `.DS_Store`, `Thumbs.db`, `desktop.ini`) are never packed. |
| `rebase NAME CURRENT_REV` | After resolving a conflict, mark the draft as based on `CURRENT_REV`. |
| `delete NAME CURRENT_REV` | Publish a deletion. This machine and every client remove their managed entries. |
| `rollback NAME REV CURRENT_REV` | Republish revision `REV` as a new head. This also works after a deletion. |

`NAME` must be a valid Agent Skills name: lowercase letters, digits and single hyphens, up to 64 characters.

`import` never overwrites an existing draft, and neither does `create`. To discard a draft, move `<home>/staging/NAME` somewhere else.

Git import runs a shallow clone of one branch with hooks, templates, credential prompts and system or global Git configuration disabled. It then uses `git archive` to extract the tree without a checkout. Review imported content, especially scripts, before you publish it.

## Workflow: create and publish

```sh
dir=$(skillhub create pdf-tools "Extract text and tables from PDF files.")
$EDITOR "$dir/SKILL.md"
mkdir "$dir/scripts" && cp extract.py "$dir/scripts/"
skillhub validate pdf-tools
skillhub publish pdf-tools          # prints the new Version, e.g. revision 7
```

## Workflow: resolve a conflict

`publish` sends the draft's base revision. If someone else has published since you started, the command exits with code 4 and the message `skill changed since staging`.

```sh
skillhub history pdf-tools          # find the new head, e.g. revision 9
skillhub read pdf-tools 9           # inspect what changed
# merge those changes into your draft in $(skillhub edit pdf-tools)
skillhub rebase pdf-tools 9
skillhub validate pdf-tools
skillhub publish pdf-tools
```

`rebase` succeeds only if the given revision is still the head, so you cannot accidentally acknowledge a revision you have not seen.

## Workflow: undo

```sh
skillhub history pdf-tools                 # pick a good revision, e.g. 7, and the head, e.g. 11
skillhub rollback pdf-tools 7 11
```

## JSON examples

```sh
$ skillhub --json list
[{"name":"skill-creator","revision":1,"description":"Create, inspect, …","sha256":"…","size":812,"time":"…"}]

$ skillhub --json publish pdf-tools; echo "exit $?"
{"error":"skill changed since staging; inspect latest version","code":4,"detail":null}
exit 4
```
