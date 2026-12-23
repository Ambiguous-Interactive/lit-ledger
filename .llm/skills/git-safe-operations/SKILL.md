---
name: "git-safe-operations"
description: "Scripts or hooks that interact with git index"
metadata:
  trigger: "git, staging, index, hooks"
  category: "core"
---

# Skill: Git Safe Operations

**Trigger**: When writing scripts or hooks that interact with the git index.

---

## When to Use

- Writing or modifying git hooks
- Scripts that read or modify the git index
- Any automation that calls `git add` or `git diff`

## When NOT to Use

- Normal git operations by the user

---

## Rules

1. **Use null-delimited output** for file lists:
   ```bash
   git diff --cached --name-only -z
   ```
2. **Handle index.lock contention** — retry on failure:
   ```bash
   git_add_with_retry() {
       local file="$1" retries=3 delay=1
       for i in $(seq 1 "$retries"); do
           git add -- "$file" && return 0
           sleep "$delay"
       done
       return 1
   }
   ```
3. **Never use `git add .`** in hooks — only stage specific files
4. **Use `--` separator** before file arguments:
   ```bash
   git add -- "$file"
   git diff -- "$file"
   ```
5. **Quote all variables** to handle spaces in paths:
   ```bash
   git diff --cached -- "$file"  # RIGHT
   git diff --cached -- $file    # WRONG
   ```
6. **Check for index.lock** before operations:
   ```bash
   ensure_no_index_lock() {
       local lock=".git/index.lock"
       local max_wait=5
       local waited=0
       while [[ -f "$lock" ]] && (( waited < max_wait )); do
           sleep 1
           waited=$((waited + 1))
       done
       [[ -f "$lock" ]] && return 1
   }
   ```

---

## Related Skills

- [shell-scripting](../shell-scripting/SKILL.md)
- [validate-before-commit](../validate-before-commit/SKILL.md)
