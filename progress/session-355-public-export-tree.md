# Session 355 · Build the public export tree and make guardrails export-ready (O6a)

Focus item **O6a** (split from O6, [#373](https://github.com/Ambiguous-Interactive/lit-ledger/issues/373)).
`scripts/export-public-tree.sh <dest>` turns `git archive HEAD` into the
verified public export: it applies `public-export.manifest`, inserts the
fresh-repo "About this repository" README section, writes
`.public-export.json` provenance, and creates one deterministic git
commit — two runs against the same source HEAD produce the same export
commit id. `--gates` runs the export verification suite inside the
export with `LIT_LEDGER_PUBLIC_EXPORT=1` exported: npm ci, the O2
secret scan (`scan-secrets --dir=.`), the api-client contract, the O1
license gate, and `make agent-workflow-checks`.

## Baseline (main at `b4340c06`)

A hand-built export (archive minus the manifest entries, fresh
single-commit repo, 1779 files / 23244 KiB on disk) failed the gates the
item said must pass inside an export:

- `check-changelog.sh` exited 1: "unable to determine changelog diff
  range".
- `check-plan-leanness.mjs` and `check-plan-aws-lowcost.mjs` exited 2:
  PLAN.md is excluded from the export.
- `public-export-contracts.test.sh` failed with 4 stale-entry
  violations: the manifest's entries are exactly the excluded paths.

## Changes

- `check-changelog.sh` resolves a single-commit repository to a sentinel
  and passes with an explanation, only when the export gate runner's
  signal (`LIT_LEDGER_PUBLIC_EXPORT=1`) is set and the provenance file
  carries schema 1, a 40-hex sourceCommit, and a positive fileCount. A
  repo with any remote-tracking ref still resolves a range first, and
  explicit `--range`/`CHANGELOG_DIFF_RANGE` values are honored
  literally, so shallow CI checkouts and hand-passed sentinels are
  unaffected; the fresh public repo's first CI run (O7) needs the skip.
- `check-plan-leanness.mjs` and `check-plan-aws-lowcost.mjs` treat a
  missing `PLAN.md` as not-applicable only when
  `LIT_LEDGER_PUBLIC_EXPORT=1` (shared helper
  `scripts/lib/public-export-context.mjs`) and only for the default
  PLAN.md target; without the variable a missing PLAN.md still fails,
  so deleting PLAN.md from the source repo stays a hard error.
- `public-export-contracts.test.sh` flips to export context only when
  the provenance file is tracked, valid JSON with the writer's
  structure, and its `manifestEntries` equal the parsed manifest — and
  the gate runner's signal is set. There a tracked manifest entry fails
  ("internal path must not be tracked inside a public export").
- `export-public-tree.sh` itself: single resolved source commit for the
  archive, tracked-path listing (HEAD tree via `git ls-tree -r`),
  manifest extraction, and provenance; index-of-HEAD expectations that
  catch `export-ignore` and gitlinks (rejected loudly); literal
  manifest matching that rejects whitespace entries; physical-path
  destination containment (symlink leaf, dangling symlink, newline-only
  stray files all refused); `git add -f -A` so tracked-but-ignored
  files reach the export commit; JSON-escaped provenance.
- `preflight-agent-contracts.sh` reruns the export contracts when the
  export builder or its fixtures change; `make agent-workflow-checks`
  gained `test-export-public-tree`.

## Verification

- `scripts/export-public-tree.test.sh` (behavior fixtures, ~20 cases):
  exclusion coverage (file, directory, quoted, backslash, whitespace,
  newline names), README section placement, provenance fields and JSON
  validity, single clean deterministic commit, refusal of non-empty,
  in-repo, symlinked, dangling-symlink, and newline-only-contents
  destinations, malformed/stale/worktree-edited manifest failures,
  export-ignore and gitlink failures, staged-deletion tolerance, and
  `--gates` tool preflights (missing node/npm/go/make and an unpinned
  npm each stop the suite before the first gate runs).
- Export-context fixtures in the public-export contract behavior tests
  (22 cases); the changelog single-commit fixture pins the skip in both
  directions (signal + valid provenance passes; missing provenance,
  schema-less, incomplete, or no-signal cases fail).
- Full export gate suite against the final PR head passed: all five
  gates (npm ci, secret scan, api-client, license, agent workflow
  checks) inside a clean export of 1782 files / 19415181 file bytes.
- Reviewer findings were addressed across nine rounds (bot-auto-commit
  and CodeRabbit): every thread answered with a fix or evidence and
  resolved.

## Hand-off

- **O7 cutover wiring**: the post-cutover public repo must set
  `LIT_LEDGER_PUBLIC_EXPORT=1` in the CI lane that runs the export
  contracts (its own reviewed `ci.yml`), or its runs would apply
  source-context rules to paths that never return. Recorded on #373.
- **O6b** remains: the Docker image build gate inside the export (needs
  CI's Docker runtime) and #396's reviewed gitleaks skip list.

