# Goal

Land verified improvements to Lit Ledger from the [remaining work in PLAN.md](./PLAN.md) and [open issues](https://github.com/Ambiguous-Interactive/lit-ledger/issues).

## Choose the session's work

- Each working session has a hard upper bound of three hours (3h), including
  CI and review waits. Stop by that deadline and record any outstanding work
  and verification so a later session can resume it.
- Bring the working branch up to date with `origin/main`. Check CI on main. If it is red, identify the cause, fix it, and verify recovery.
- Resume unfinished work, including draft PRs. Review dependency updates against the current manifests and `CI Success` before incorporating them.
- Prioritize issues by their impact on readers, librarians, and operators. Give data loss, access failures, and broken library workflows priority. Use the next milestone in the plan to select work when no higher-impact issue needs attention.
- Choose one bounded outcome at a time. Before editing, state what someone should be able to observe when the task succeeds.

## Work from evidence

Inspect the affected path, existing tests, and relevant repository skills first. When a decision depends on current upstream behavior, an unfamiliar technique, or competing approaches, consult current primary sources. Record the finding that informed the choice and how it applies here.

| Task                                 | How to verify the change                                                                                                                                                                                                                            |
| ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Bug or new behavior                  | Exercise the affected path with a focused test. Observe it fail for the expected reason, make the change, then rerun the same test and observe it pass.                                                                                             |
| Behavior-preserving refactor         | Find or add a characterization test for observable behavior. Run it successfully before editing and again after the refactor.                                                                                                                       |
| Uncertain cause or performance claim | State a hypothesis and what result would disprove it. Gather a baseline, change one factor where feasible, and repeat the measurement under comparable conditions. If the evidence contradicts the hypothesis, revise it before broadening the fix. |
| Documentation correction             | Give the reader a concrete task. Identify the missing or misleading instruction, then repeat the same task using the revised text.                                                                                                                  |

Fix production defects in production code and test defects in tests. Rewrite or remove fragile checks while preserving coverage of the behavior that matters. Search for other instances of a confirmed failure mode and fix those with the same cause. Use table-driven cases for repeated examples and add diagnostics when they would distinguish plausible causes.

## Review and delivery

- Review the changed path for simplifications that preserve behavior. Can the layer that owns a rule eliminate duplicated checks or scattered branches? Does a wrapper clarify a contract? If related writes fail partway, what state can the user see? Prioritize findings by concrete consequence and rerun the behavior checks after simplifying.
- Commit and push small, coherent changes in one PR per session. Address actionable feedback and CI failures before starting the next task. For large changes and explicit adversarial reviews, follow the [bounded retrospective](./.llm/skills/agentic-retrospective-loop.md), including its recheck and escalation rules.
- Treat confirmed CodeRabbit rate limiting on the current PR head as non-blocking once all
  prior CodeRabbit findings are addressed and a complete feedback scan meets the repository's review
  requirements. Check inline threads, submitted review bodies, and PR comments, including out-of-diff
  findings. Record the head SHA, the CodeRabbit rate-limit evidence, and the disposition of its prior
  findings. A pending or missing review alone is insufficient evidence of throttling. Continue through
  normal required CI, review, and approval gates without waiting for another CodeRabbit run. A stale
  CodeRabbit changes request that still blocks GitHub can be dismissed only with existing repository
  authorization and a recorded rationale tied to the addressed head.
- Merge an in-scope PR once review feedback is resolved and the current revision passes the [pre-merge gates](./.llm/skills/mandatory-gates.md#tier-3-full-verify--pre-merge), including an explicit successful `CI Success`. If the head changes, verify the new revision before merging. Use the protected squash merge under standing authorization. Confirm the merge in GitHub and inspect CI on the resulting main commit.

### Visual evidence

Every PR with visual changes must show before and after captures inline in the
PR description. Attach them with the GitHub editor or `gh pr edit --attach`
(GitHub CLI 2.99.0 or newer), or embed images hosted in the same repository.
For repository-hosted captures,
keep the files on a separate evidence branch and use commit-pinned Markdown
image links that render for reviewers with repository access.
Use comparable states, viewports, and themes so the change is easy to
compare. Use PNG files for stills and animated WebP or GIF files at 45 frames
per second or higher for animations.

## Record the outcome

Record the outcome, the command or reading scenario, and the observed before-and-after results in `progress/session-NNN-brief-description.md`. Open detailed issues for follow-up work. Remove completed or obsolete items from `PLAN.md` so it contains only remaining work. See the [planning document guidelines](./.llm/skills/lean-planning-docs.md).
