---
name: skill-creator
description: Create, inspect, revise, and publish shared Agent Skills through SkillHub when the user asks to author or maintain a skill.
---

Use the SkillHub CLI on the machine where you are working. Run `skillhub help` for command syntax. For inspection, `skillhub list`, `skillhub search QUERY`, and `skillhub read NAME` use the local synchronized cache. Read the returned skill directory for supporting files.

For a new skill, run `skillhub create NAME DESCRIPTION`. For an existing skill, run `skillhub edit NAME`. Work in the returned staging directory. If a draft already exists, inspect it and preserve the user's work. Keep the frontmatter name equal to the directory name and the description specific to when the skill applies. Include scripts, references, and assets only when they help deliver the requested capability.

Run `skillhub validate NAME` after editing and inspect the staged contents, including scripts, before distribution. For a request to create or update a shared skill, finish by running `skillhub publish NAME`. For a draft or review request, leave the changes staged. Publishing makes the entire directory available to connected clients. A version conflict means someone published since the draft was based on the registry. Inspect the new version and reconcile the draft before using the explicit rebase command. Report the published revision or the reason the skill remains staged.
