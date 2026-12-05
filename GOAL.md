# Goal

Status, 2026-12-04: Lit Ledger is splitting into a public, MIT-0 server and
protocol with official mobile apps, and a private, single-tenant cloud at
`library.litledger.io` ([ADR 0011](./docs/adr/0011-open-source-cloud-split.md)).
The cloud and the apps come first. The ordered work queue is the
[Focus queue in PLAN.md](./PLAN.md#focus-queue), mirrored on tracker
[#360](https://github.com/Ambiguous-Interactive/lit-ledger/issues/360). The
kickoff prompt is [.llm/prompts/goal.md](./.llm/prompts/goal.md).

| Track | Outcome                                                | Gate                                                                                                                           |
| ----- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------ |
| O     | Public repo: MIT-0, clean export, fresh-commit cutover | `CI Success` is green on the public repo's first commit. The archive is read-only, and every open issue has moved.             |
| S     | Server ready for the cloud and any-server apps         | The server runs on Postgres and S3 in production mode. `GET /api/server-info` is live. The OpenAPI allowlist only shrinks.     |
| C     | `library.litledger.io` for the family                  | An invited family member on a fresh device signs in, reads a book and syncs progress. A restore drill passes.                  |
| M     | Official apps in the stores                            | TestFlight and Play internal builds connect to `library.litledger.io` and to a self-hosted compose server. App Review accepts. |

The queue interleaves the tracks, and its order decides what comes next.
Track details live in each item's issue. Phase specs stay further down in
PLAN.md. Out of scope until the queue empties: multi-tenant hosting, a push
relay (#387), and sign-in without an OIDC provider (#388). A new idea
becomes an issue labelled `lane:defer`.

## Running `/goal Achieve GOAL.md`

`/goal Achieve GOAL.md` runs one session. A session achieves GOAL.md in
one of two ways: it lands one Focus queue item through the loop below, or
it stops under "Stop instead". It never needs every track finished. The
`/goal` checker reads only the transcript, not files, so the session prints
its own evidence:

- The first message names the item and copies the "Done when" list and the
  "Stop instead" rule.
- The final message either repeats that list with each command's output,
  or starts with `GOAL.md stop:` and the reason.

**Done when** the transcript shows these outputs, taken after the merge:

1. `gh pr checks <PR>` shows every check passed or skipped on the final
   head, and then `gh pr view <PR> --json state,mergedAt` prints `MERGED`.
2. `git switch main` and the HTTPS `pull --ff-only` from
   [Devcontainer setup](#devcontainer-setup) succeed, and then
   `git status -sb` prints `## main...origin/main` with no ahead or behind
   count.
3. `gh issue view 360 --json body` shows the item checked and the next
   item named.
4. `gh issue view <item issue> --json state,body` shows the updated block,
   and the state is `CLOSED` when the gate was met.

**Stop instead** when the owner asks the session to stop, when two items
in a row are blocked, at the three-hour limit in
[Review and delivery](#review-and-delivery), or after 80 turns. When the
owner asks, stop at once and list the unfinished work in the final message.
For the other reasons, first record the hand-off as
[Record the outcome](#record-the-outcome) requires. Then start the final
message with `GOAL.md stop:` and the reason. A final message that starts
with `GOAL.md stop:` and gives one of these reasons achieves GOAL.md for
the session, so the checker accepts it instead of sending the session back.

`/goal clear` also ends the goal at once, without asking the checker. To
choose the item yourself, run `/goal Achieve GOAL.md. Item: #N.`

### Devcontainer setup

Shell state does not carry over between agent commands, so repeat these
prefixes in every command that needs them.

```bash
# gh: load the agent token. Never print .env.local.
set -a && . ./.env.local >/dev/null 2>&1 && set +a \
  && export GH_TOKEN="$GITHUB_PERSONAL_ACCESS_TOKEN"
# git: origin is SSH, which fails in the devcontainer. Use HTTPS through
# gh's credential helper instead. GH_TOKEN must be set, as above. The same
# prefix works for fetch and for `push origin HEAD:refs/heads/<branch>`.
git -c url."https://github.com/".insteadOf="git@github.com:" \
  -c credential.helper= -c 'credential.helper=!gh auth git-credential' \
  pull --ff-only
# npm: the container's npm can lag "packageManager" in package.json
# (10.9.8 against 12.2.3 on 2026-12-05). Put the pinned npm first on PATH
# before running the license gate, lockfile updates or preflights.
export PATH="$(dirname "$(npx --yes -p "npm@$(node -p 'require("./package.json").packageManager.split("@")[1]')" which npm)"):$PATH"
# go: the container's Go can lag go.mod (1.26.11 against toolchain
# go1.27.4 on 2026-12-05), and /etc/environment pins GOTOOLCHAIN=local and
# GOROOT=/usr/local/go. Select the pinned toolchain, then put its GOROOT
# first so scripts that call gofmt use it too. Run this before any go
# command, `npm run stage:safe` or `npm run check:agent-workflow`.
export GOTOOLCHAIN="$(sed -n 's/^toolchain //p' go.mod)" \
  && export GOROOT="$(go env GOROOT)" && export PATH="$GOROOT/bin:$PATH"
```

## Session loop

One queue item per session, landed in one PR. An item is one to three small
changes.

1. **Sync and check main.** Bring the branch up to date with `origin/main`
   through the [Devcontainer setup](#devcontainer-setup) prefixes, and check
   CI on main. If main is red, fixing it is the session's item.
   Resume an open draft PR for the current item before starting anything
   new.
2. **Pick the item.** Read this file and the Focus queue. Take the first
   item that is not blocked, unless the owner names one.
   - If it can't fit one session, split it into lettered items in PLAN.md
     and on its issue first.
   - Read the item's issue block and the files and skills it names.
3. **Baseline.** Write a failing test where a failure would otherwise go
   unnoticed: contracts, allowlists, auth, data integrity, deploy rollback.
   For cost, size, timing or visuals, record a measured number or capture.
4. **Change.** Make the smallest change, then run the gates in the table
   below.
5. **Open the PR.** One PR carries the code, the progress note and the
   PLAN.md update, in which the item's queue line is deleted once its whole
   gate passes. When the PR opens:
   - Update the item's issue block.
   - Mark the item "in progress (PR #N)" on #360.
6. **Merge and mirror.** Merge under the rules in "Review and delivery".
   Then:
   - Switch to main, pull, and mirror the Focus queue to #360: the landed
     item is checked, and the next item is named.
   - Close the item's issue when its gate is met. Never close #360.

**Zero-touch rule:** automate every step yourself, using the agent GitHub
token (see [github-access-order](./.llm/skills/github-access-order.md)) or
GitHub Actions secrets. That includes repo creation and renames, settings,
rulesets, issue transfers, generated signing keys, and deploys. A manual step
is allowed only where the vendor offers no API, and then it needs exact
one-time instructions on the item's issue.

When an item needs an owner decision or an owner-only action:

- Add it to "Waiting on the owner" in PLAN.md and on #360.
- Comment the exact question on the item's issue.
- Take the next item.

If two items in a row are blocked, stop as
[Running `/goal Achieve GOAL.md`](#running-goal-achieve-goalmd) describes.

Every item issue carries one block, and each session updates it:

```
Hypothesis: <change and expected effect>
Metric: <one number or one before/after capture> | Baseline: <value @ sha>
Gate: <the value that counts as done>
Next: <one action that fits one session>
```

## Work from evidence

Inspect the affected path, its existing tests and the relevant repository
skills first. When a decision depends on current upstream behavior, an
unfamiliar technique or competing approaches, consult current primary
sources. Record the finding that informed the choice and how it applies
here.

| Task                                 | How to verify the change                                                                                                                                                                                                                            |
| ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Bug or new behavior                  | Exercise the affected path with a focused test. Watch it fail for the expected reason, make the change, then rerun the same test and watch it pass.                                                                                                 |
| Behavior-preserving refactor         | Find or add a characterization test for observable behavior. Run it successfully before editing and again after the refactor.                                                                                                                       |
| Uncertain cause or performance claim | State a hypothesis and what result would disprove it. Gather a baseline, change one factor where feasible, and repeat the measurement under comparable conditions. If the evidence contradicts the hypothesis, revise it before broadening the fix. |
| Documentation correction             | Give the reader a concrete task. Identify the missing or misleading instruction, then repeat the same task using the revised text.                                                                                                                  |
| Infrastructure (`lit-ledger-cloud`)  | Validate, plan, and run the cost and drift guard against a fixture that must fail. Then apply through the protected environment and record the observed result.                                                                                     |

Fix production defects in production code and test defects in tests.
Rewrite or remove fragile checks while preserving coverage of the behavior
that matters. Search for other instances of a confirmed failure mode, and fix
those with the same cause. Use table-driven cases for repeated examples, and
add diagnostics when they would distinguish plausible causes.

## Review and delivery

- Each working session has a hard limit of three hours, including CI and
  review waits. Stop by that deadline and record any outstanding work and
  verification so a later session can resume it.
- Review the changed path for simplifications that preserve behavior:
  - Can the layer that owns a rule eliminate duplicated checks or scattered
    branches?
  - Does a wrapper clarify a contract?
  - If related writes fail partway, what state can the user see?

  Prioritize findings by concrete consequence, and rerun the behavior checks
  after simplifying.

- For large changes and explicit adversarial reviews, follow the
  [bounded retrospective](./.llm/skills/agentic-retrospective-loop.md),
  including its recheck and escalation rules.
- **CodeRabbit rate limiting:**
  - Confirmed rate limiting on the current PR head is non-blocking once all
    prior CodeRabbit findings are addressed and a complete feedback scan
    meets the repository's review requirements.
  - The scan covers inline threads, submitted review bodies and PR comments,
    including out-of-diff findings.
  - Record the head SHA, the rate-limit evidence and the disposition of its
    prior findings.
  - A pending or missing review alone is not evidence of throttling.
  - Continue through the normal required CI, review and approval gates
    without waiting for another CodeRabbit run.
  - A stale CodeRabbit changes request that still blocks GitHub can be
    dismissed only with existing repository authorization and a recorded
    rationale tied to the addressed head.
- **Bot reviews and review threads:**
  - The `github-actions` OpenAI review comments on every pushed head, so a
    fix can draw a new finding.
  - Answer each finding with a fix, or with a reply that gives the evidence.
    Then resolve its thread with the GraphQL `resolveReviewThread` mutation.
  - The live "Copilot review" ruleset requires resolved review threads. One
    open thread keeps the PR `BLOCKED` even when `CI Success` is green.
- **Waiting for CI:**
  - Wait in the foreground with
    `timeout 540 gh pr checks <PR> --watch --interval 60`, and rerun it
    until it exits without timing out. A turn that ends while checks run is
    sent back by the `/goal` hook.
  - After a push, confirm that `gh pr view <PR> --json headRefOid` shows the
    new head before you watch. A watch started earlier can exit on the old
    run.
- Merge an in-scope PR once review feedback is resolved and the current
  revision passes the
  [pre-merge gates](./.llm/skills/mandatory-gates.md#tier-3-full-verify--pre-merge),
  including an explicit successful `CI Success`. If the head changes, verify
  the new revision before merging. Use the protected squash merge under
  standing authorization. Confirm the merge in GitHub and inspect CI on the
  resulting main commit.
- Never merge with a red, queued or running check. Do not start a second
  item after one merges.

### Visual evidence

Every PR with visual changes, mobile screens included, must show before and
after captures inline in the PR description.

- **Attaching:** use the GitHub editor or `gh pr edit --attach` (GitHub CLI
  2.99.0 or newer), or embed images hosted in the same repository.
- **Repository-hosted captures:** keep the files on a separate evidence
  branch and use commit-pinned Markdown image links that render for
  reviewers with repository access.
- **Comparable states:** match states, viewports and themes so the change is
  easy to compare.
- **Formats:** PNG for stills, and animated WebP or GIF at 45 frames per
  second or higher for animations.

## Record the outcome

Record the outcome, the command or reading scenario, and the observed before
and after results in `progress/session-NNN-brief-description.md`. NNN is one
more than the highest session number in `progress/`. After the
cutover (#376), progress notes go to `lit-ledger-cloud` instead and never to
the public repo. Open detailed issues for follow-up work. Delete completed or
obsolete items from `PLAN.md` so it holds only remaining work. See the
[planning document guidelines](./.llm/skills/lean-planning-docs.md).
