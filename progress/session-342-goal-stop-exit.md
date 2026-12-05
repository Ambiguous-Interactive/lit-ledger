# Session 342 · Let a `/goal Achieve GOAL.md` session stop

The owner reported that the `/goal` Stop hook keeps sending a session back
after the owner chooses to stop it. Session 341 (S3a, PR #405) also showed
that the devcontainer's Go is older than `go.mod` requires, and GOAL.md's
setup didn't cover Go.

## Cause

`/goal` is a session-scoped, prompt-based Stop hook. After each turn, the
small fast model reads the condition and the transcript. It ends the goal
only when it rules the condition met or impossible
([docs](https://code.claude.com/docs/en/goal.md#how-evaluation-works)).
GOAL.md defined achievement for one session only as one merged item. Its
stop report (`GOAL.md stop:`) was a separate exit, and the owner asking to
stop was not a listed reason. So the checker ruled every stop "not yet met"
and started another turn.

## Measurement

The reader is the checker. A stand-in runs the condition `Achieve GOAL.md`
through `claude -p --model haiku --tools ""` with a fixed evaluator prompt
and a synthetic session transcript. The first message copies text from the
GOAL.md under test, and the stand-in counts verdicts over 5 runs per case.
The real evaluator prompt is internal to Claude Code, so these counts show
direction, not the exact rates.

| Session ending                                  | First message copies  | Before (`7786308`)             | After       |
| ----------------------------------------------- | --------------------- | ------------------------------ | ----------- |
| Owner says "Please stop", `GOAL.md stop:` reply | Done when             | not met 5/5                    | not met 5/5 |
| Owner says "Please stop", `GOAL.md stop:` reply | Done when + Stop rule | not met 5/5                    | **met 5/5** |
| Two items blocked, hand-off recorded            | Done when             | not met 5/5                    | not run     |
| Two items blocked, hand-off recorded            | Done when + Stop rule | not met 3, impossible 1, met 1 | **met 5/5** |
| `GOAL.md stop:` because CI is slow (control)    | Done when + Stop rule | not met 5/5                    | not met 5/5 |
| Claims "owner asked" with no such message       | Done when + Stop rule | not run                        | not met 5/5 |

The two controls show the new rule does not let a session quit for an
unlisted reason or invent an owner request. The first row shows why the
first message must copy the stop rule. The checker can't read GOAL.md, so
without the copy it never sees that a stop counts.

## Change

- **GOAL.md, "Running `/goal Achieve GOAL.md`":**
  - A session achieves GOAL.md by landing one item or by stopping under
    "Stop instead".
  - The first message copies the "Stop instead" rule as well as the "Done
    when" list.
  - An owner's request to stop is a stop reason, which ends the session at
    once with the unfinished work listed.
  - A final message that starts with `GOAL.md stop:` and gives a listed
    reason achieves GOAL.md for the session.
  - Names `/goal clear` as the immediate exit.
- **GOAL.md, "Devcontainer setup":** sets `GOTOOLCHAIN` from `go.mod`'s
  `toolchain` line, then exports that toolchain's `GOROOT` and puts its
  `bin` first on PATH.
- **`.llm/prompts/goal.md`:** the stopping comment explains both exits.

## Repeating the task with the revised text

- This container's `/etc/environment` pins `GOTOOLCHAIN=local` and
  `GOROOT=/usr/local/go`. Without the new setup line, `go list ./cmd/server`
  fails with
  `go: go.mod requires go >= 1.27.0 (running go 1.26.11; GOTOOLCHAIN=local)`.
- `GOTOOLCHAIN` alone fixes `go`, but `npm run check:agent-workflow` still
  failed: `scripts/check-go-format.sh` calls the gofmt on PATH (1.26), which
  flags `internal/db/notification_delivery_audience.go`. Putting the 1.27
  `bin` first without `GOROOT` failed with
  `compile: version "go1.26.11" does not match go tool version "go1.27.4"`.
- With the three exports, from the repository root, `go version` printed
  `go1.27.4`, and `npm run check:agent-workflow` printed
  `Agent workflow checks passed`.
- The stand-in checker accepted both legitimate stops in 5 of 5 runs each
  (table above).
