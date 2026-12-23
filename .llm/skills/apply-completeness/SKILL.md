---
name: "apply-completeness"
description: "Always do the complete thing when cost is near-zero"
metadata:
  trigger: "completeness, thorough, finish"
  category: "core"
---

# Skill: Apply Completeness

**Trigger**: When the cost of doing the complete, correct thing is near-zero,
do it rather than leaving partial work.

---

## When to Use

- Adding a function? Add its test too
- Fixing a bug? Fix all similar occurrences
- Updating a pattern? Update all instances
- Adding a field? Update serialization, tests, and docs

## When NOT to Use

- When full completion would cause a large, unreviewed diff
- When you're unsure about the correct complete behavior — ask first

---

## Principles

1. **If you touch it, finish it.** Don't leave TODO comments for
   trivial remaining work
2. **Apply patterns consistently.** If you fix a pattern in one file,
   fix it everywhere the same pattern appears
3. **Include adjacent changes.** If changing a function signature,
   update all callers
4. **Tests are not optional.** Every behavior change needs a
   corresponding test change

---

## Related Skills

- [create-test](../create-test/SKILL.md)
- [validate-before-commit](../validate-before-commit/SKILL.md)
