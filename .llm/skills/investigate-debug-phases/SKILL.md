---
name: "investigate-debug-phases"
description: "The six structured investigation phases for debugging — symptoms, hypotheses, evidence, root cause, fix, verify — with per-phase checklists for Go/CI bug diagnosis"
metadata:
  trigger: "investigation phases, root cause analysis, reproduce bug, hypothesis, evidence, fix verify, debugging checklist"
  category: "core"
---

# Skill: Investigate & Debug — Phases

Parent skill: [investigate-debug](../investigate-debug/SKILL.md)

**Trigger**: When running the structured investigation for a bug, test
failure, or unexpected behavior.

---

## Structured Investigation Phases

### Phase 1: Symptoms

Gather all observable evidence before forming any hypothesis:

- [ ] Exact error message and stack trace
- [ ] Steps to reproduce (or evidence that it is intermittent)
- [ ] When it started (check `git log` for recent changes)
- [ ] What environment it occurs in (OS, Go version, SQLite version)
- [ ] What data triggers the failure

```bash
# Write a failing test FIRST -- this is your anchor
go test -v -run TestReproduceBug ./package/...
```

### Phase 2: Hypotheses

Form up to 3 specific, testable hypotheses:

1. Hypothesis A: [specific claim about what is wrong]
2. Hypothesis B: [alternative explanation]
3. Hypothesis C: [least likely but possible]

Each hypothesis must predict an observable outcome that
distinguishes it from the others.

### Phase 3: Evidence

Test each hypothesis with targeted investigation:

- [ ] Read the code path that the error traverses
- [ ] Check recent changes: `git log -10 --oneline -- <file>`
- [ ] Check inputs: what data triggers the failing path?
- [ ] Add targeted logging or use `dlv` to inspect state
- [ ] Eliminate hypotheses one at a time with evidence

### Phase 4: Root Cause

State the root cause clearly:

```text
Root cause: [specific mechanism that causes the failure]
Evidence: [what confirmed this and eliminated alternatives]
Scope: [what other code paths are affected by the same issue]
```

If you cannot state the root cause, return to Phase 2 with new
hypotheses. Do NOT proceed to fixing.

### Phase 5: Fix

Apply the minimal correct fix:

- [ ] Fix targets the root cause, not the symptom
- [ ] Write a test that fails before the fix, passes after
- [ ] Check for the same bug elsewhere:
      [apply-completeness](../apply-completeness/SKILL.md)
- [ ] Module scope freeze: only touch modules affected by the bug

### Phase 6: Verify

Confirm the fix is correct and complete:

- [ ] The reproducer test passes
- [ ] `go test -race ./...` passes (full suite, race detector)
- [ ] No new test failures introduced
- [ ] The fix does not change unrelated behavior
