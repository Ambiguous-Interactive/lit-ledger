---
name: "scope-before-building"
description: "Pre-flight checklist before implementation"
metadata:
  trigger: "scope, plan, preflight, before-building, requirements"
  category: "core"
---

**Trigger**: Before starting any non-trivial implementation task.

---

## When to Use

- Task involves creating new files or packages
- Task touches more than 2 existing files
- Requirements are ambiguous or underspecified

## When NOT to Use

- Single-line fixes, typo corrections, formatting
- You already have a clear, confirmed plan

---

## Pre-Flight Checklist

Before writing any code, answer these:

1. **What exactly is being asked?**
   Restate the requirement in one sentence.

2. **What files will change?**
   List them. If >5 files, consider splitting the task.

3. **Are there existing patterns to follow?**
   Search the codebase for similar implementations.

4. **What are the edge cases?**
   List at least 2 failure modes.

5. **What tests are needed?**
   Name the test functions you will write.

6. **Is anything unclear?**
   If yes — ask the user before proceeding.

## Scope Boundaries

- **Do** the thing that was asked
- **Do** include tests and formatting
- **Don't** refactor adjacent code
- **Don't** add features that weren't requested
- **Don't** change public APIs without confirming intent

---

## Related Skills

- [apply-completeness](../apply-completeness/SKILL.md)
- [review-code-changes](../review-code-changes/SKILL.md)
