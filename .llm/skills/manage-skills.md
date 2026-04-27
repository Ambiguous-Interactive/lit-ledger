# Skill: Manage Skills

<!-- trigger: skill, create-skill, update-skill, split-skill | Creating, updating, splitting, or removing skills | Core -->

**Trigger**: When creating, modifying, splitting, consolidating, or removing
skill files in `.llm/skills/`.

---

## When to Use

- Creating a new skill file
- Updating an existing skill's content or trigger metadata
- Splitting a skill that exceeds the line limit
- Consolidating related small skills
- Removing an obsolete skill

## When NOT to Use

- General documentation updates (use update-documentation patterns)
- Changes outside `.llm/` directory

---

## Skill File Structure

Every skill MUST have this structure:

```markdown
# Skill: [Title Case Name]

<!-- trigger: keyword1, keyword2 | Short description | Category -->

## **Trigger**: When to invoke this skill (one sentence).

## When to Use

## When NOT to Use (recommended)

## [Main Content Sections]

## Related Skills
```

## Trigger Comment Format

```markdown
<!-- trigger: keywords | description | category -->
```

- **keywords**: Comma-separated terms that help agents find the skill
- **description**: One-line summary shown in the skills index
- **category**: `Core`, `Performance`, or `Feature` (default: `Feature`)

## Size Enforcement

| Lines   | Status   | Action                        |
| ------- | -------- | ----------------------------- |
| <150    | Ideal    | Focused, easy to consume      |
| 150-200 | Good     | Acceptable for complex topics |
| 200-280 | Large    | Consider splitting            |
| 280-300 | Critical | Split soon                    |
| >300    | BLOCKED  | MUST split — hook rejects     |

## Creating a New Skill

1. Create `.llm/skills/<kebab-case-name>.md`
2. Add the standard structure with trigger comment
3. Run `make generate-skills-index`
4. Commit the regenerated `.llm/skills-index.md`
5. Run `make lint-llm-instructions`

## Splitting a Large Skill

1. Identify logical sections that can stand alone
2. Create new skill files for each section
3. Add cross-references in `## Related Skills`
4. Update the original to be a hub (links to sub-skills)
5. Regenerate the index

## After Any Skill Change

Always run:

```bash
make lint-skill-sizes
make lint-llm-instructions
```

`make lint-skill-sizes` is also wired into `npm run preflight:all-early` and the Claude Code `PostToolUse` hook at `.claude/hooks/posttooluse-skill-sizes.sh`, so size overflows surface before staging and immediately after an Edit/Write.

---

## Related Skills

- [formatting](./formatting.md)
- [validate-before-commit](./validate-before-commit.md)
