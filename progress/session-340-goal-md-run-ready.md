# Session 340 · Make `/goal Achieve GOAL.md` self-contained

The owner asked for a GOAL.md that runs cleanly with the bare prompt
`/goal Achieve GOAL.md`. The reading task was to start a fresh devcontainer
session with that prompt and land one Focus queue item, as session 339 did
for O3 (#403).

## Missing or misleading instructions

| Gap in GOAL.md before                                                                                                                       | Evidence from session 339                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Read literally, "Achieve GOAL.md" means the whole roadmap. The completion evidence lived only in the long prompt in `.llm/prompts/goal.md`. | The `/goal` checker reads only the transcript, so a bare prompt had no stated done condition and no stop report.                                             |
| Step 1 said to sync with `origin/main`, but `origin` is SSH.                                                                                | `git fetch` and `git ls-remote origin` both failed: "Please make sure you have the correct access rights". A plain pull uses the same remote.                |
| Nothing said which npm to use.                                                                                                              | The container had Node 22.23.2 and npm 10.9.8. `package.json` pins npm 12.2.3, which the license gate and lockfile updates need.                             |
| Nothing said review threads block merging.                                                                                                  | With `CI Success` green, PR #403 stayed `BLOCKED` until the bot review thread was resolved. The live ruleset sets `required_review_thread_resolution: true`. |
| Nothing said how to wait for CI under `/goal`.                                                                                              | A watch started before a push exited on the old run, and ending a turn while checks run is sent back by the hook.                                            |
| `.llm/context.md` linked to `GOAL.md#choose-the-sessions-work`.                                                                             | GOAL.md has no such heading.                                                                                                                                 |

## Change

- **GOAL.md:**
  - New section "Running `/goal Achieve GOAL.md`". One session lands one
    item. The first and final messages print the "Done when" list with its
    command outputs, and a session that stops starts its final message
    with `GOAL.md stop:`.
  - "Devcontainer setup" gives the prefixes for `gh`, git over HTTPS and
    the pinned npm.
  - "Review and delivery" gains the bot-review, thread-resolution and
    CI-wait rules.
  - "Record the outcome" says how to number a progress note.
- **`.llm/prompts/goal.md`:** reduced to the short prompt. The done
  criteria live only in GOAL.md.
- **`.llm/context.md`:** links to `GOAL.md#session-loop`.

## Repeating the task with the revised text

On a clean `main` at `365e06b`, the setup block copied from GOAL.md ran as
written:

- `git ... pull --ff-only` printed `Already up to date.`
- `gh api user` succeeded.
- `npm --version` printed `12.2.3`.
- `git status -sb` printed `## main...origin/main`.

Every `#` link in GOAL.md, the prompt and `.llm/context.md` resolves to a
GOAL.md heading.

The first try of the block ran with uncommitted edits and failed with
`cannot pull with rebase: You have unstaged changes`, because this
container sets `pull.rebase=true`. A session starts from a clean tree, so
the text is unchanged.
