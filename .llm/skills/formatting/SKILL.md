---
name: "formatting"
description: "After ANY file change (gofmt/prettier/etc.)"
metadata:
  trigger: "format, lint, gofmt, prettier, ruff"
  category: "core"
---

# Skill: Formatting

**Trigger**: After ANY file change, run the appropriate formatter.

---

## When to Use

- After creating or modifying ANY file
- Before committing

## When NOT to Use

- Never skip formatting

---

## Quick Reference

| File Type      | Formatter  | Command                                                                                                    |
| -------------- | ---------- | ---------------------------------------------------------------------------------------------------------- |
| `.go`          | gofmt      | `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' \| xargs -0 gofmt -w`     |
| `.go`          | goimports  | `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' \| xargs -0 goimports -w` |
| `.py`          | ruff       | `ruff format <file>`                                                                                       |
| `.py`          | ruff       | `ruff check --fix <file>`                                                                                  |
| `.md`          | prettier   | `npx prettier --write -- <file>`                                                                           |
| `.json`        | prettier   | `npx prettier --write -- <file>`                                                                           |
| `.yaml`/`.yml` | prettier   | `npx prettier --write -- <file>`                                                                           |
| `.sh`          | shellcheck | `shellcheck -x <file>` (lint only, source-aware)                                                           |

## Order of Operations

1. Save the file
2. Run the language-specific formatter
3. Run the linter
4. The user handles staging formatted files

## Go Formatting

```bash
# Format tracked Go files
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w

# Organize imports (also formats)
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w

# Lint
go vet ./...
```

## Non-Go Formatting

```bash
# Markdown, JSON, YAML
npx prettier --write -- <file>

# Python
ruff format <file>
ruff check --fix <file>
```

---

## Related Skills

- [validate-before-commit](../validate-before-commit/SKILL.md)
