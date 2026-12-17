# Session 361 — O7: the scripted zero-touch cutover

Focus item **O7** (#376): script the cutover to the public repo and run it.
Tracker: #360. Decision: ADR 0011.

## What landed

- `scripts/cutover/publish-public-repo.sh` — the whole cutover in one
  idempotent, dry-run-by-default script with twelve phases: export
  (with the O6 gate suite, before anything destructive), rename to
  `lit-ledger-archive`, create the public repo (description,
  `https://litledger.io`, topics, squash-only), private vulnerability
  reporting with a `{"enabled":true}` read-back **before any push**,
  secret scanning + push protection + Dependabot alerts and updates
  (each read back), live ruleset replication (the un-versioned
  Copilot-review ruleset included) plus `apply-rulesets.sh` from inside
  the export, push of only the export's fresh commit, a CI Success wait
  on that first commit, private `lit-ledger-cloud` creation (the
  transfer destination C1 then bootstraps), transfer of every open issue
  with an old-to-new number map matched by exact title, archiving the old
  repo read-only, and local origin realignment (`--reset-local-main`
  opts into the destructive local reset).
- `scripts/cutover/publish-public-repo.test.sh` — 82 behavioral cases on
  a stateful fake `gh`/`git` (a rename moves the served state like
  GitHub does; mutations update read-backs), covering the dry-run plan,
  the happy path with call order (export → rename → create → PVR →
  security → rulesets → push → verify-ci → cloud → transfers → archive →
  local), per-phase idempotent skips on mid-cutover and finished-state
  re-runs, the cloud-set routing (122/377/378/380/382/384/386/390 to the
  cloud repo; everything else public; PRs filtered), the issue map
  schema, and fail-closed paths (missing token, non-admin token,
  diverged main, unverified PVR blocks the push, red CI Success).
- Export-context CI wiring (the O6a/#373 hand-off): `ci.yml`'s
  `changelog-gate` and `plan-doc-consistency` lanes set
  `LIT_LEDGER_PUBLIC_EXPORT=1` when `.public-export.json` is present, and
  the Makefile exports the same signal for `agent-workflow-checks` under
  an `ifneq ($(wildcard .public-export.json),)` block. The source repo
  never tracks the provenance file, so both lanes are inert here and
  deleting PLAN.md stays a hard error; in the public repo the tracked
  provenance file flips the guardrails that read the excluded files
  (PLAN.md, GOAL.md, progress/) to not-applicable. The export ships
  `ci.yml` verbatim, so the public repo needs no post-cutover patch.
- Preflight wiring: `preflight-agent-contracts.sh` runs the new test when
  `scripts/cutover/*` changes; `make test-publish-public-repo` joins
  `agent-workflow-checks`.

## Design decisions

- **Rulesets land before the push**, deviating from #376's numbered order
  (which applies them in step 4, after the push): the push-triggered
  `ruleset-drift` workflow would otherwise start on a repo with no
  rulesets and go red on the public repo's first commit. The required
  check does not block a direct push, so applying first is safe.
- **`lit-ledger-cloud` is created empty by the script**: #376 routes the
  C-track issues there, but C1 has not run yet, and the O7 gate requires
  zero open issues left in the archive. C1 still owns the bootstrap
  (layout, CI gate, gitleaks config, runbooks).
- **The rename illusion is handled**: after the rename, a GET of the old
  name follows GitHub's redirect to the archive, so existence checks
  compare the served `full_name` with the requested name
  (`repo_name_if_real`), and a run against the finished state exits 0
  instead of renaming the public repo back.
- **Commit identity** comes from the O6a builder ("Lit Ledger Export"),
  not the "Ambiguous Interactive" phrasing #376 predates: the
  deterministic export commit is the gate-verified artifact.

## Verification

- `bash scripts/cutover/publish-public-repo.test.sh`: 82 passed, 0 failed.
- `bash scripts/lint-shell-files.sh` clean on both new scripts.
- Dry-run plan reviewed against #376's step list.
- Workflow lint + contracts and the remaining pre-merge gates run on the
  PR (recorded there).

## Hand-off

- After the script merges, the same session runs it with `--apply` and
  records the observed before/after on #376; the session's outcome note
  moves to `lit-ledger-cloud` (created by the run) per GOAL.md, and the
  first public PR rewrites the transferred issue references in
  `.llm/prompts/goal.md` and the tracker using the recorded map.
