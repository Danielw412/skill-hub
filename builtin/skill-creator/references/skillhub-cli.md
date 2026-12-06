# SkillHub CLI for skill authors

## Contents

- Commands
- Output
- Exit codes and recovery
- Resolving a publish conflict
- Machines, drafts and revisions

## Commands

| Command | Use |
| --- | --- |
| `skillhub create NAME "DESCRIPTION"` | Start a new draft. Prints its directory. |
| `skillhub edit NAME` | Open the existing draft, or check out the current published version into a new draft. |
| `skillhub import DIR` | Stage an existing local skill. The directory name must equal its `name`. |
| `skillhub import HTTPS_GIT_URL [SUBDIR]` | Stage a skill from a public Git repository's default branch. |
| `skillhub validate NAME` | Check the draft against the Agent Skills spec and SkillHub's archive rules. |
| `skillhub publish NAME` | Share the draft with every connected machine. Prints the new version. |
| `skillhub list` / `skillhub list --remote` | Installed skills, or the skills published on the registry. |
| `skillhub search QUERY [--remote]` | Search names and descriptions, of installed skills or, with `--remote`, of the whole registry. No output means no matches. |
| `skillhub read NAME` | Print the installed skill's directory on the first line, then its `SKILL.md`. Supporting files are under that directory. |
| `skillhub read NAME REV` | Print only `SKILL.md` from an older revision. The full files of the current revision are in the directory that `skillhub read NAME` prints. |
| `skillhub history NAME` | All revisions, including deletions. |
| `skillhub rebase NAME CURRENT_REV` | Mark a draft as reconciled with the current published revision. |
| `skillhub delete NAME CURRENT_REV` | Remove a skill from every machine. |
| `skillhub rollback NAME REV CURRENT_REV` | Republish an earlier revision. |
| `skillhub sync` | Install the registry's current skills on this machine now. |
| `skillhub status` / `skillhub doctor` | Local state, or a full health check. |

## Output

Every command is non-interactive. `create`, `edit`, `import` and `validate` print the draft directory. With `--json`, `edit` on an existing draft also reports `unpublished`. `validate` signals success only through exit code 0. `list` and `search` print one skill per line. `read` prints the directory, then `SKILL.md`. Other commands print JSON.

Put `--json` before the command to get compact JSON from every command, including errors, which go to stderr as `{"error", "code", "detail"}`. For example, `skillhub --json create NAME "..."` returns `{"path": ..., "base": ...}`.

## Exit codes and recovery

| Exit | Meaning | What to do |
| --- | --- | --- |
| 0 | Success | |
| 1 | Operational failure, usually a network error or an unreachable registry | The draft is safe. Report the error and suggest `skillhub doctor`. Retry later. |
| 2 | Invalid input: bad name, invalid frontmatter or a rejected file | Fix what the message names, then run `validate` again. |
| 3 | Not authorized | This machine probably joined with a read-only invite. Leave the draft staged, and tell the user to publish from a machine with a publisher invite or rejoin with one (`skillhub join`). |
| 4 | From `publish`, `rebase`, `delete` or `rollback`: the skill changed since your base revision. See below. From `sync` or `doctor`: a health problem, such as a provider entry SkillHub does not own, or a cache behind the server (run `skillhub sync`). |
| 5 | Not found | Check the name with `skillhub list --remote`. |

If `skillhub` is not on `PATH`, look for `~/.local/bin/skillhub` on Linux or `%LOCALAPPDATA%\Programs\skillhub\skillhub.exe` on Windows.

## Resolving a publish conflict

Publishing fails with exit 4 and "skill changed since staging" when someone published the skill after the draft was created. A new draft also conflicts when a skill with that name already exists.

1. Run `skillhub history NAME` and note the current revision.
2. Run `skillhub read NAME CURRENT_REV` and compare it with the draft.
3. Merge the other changes into the draft, or confirm with the user that replacing them is intended.
4. Run `skillhub rebase NAME CURRENT_REV`, then `validate`, then `publish`.

Never skip step 3. Rebasing without merging silently discards someone else's work.

## Machines, drafts and revisions

- Drafts live only on the machine where they were created. Publishing is the only way to share them. A draft remains after publishing, with its base advanced to the new revision.
- Revisions come from a single counter for the whole registry. A skill's revisions therefore skip numbers, and a new skill can start at any number. Gaps do not mean anything was lost.
- `publish`, `delete` and `rollback` also update this machine at once. Other machines running SkillHub's background sync update within seconds. Offline machines catch up when they reconnect. `skillhub status` shows whether this machine's background sync (`daemon_running`) is active.
- Installed skills keep working offline. Publishing needs the registry.
- A running agent session may not notice a new skill until the user reloads skills or starts a new session. SkillHub never restarts sessions.
