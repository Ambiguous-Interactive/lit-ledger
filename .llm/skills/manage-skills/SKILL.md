---
name: "manage-skills"
description: "Creating, updating, splitting, or removing skills"
metadata:
  trigger: "skill, create-skill, update-skill, split-skill"
  category: "core"
---

# Skill: Manage Skills

**Trigger**: When creating, modifying, splitting, consolidating, or removing
skills in `.llm/skills/`.

---

## When to Use

- Creating a new skill
- Updating an existing skill's content or frontmatter
- Splitting a skill that exceeds the line limit
- Consolidating related small skills
- Removing an obsolete skill

## When NOT to Use

- General documentation updates (use update-documentation patterns)
- Changes outside `.llm/` directory

---

## Skill Layout

Skills follow the agentskills.io directory layout — one directory per skill
with a required `SKILL.md` entrypoint:

```text
.llm/skills/<skill-name>/
  SKILL.md          # Required entrypoint (frontmatter + body, ≤150 lines)
  scripts/          # Optional executable helpers
  references/       # Optional reference material loaded on demand
  assets/           # Optional static assets
```

## Frontmatter (required)

Every `SKILL.md` MUST start with this frontmatter:

```yaml
---
name: "skill-name"
description: "What it does + when to use it, 1-1024 chars"
metadata:
  trigger: "keyword, keyword"
  category: "core|feature"
---
```

- **name**: lowercase alnum + hyphens; no leading/trailing/double hyphens;
  1-64 chars; MUST equal the directory name.
- **description**: what the skill does and when to use it, 1-1024 chars;
  shown in the skills index.
- **metadata.trigger**: comma-separated keywords agents match on.
- **metadata.category**: `core` or `feature`.

The body keeps the prose sections (`## When to Use`, `## When NOT to Use`,
main content, `## Related Skills`). Legacy `# Skill:` headers and
HTML-comment trigger lines are retired — the frontmatter is the
single source of trigger/category metadata.

## Size Limits

| Lines   | Status      | Action                    |
| ------- | ----------- | ------------------------- |
| ≤120    | Comfortable | Focused, easy to consume  |
| 121-140 | Warning     | Consider splitting        |
| 141-150 | Critical    | Split soon                |
| >150    | BLOCKED     | MUST split — hook rejects |

Run `make lint-skill-sizes` to check.

## Creating a New Skill

1. Create `.llm/skills/<skill-name>/SKILL.md` with the frontmatter above
2. Write the body (When to Use / When NOT to Use / content / Related Skills)
3. Run `make generate-skills-index`
4. Commit the regenerated `.llm/skills-index.md`
5. Run `make lint-llm-instructions`

## Splitting a Large Skill

1. Identify logical sections that can stand alone
2. Create child skills named `<parent>-<topic>`, each in its own directory
3. The parent keeps the overview, when-to-use guidance, and an index of
   children; move content, never delete it (no content loss)
4. Update `## Related Skills` links in BOTH directions (parent ↔ child)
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

- [formatting](../formatting/SKILL.md)
- [validate-before-commit](../validate-before-commit/SKILL.md)
