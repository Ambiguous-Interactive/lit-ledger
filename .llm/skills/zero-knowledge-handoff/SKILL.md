---
name: "zero-knowledge-handoff"
description: "Fresh-agent review with zero prior context to verify correctness and clarity"
metadata:
  trigger: "handoff, fresh-eyes, cold-review, verify, zero-knowledge"
  category: "core"
---

**Trigger**: When work needs independent verification by a reviewer
with no prior context about the implementation.

---

## When to Use

- As the final review pass before merging significant changes
- After completing a complex feature or refactor
- When code has been through multiple revision cycles (reviewer fatigue)
- When verifying that code is self-documenting and maintainable

## When NOT to Use

- Trivial one-line fixes
- Changes that only affect tests or documentation
- When time constraints make a full cold review impractical

---

## Zero-Knowledge Review Protocol

The reviewer starts with ZERO context. They must independently:

### Phase 1: Orientation (Read Only)

1. Read only the diff (no commit messages, no PR description)
2. Answer these questions from the code alone:
   - [ ] What is this change trying to accomplish?
   - [ ] What module/feature does it belong to?
   - [ ] Is this a new feature, bug fix, refactor, or optimization?
3. If you cannot answer these from the code, the change lacks clarity

### Phase 2: Comprehension Check

Without reading any external documentation:

- [ ] Can you understand every function's purpose from its name and
      signature?
- [ ] Are all non-obvious decisions explained in comments (why, not what)?
- [ ] Are error messages specific enough to diagnose the problem?
- [ ] Do variable names convey meaning without abbreviation?
- [ ] Is the control flow straightforward (no surprising jumps)?

### Phase 3: Correctness Verification

Independently verify the implementation:

- [ ] Trace the primary code path end-to-end manually
- [ ] Identify all error paths and verify they are handled
- [ ] Check that tests actually test the claimed behavior (not just
      call the function)
- [ ] Verify that test assertions are meaningful (not `assert != nil`)
- [ ] Look for missing test cases that a fresh perspective reveals

### Phase 4: Assumptions Audit

Find undocumented assumptions:

- [ ] What preconditions does this code assume about its inputs?
- [ ] What state must exist before this code runs (DB tables, config)?
- [ ] What ordering assumptions are made (A must happen before B)?
- [ ] What environment assumptions exist (OS, network, filesystem)?
- [ ] Are all assumptions either validated or documented?

### Phase 5: Adversarial Probing

Try to break the implementation using only the public API/interface:

- [ ] Can you cause a panic by providing unexpected input?
- [ ] Can you cause data corruption by calling functions out of order?
- [ ] Can you cause a resource leak by interrupting mid-operation?
- [ ] Can you cause a deadlock with concurrent access?
- [ ] Does the code handle its own partial failure gracefully?

---

## "New Developer" Test

The ultimate check: could a developer joining the team tomorrow
understand and safely modify this code?

| Question                   | Pass Criteria                             |
| -------------------------- | ----------------------------------------- |
| Where does this code live? | Package structure makes location obvious  |
| What does it do?           | Function names and types tell the story   |
| How do I test it?          | `go test ./...` works, tests are readable |
| What can go wrong?         | Error handling is visible, not hidden     |
| How do I change it?        | Clear boundaries, minimal coupling        |

---

## Output Format

```text
## Zero-Knowledge Handoff Report

### Could understand without context: [YES/NO]
Summary: [1-2 sentences on overall clarity]

### Findings
1. [CLARITY|CORRECTNESS|ASSUMPTION|ADVERSARIAL] Description
   Location: file:line
   Suggestion: Concrete improvement

### Verdict: [PASS / PASS WITH NOTES / NEEDS REVISION]
```

---

## Related Skills

- [review-code-changes](../review-code-changes/SKILL.md)
- [red-team-review](../red-team-review/SKILL.md)
- [investigate-debug](../investigate-debug/SKILL.md)
