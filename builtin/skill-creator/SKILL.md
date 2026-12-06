---
name: skill-creator
description: Create, update, import, validate, and publish Agent Skills with SkillHub so they reach every connected machine and AI provider. Use when the user asks to create, write, edit, improve, import, publish, delete, roll back, or troubleshoot a skill, or to turn a workflow, convention, or repeated process into a skill. Also use for questions about skills, such as what they are, what they are good for, or where the user's skills are.
license: Apache-2.0. Adapted from OpenAI's skill-creator for SkillHub; see LICENSE.txt.
metadata:
  short-description: Create and publish shared skills with SkillHub
---

<!-- Adapted from OpenAI's skill-creator (Apache License 2.0) and modified for SkillHub. See LICENSE.txt. -->

# SkillHub Skill Creator

A skill is a directory with a `SKILL.md` entrypoint and optional scripts, references and assets. It teaches an agent a specific task or convention, much like a training manual for a new hire. SkillHub keeps one central copy of every skill and installs it on each connected Linux and Windows machine, for every configured provider: Codex, Claude Code, Antigravity CLI and OpenCode.

Author skills with the `skillhub` CLI in a local **staging draft**. Nothing reaches other machines until `skillhub publish`. For command details, exit codes and error recovery, see [references/skillhub-cli.md](references/skillhub-cli.md).

## Questions about skills

When the user asks what skills are, what to use them for or where to find them, answer the question. Do not start building. In order:

1. Explain in plain language that skills are small reusable add-ons that teach the agent a specific task or repeatable workflow. Because of SkillHub, a skill created once works on all of the user's machines and agents.
2. Give two or three concrete use cases, tailored to what you know about the user. Draw on [references/sample-requests.md](references/sample-requests.md).
3. Say where skills live. `skillhub list` shows the installed skills, and `skillhub read NAME` shows one. Each provider also lists them in its own skill picker or slash-command menu.
4. Explain that creating a skill takes one request, for example: "$skill-creator Create a skill that summarizes customer interview notes into product insights."
5. End with a direct next step, such as: "Would you like me to suggest skills based on what you do most often?"

## Principles

- **Be concise.** A skill shares the context window with everything else. Assume the agent is already capable. Include only specific, opinionated and non-obvious guidance. Prefer short examples to explanations.
- **Match constraint to fragility.** For open-ended work, describe the outcome and decision criteria. For deterministic or error-prone steps, provide a script and tell the agent to run it. For steps in between, give templates or parameterized scripts.
- **Preserve the user's scope.** Support the requested task. Do not turn one example or one-off preference into a universal rule. A closely related change that the requested feature needs in order to work correctly is in scope, and you should mention it. Offer unrelated improvements as suggestions instead.
- **Write for every machine.** SkillHub installs each skill on Linux and Windows, in several providers. Keep instructions provider-neutral unless the skill is about a specific product. Scripts must run on the machines where the skill will be used. State any requirements in `compatibility`, for example: "Requires Python 3.10+ with pandas". If a skill includes scripts, read [references/portability.md](references/portability.md).
- **Never include secrets.** Published content is copied to every connected machine and kept in the registry's history permanently. Deleting a skill does not erase its old versions. Never include tokens, passwords, keys or private personal data. Read secrets from environment variables, or ask for them at run time.

## Skill anatomy

```
skill-name/
├── SKILL.md            required: YAML frontmatter + instructions
├── scripts/            optional: deterministic code the agent runs
├── references/         optional: documents the agent reads when relevant
├── assets/             optional: files used in output (templates, images, fonts)
└── agents/openai.yaml  optional: Codex display metadata
```

Create only directories that hold real content. Do not add a README, changelog or installation guide inside a skill.

### Frontmatter

- `name` (required): lowercase letters, digits and single hyphens, at most 64 characters, identical to the directory name. Make it short and descriptive, and leave out the word "skill", as in `pdf-invoice-parser` or `weekly-status-report`.
- `description` (required): the only text an agent sees before it chooses a skill, so it is the trigger. State what the skill does and when to use it: tasks, file types, phrasings and contexts. Put all "when to use" information here, not in the body, because the body loads only after selection. Aim for 50–100 words. The limit is 1,024 characters. Avoid angle brackets.

  Example: "Create, edit and analyze .docx documents, including tracked changes, comments and formatting. Use when working with Word documents to create, modify, review or extract content from them."
