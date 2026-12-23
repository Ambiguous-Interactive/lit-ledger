# Goal prompt (one focus item per session)

Start a session with:

```text
/goal Achieve GOAL.md
```

Claude Code's built-in `/goal` keeps a session working until a small model,
reading only the transcript, judges the condition met. That model cannot
read files. The section
[Running `/goal Achieve GOAL.md`](../../GOAL.md#running-goal-achieve-goalmd)
therefore defines achievement for one session as one landed Focus queue
item, and it makes the session print the evidence in its first and final
messages. The short condition is enough. The pattern is adapted from
`Ambiguous-Interactive/vibe-games` `.llm/prompts/goal.md`.

## Comments

- **Choosing an item:** run `/goal Achieve GOAL.md. Item: #N.`
- **Running several items:** start a fresh session for each one with the
  same prompt.
- **Inspecting and stopping:** `/goal` with no argument shows the condition,
  the turns and the evaluator's last reason. `/goal clear` ends the goal at
  once. Telling the session to stop also works: an owner's request is one
  of GOAL.md's stop reasons, and the session's first message copies that
  rule, so the checker accepts the `GOAL.md stop:` reply instead of sending
  the session back.
- **Handoff between sessions:** a goal doesn't carry over to a new session,
  so every session must leave the Focus queue, tracker Ambiguous-Interactive/lit-ledger#17 and the item's
  issue block current. That state is what the next session reads.
- **GitHub, git and npm in the devcontainer:** see
  [Devcontainer setup](../../GOAL.md#devcontainer-setup) and
  [github-access-order](../skills/github-access-order/SKILL.md).
- **After the cutover (Ambiguous-Interactive/lit-ledger-archive#376):** the prompt moves with the public repo, and
  the tracker number changes after `gh issue transfer`. Update the
  references in GOAL.md and here in the same PR.
