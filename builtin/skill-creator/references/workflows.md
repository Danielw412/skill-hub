<!-- Adapted from OpenAI's skill-creator (Apache License 2.0) and modified for SkillHub. See ../LICENSE.txt. -->

# Workflow patterns

Use these patterns when a skill guides the agent through a multi-step process.

## Sequential workflows

For complex tasks, give an overview of the steps near the top of `SKILL.md`, naming the script or file each step uses:

```markdown
Filling a PDF form involves these steps:

1. Analyze the form (run scripts/analyze_form.py)
2. Create the field mapping (edit fields.json)
3. Validate the mapping (run scripts/validate_fields.py)
4. Fill the form (run scripts/fill_form.py)
5. Verify the output (run scripts/verify_output.py)
```

## Conditional workflows

For tasks with branches, guide the agent through each decision point:

```markdown
1. Determine the modification type:
   **Creating new content?** Follow "Creation workflow" below.
   **Editing existing content?** Follow "Editing workflow" below.

2. Creation workflow: [steps]
3. Editing workflow: [steps]
```

## Feedback loops

When the output can be checked mechanically, make the check an explicit loop rather than a final step:

```markdown
1. Generate the report.
2. Run scripts/check_report.py report.md.
3. If it reports problems, fix them and repeat step 2. Continue only when it passes.
```

Make check scripts print specific, actionable errors, such as "row 14: missing invoice date", rather than a bare pass or fail.
