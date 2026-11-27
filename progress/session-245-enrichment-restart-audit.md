# Session 245 · Enrichment audit after restart

[Issue #240](https://github.com/Ambiguous-Interactive/lit-ledger/issues/240)
covers a restart after metadata was applied but the book's outcome could
not be written. Work started from `f57ce44` after
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45930157433/job/140282235940).
The open dependency proposals
[#203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)
both report a failed `CI Success`. The root, web, and mobile workspaces
still use TypeScript 6.0.3 for tooling. Web uses React and React DOM 19.3.1,
and mobile pins 19.3.0.

## Restart behavior

The regression applies a real catalog title change, injects failures at
the book audit and job finalization boundaries, and starts a new
enrichment worker. Before the fix, boot repair marked the book skipped
and set a processed timestamp even though the title had changed. A
51-book browser fixture also placed an affected book beyond the only
visible page.

Boot repair now fails the running job and leaves recorded and unrecorded
book rows intact. Progress counts the recorded outcomes. The job
diagnostic directs librarians to inspect books before retrying. Job Detail
shows unrecorded outcomes as Outcome unknown when a job had started, and
as Not started when the job ended before work began. The API continues
to expose an unrecorded outcome as `pending`. The worker calls
enrichment once in the restart regression.

The separate startup failure path is tracked in
[issue #242](https://github.com/Ambiguous-Interactive/lit-ledger/issues/242).

## Verification

```bash
go test -race -tags fts5 ./internal/db -run '^TestEnrichmentJobsRepositoryContract$' -count=1
go test -race -tags fts5 ./internal/services -run '^TestEnrichmentRestartAfterUnrecordedApplyServiceDBContract$' -count=1
npm run test --workspace web -- src/components/__tests__/JobProgress.test.tsx src/pages/__tests__/EnrichmentJobs.pagination.test.tsx src/pages/__tests__/EnrichmentJobs.realtime.test.tsx
```

The database and worker contracts pass on SQLite and PostgreSQL 19. The
frontend regression reaches the second page from a keyboard-selected job,
resets the page when switching jobs, and can retry a failed page request.
Job-specific realtime updates refresh the current page. If the job finishes
while a librarian is paging through it, the audit stays visible.

Chromium compared the same 51-book job at 1,280 × 900 in the light theme.
The second page exposes Book #51's unknown outcome. Pressing Enter on Next
keeps focus on the control as the page loads, then Shift+Tab reaches Previous.

[Before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/312fdc4cec8019abb9a5a8cc18023902a3a5114d/pr-visual-evidence/enrichment-restart-audit/before-51.png)
· [After](https://github.com/Ambiguous-Interactive/lit-ledger/blob/312fdc4cec8019abb9a5a8cc18023902a3a5114d/pr-visual-evidence/enrichment-restart-audit/after-51.png)
· [Book #51](https://github.com/Ambiguous-Interactive/lit-ledger/blob/312fdc4cec8019abb9a5a8cc18023902a3a5114d/pr-visual-evidence/enrichment-restart-audit/after-page-2.png)

The full backend coverage run passed at 74.9% statement coverage.
The changed database and service packages stayed at 79.0% and 63.3%
respectively against the same SQLite baseline. The repair function reached
80.0% statement coverage.
