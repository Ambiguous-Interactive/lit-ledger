# Session 243 · Edition review follow-up

Main remained at `50aec84b2e5d3704362b7fea63b350bc955393cc`, matching
`origin/main`. The main push passed CI Success. Both dependency PRs
remained red. The web-only PR changes its TypeScript manifest without
updating the lockfile. The root group changes React and React DOM in
mobile and replaces TypeScript 6 with 7 in the root, web, and mobile
manifests. The installed web and mobile build compiler already uses
TypeScript 7.0.2 through the native alias. Neither proposal was applied.
[Main CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45528981400/job/138921194143) ·
[Root group #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)

Resumed PR #238 from the checked-in tree corresponding to GitHub head
`515fdb650555a2b27fdfce0ccb64c9e727aecd30`. CI Success had passed and
CodeRabbit explicitly reported rate limiting on that revision. Its prior
review had two findings, attached comic issue numbers and discarded audit
write errors. The review scan covered inline threads, submitted review
bodies, and conversation comments. GitHub's tree for the screenshot links
in the PR description contains both PNGs with matching local blob hashes.
[PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238) ·
[Previous head CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45693204679/job/139486567017) ·
[Rate-limit check](https://github.com/Ambiguous-Interactive/lit-ledger/runs/139484105759)

The focused service test reproduced four failures. A comic issue marker
attached to its title triggered review despite a verified ISBN. A dated
sequel was accepted when it extended the catalog title. A conflict could
pass when blank-wins would change no field. A failed audit write produced
no diagnostic. An otherwise eligible no-op still refreshes the cover.
The eight-case holdout passed before changes and its subtests already
ran synchronously. The CLI command in GOAL.md was verified against the
installed `gh pr edit --help` and the release that introduced the flag.
[GitHub CLI 2.99.0](https://github.com/cli/cli/releases/tag/v2.99.0)

The implementation and adversarial reviews added cases for `C#8`, a
subtitle after punctuation within the base title, and `Batman# 1`. The
audit diagnostic carries the job's activity even after worker cancellation.
The recovery behavior after a failed write still needs a retry policy.
[Follow-up #239](https://github.com/Ambiguous-Interactive/lit-ledger/issues/239)

The focused regressions passed after the changes, including the existing
holdout totals and the cover refresh for an eligible no-op. The delimiter
scan matched whole-prefix normalization on 30,000 generated Unicode
titles during review. In a punctuation-heavy local probe, the per-title
comparison fell from approximately 100 ms to 0.25 ms after the scan
started normalizing each segment once. The StoryGraph export screen's
six tests, the API client generation check, and both PLAN.md lints passed.

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEditionReview|TestBulkEnrichmentEditionReview|TestEnrichmentJobService_LogsBookAuditWriteFailure|TestApplyMergedToBook|TestEnrichmentJobService_EditionReview' -count=1
npm run test --workspace web -- src/pages/__tests__/ImportExport.test.tsx
npm run check:api-client
make lint-plan-leanness lint-plan-checkboxes
```
