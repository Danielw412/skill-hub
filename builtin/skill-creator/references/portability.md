# Portable skill scripts

SkillHub installs the same files on Linux and Windows. Follow these rules unless `compatibility` restricts the skill to one platform.

## Running bundled scripts

- Tell the agent to run scripts by path from the skill's own directory, for example: "Run `scripts/convert.py` from this skill's directory." Each provider installs skills in a different place. The agent knows where it loaded `SKILL.md` from, and `skillhub read NAME` prints that directory on its first line.
- Invoke the interpreter explicitly rather than relying on an executable bit or a shebang: `python3 scripts/convert.py` on Linux, and `py -3 scripts\convert.py` or `python scripts\convert.py` on Windows. Say so in `SKILL.md` if the difference matters.
- Prefer a runtime that the target machines already have. Use only the language's standard library when you can. When third-party packages are required, name them in `compatibility`.
- Avoid shell-specific scripts such as Bash or PowerShell for logic that must run everywhere. If a skill is Linux-only or Windows-only, say so in `compatibility`.

## Input, output and encoding

- Choose option values that need no quoting. Characters such as `;`, `&`, `|` and `<` have special meaning in Bash or PowerShell. Accept a word instead, for example `--delimiter semicolon`.
- Take file paths as arguments, with an option such as `-o FILE` for output. Do not depend on `<`, `>` or pipes. PowerShell has no `<` redirection, and Windows PowerShell 5.1 re-encodes piped text, which can garble non-ASCII characters.
- Open files with an explicit encoding, normally UTF-8, and accept a leading byte-order mark. Windows consoles and older spreadsheet exports often use a legacy code page, so offer an `--encoding` option when input may come from them.
- Build paths with the language's path functions, such as `pathlib` or `path.join`, never by concatenating strings with `/`.
- Write temporary files to the system temp directory, never inside the skill directory.

## Behavior

- Make scripts non-interactive, and give them meaningful exit codes and specific error messages.
- Do not assume a current working directory. Resolve bundled files relative to the script itself, as in `Path(__file__).parent`.
- Keep line endings LF for scripts. SkillHub preserves bytes exactly.
