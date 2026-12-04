# Goal prompt (one focus item per session)

This prompt drives Claude Code's built-in `/goal`, which keeps a session
working until a completion condition is met. A small model checks that
condition against the transcript after each turn. It can't read files, so
the condition names output the session must print. The pattern is adapted
from `Ambiguous-Interactive/vibe-games` `.llm/prompts/goal.md`.

## Prompt

```
/goal Achieve GOAL.md: complete one item from the PLAN.md Focus queue and land it. First read GOAL.md, the "Focus queue" section of PLAN.md and ADR 0011. Take the first item that is not blocked, unless I named an issue. Read the item's issue and its Hypothesis / Metric / Baseline / Gate / Next block. Follow the GOAL.md session loop: sync main and check its CI, record the baseline (a failing test where a failure would go unnoticed, otherwise a measured number or capture), make the smallest change, run the gates GOAL.md and .llm/skills/mandatory-gates.md name for that kind of change, then open one PR. That PR carries the code, the progress note and the PLAN.md update that deletes the item's queue line. When it opens, update the item's issue block and mark the item "in progress (PR #N)" on tracker #360. After it merges, mirror the Focus queue to #360 and close the item's issue if its gate is met.

The goal is met only when this transcript shows all of these:
1. `gh pr checks <PR>` shows every check passed or skipped on the final head, and then `gh pr view <PR> --json state,mergedAt` prints MERGED.
2. `git switch main && git pull --ff-only` succeeds, and `git status -sb` shows main level with origin/main.
3. After the merge, `gh issue view 360 --json body` shows the item checked and the next item named.
4. `gh issue view <item issue> --json state,body` shows the updated block, and the state is CLOSED when the gate was met.

If the item needs an owner decision or an owner-only action, add it to "Waiting on the owner" in PLAN.md and on #360, comment the question on the item's issue, and take the next item. Never merge with a red, queued or running check. Do not start a second item after one merges. Stop and report if two items in a row are blocked, after 80 turns, or at the three-hour session limit.
```

## Comments

- **Choosing an item:** start the condition with `Item: #N.` and keep the
  rest the same.
- **Running several items:** start a fresh session for each one with the
  same prompt.
- **Inspecting and stopping:** `/goal` with no argument shows the condition,
  the turns and the evaluator's last reason. `/goal clear` stops it.
- **Handoff between sessions:** a goal doesn't carry over to a new session,
  so every session must leave the Focus queue, tracker #360 and the item's
  issue block current. That state is what the next session reads.
- **GitHub access in the devcontainer:** if `gh` isn't logged in, load
  `GITHUB_PERSONAL_ACCESS_TOKEN` from the gitignored `.env.local` into
  `GH_TOKEN` for each command, without printing it. See
  [github-access-order](../skills/github-access-order.md).
- **After the cutover (#376):** the prompt moves with the public repo, and
  the tracker number changes after `gh issue transfer`. Update both
  references in the same PR.