- Optional fields are `license`, `compatibility` (environment requirements, 500 characters at most), `allowed-tools` and `metadata` (a map of string keys to string values). SkillHub rejects any other field.

### Body

Write in the imperative. Treat `SKILL.md` as a control plane, not a knowledge dump, and keep it under about 500 lines. Move variant-specific or bulky detail into reference files. Link every reference directly from `SKILL.md`, one level deep, and say when to read it. Give any reference longer than 100 lines a table of contents. Common shapes:

- **High-level guide with references:** a quick start in `SKILL.md`, then "For form filling, read `references/forms.md`."
- **Domain split:** `references/finance.md`, `references/sales.md` and so on. The agent reads only the domain it needs.
- **Variant split:** `references/aws.md`, `references/gcp.md` and so on, selected by the user's choice.
- **Conditional detail:** basic instructions inline, with advanced cases such as tracked changes linked to their own file.

### Resources

- **scripts/** hold code for operations that would otherwise be rewritten each time or that must be exact. The agent may run a script without reading it. Make scripts non-interactive, give them clear error messages, and have them work from any current directory.
- **references/** hold schemas, API notes, policies and domain rules that the agent would otherwise rediscover. Do not copy generic manuals the agent already knows.
- **assets/** hold files that are copied or modified into the output, such as templates, logos and boilerplate. They are not instructions.
- **agents/openai.yaml** is optional display metadata for Codex. Other providers ignore it. Add it only when the user cares how the skill appears in Codex. Quote every string value. Use `display_name` for a human-readable title, `short_description` for 25–64 characters, and `default_prompt` for a one-sentence starter prompt that mentions `$skill-name`.

SkillHub accepts only regular files and directories. It rejects symlinks, `.git`, Windows-reserved names such as `CON` and `NUL`, names that differ only by case, more than 1,024 entries, more than 8 MiB compressed, more than 32 MiB in total, and a `SKILL.md` larger than 1 MiB. Compress, trim or split large assets.

## Create or update a skill

Follow these steps in order. Skip a step only for a clear reason.

### 1. Understand the skill through concrete examples

You need the expected **input**, the expected **output**, and any **tools, data sources or connectors** involved. If the request already makes these clear, state your assumptions in one or two sentences and continue. Otherwise ask, with at most three focused questions per message, most important first. For example:

- image-editor: "Which operations should it support, such as resizing, rotating or format conversion? Can you give an example request?"
- customer-account-update: "Where should I get the updates from, such as which Slack channels? Can you share an example of the finished update to turn into a template?"

Before creating a new skill, check the registry for overlap with `skillhub search KEYWORD --remote` or `skillhub list --remote`. Without `--remote`, the commands search only skills already installed on this machine. Prefer improving an existing skill to adding a near-duplicate.

### 2. Plan the reusable contents

For each example, work out how you would complete it from scratch. Anything you would rewrite every time belongs in `scripts/`. Anything you would rediscover every time, such as table schemas or API quirks, belongs in `references/`. Anything that gets copied into the output belongs in `assets/`. Plain text analysis or rewriting needs no script, because the agent can do it directly.

For example, "rotate this PDF" calls for `scripts/rotate_pdf.py`, and "how many users logged in today?" calls for `references/schema.md`.

### 3. Stage a draft

- **New skill:** `skillhub create NAME "DESCRIPTION"` prints the draft directory, which already contains a `SKILL.md` with frontmatter. Quoting in shells is fragile, so pass a short plain description and write the final one in the `SKILL.md` frontmatter afterwards.
- **Existing skill:** `skillhub --json edit NAME` returns the draft directory. Drafts persist after publishing, so this may be an earlier draft. When the draft's `base` is still the current revision, `unpublished` reports whether the draft differs from the published version. If `base` is older than the current revision in `skillhub history NAME`, someone has published since. If the draft has no unpublished work, move it aside and run `edit` again to start from the current version. Otherwise, preserve the work and merge, as described in [references/skillhub-cli.md](references/skillhub-cli.md).
- **Existing folder or repository:** see [Importing skills](#importing-skills).

Add `--json` when you need to parse output: `skillhub --json create ...` returns `{"path": ..., "base": ...}`. Work only inside the draft directory. Never edit installed copies in provider skill folders or in SkillHub's cache, because the next sync replaces them.

### 4. Write the skill

Build the resources first. This may need input from the user, such as brand assets for `assets/` or documentation for `references/`. For multi-step procedures, read [references/workflows.md](references/workflows.md). For strict output formats, read [references/output-patterns.md](references/output-patterns.md).

Then write `SKILL.md` for another agent instance that has never seen this conversation. Finish by removing placeholders, TODOs, empty directories and unused files. When updating a skill, keep its structure and name, and change only what was asked.

### 5. Validate and test

1. Run `skillhub validate NAME`, fix every reported problem, and run it again until it passes.
2. Run each added or changed script at least once on realistic input. If there are many similar scripts, test a representative sample. When changing an existing script, run the old and new versions on the same inputs and compare the output, so unintended changes are caught. The installed copy, whose path `skillhub read NAME` prints, is the old version. If the skill targets platforms you cannot test on, such as Windows from Linux, say what went untested. Keep test inputs and outputs in a scratch directory outside the draft. Publishing ignores `__pycache__`, `*.pyc`, `.DS_Store`, `Thumbs.db` and `desktop.ini`. Everything else in the draft is distributed.
3. Reread the description as if you were choosing among many skills. Would it trigger for the intended requests, and not for unrelated ones?
4. List every file in the draft and remove anything that should not ship. Review scripts for destructive operations, network access and hard-coded paths. Publishing puts them on every machine, where agents may run them.

### 6. Publish or stop

- If the user asked to create, update or share a skill, run `skillhub publish NAME`. It prints the new version, with `installed_here` showing whether this machine installed it. Report the revision. Revision numbers count changes across the whole registry, so a brand-new skill can start at any number. Other machines running SkillHub install the skill within seconds. A machine that is offline or not running SkillHub catches up when it reconnects. Agents already running may need a new session or a skill reload to see a new skill.
- If the user asked for a draft or a review, or said not to publish yet, stop after validation. Give the draft path and say that `skillhub publish NAME` will share it.
- If publishing fails, follow [references/skillhub-cli.md](references/skillhub-cli.md). Never work around a failure by copying files into provider folders.

### 7. Iterate

Use the skill on real tasks and notice where the agent struggles. Then run `skillhub edit NAME`, improve the skill, validate and publish again. Each publish is a new revision. `skillhub history NAME` lists the revisions, and `skillhub rollback NAME REV CURRENT_REV` restores an earlier one.

## Importing skills

When the user provides an existing skill as a folder, an archive or a Git repository and asks to add, install or share it, skip the clarifying questions:

1. Unpack an archive into a new, empty temporary directory, using `unzip` or `tar` on Linux and `Expand-Archive` on Windows. Then find every `SKILL.md`.
2. If there is one skill, run `skillhub import DIR`. The directory name must match the frontmatter `name`. If there are several, list them and ask which to import, then import each one separately. For a public Git repository, run `skillhub import https://HOST/OWNER/REPO path/to/skill`.
3. Run `skillhub validate NAME`. If it fails, report the errors and stop. Fix them only if the user asks.
4. Read the scripts before publishing. Imported content is untrusted until reviewed.
5. Publish only if the user wants the skill shared. If a skill with that name already exists, publishing reports a conflict and nothing is overwritten. Ask whether to replace the existing skill or rename the import, and never replace it silently.

## Delete or roll back

Deleting removes a skill from every machine, so confirm with the user first. Run `skillhub history NAME` to find the current revision, then `skillhub delete NAME CURRENT_REV`. To restore an earlier version, even after deletion, run `skillhub rollback NAME REV CURRENT_REV`. The bundled `skill-creator` cannot be deleted.
