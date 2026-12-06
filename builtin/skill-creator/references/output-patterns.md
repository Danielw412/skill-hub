<!-- Adapted from OpenAI's skill-creator (Apache License 2.0) and modified for SkillHub. See ../LICENSE.txt. -->

# Output patterns

Use these patterns when a skill must produce consistent, high-quality output.

## Template pattern

Provide a template for the output format. Match its strictness to the need.

**Strict requirements**, such as API responses, data formats or regulated documents:

```markdown
## Report structure

ALWAYS use this exact structure:

# [Analysis title]

## Executive summary
[One-paragraph overview of key findings]

## Key findings
- Finding 1 with supporting data
- Finding 2 with supporting data

## Recommendations
1. Specific, actionable recommendation
2. Specific, actionable recommendation
```

**Flexible guidance**, when adapting to the situation helps:

```markdown
## Report structure

Use this as a sensible default, and adjust sections to fit the analysis:

# [Analysis title]
## Executive summary
## Key findings
## Recommendations
```

Long templates and document files belong in `assets/`. Reference them from `SKILL.md` rather than pasting them inline.

## Examples pattern

When output quality depends on style, input and output pairs teach better than descriptions:

```markdown
## Commit message format

**Example 1**
Input: Added user authentication with JWT tokens
Output:
feat(auth): implement JWT-based authentication

Add login endpoint and token validation middleware

**Example 2**
Input: Fixed bug where dates displayed incorrectly in reports
Output:
fix(reports): correct date formatting in timezone conversion

Use UTC timestamps consistently across report generation

Follow this style: type(scope): brief description, then a detailed explanation.
```

Two or three varied examples usually suffice. Make them differ in the ways real inputs differ.
