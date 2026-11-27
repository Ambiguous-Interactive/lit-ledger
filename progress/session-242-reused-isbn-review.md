# Session 242 · Reused ISBN review

GitHub reported `50aec84b2e5d3704362b7fea63b350bc955393cc` on main, matching
the local `origin/main`. The explicit CI Success jobs passed on main and on
PR #238 head `94e3d861a11a5b5ef0254244863c9f6d13bad2ae`. The PR review scan
covered inline threads, submitted reviews, and conversation comments. The
remaining thread requested the desktop and mobile PNG attachments in the
PR description. CodeRabbit reported rate limiting on the same head and had
no unresolved findings. The GitHub connector has no attachment upload and
`gh pr edit --attach` requires authentication. The paired PNGs are in the
original checkout under `.cache/pr-238-visual-evidence/`.
[Main CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45528981400/job/138921194143) ·
[PR CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45541088103/job/138961518596) ·
[CodeRabbit](https://github.com/Ambiguous-Interactive/lit-ledger/runs/138959522868) ·
[Attachment thread](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238#discussion_r4690051367)

## Bulk enrichment

The live Open Library adapter returned the wrong work for a reused ISBN
and marked it verified. The focused offline holdout failed on that case
before the change. The rule now sends the changed book to the bulk job's
Skipped audit when the ISBN matches but the title and year both strongly
conflict. The same holdout passes, and the service test verifies that
neither catalog data nor the cover generation changes in that case.
Repeating the live lookup returned the same candidate at confidence 1.00.
The dated catalog entry went to review, and the entry with the date omitted
remained eligible.

```bash
go test -tags fts5 ./internal/metadata -run '^TestBulkEditionReviewAmbiguousWorkHoldout$' -count=1
go test -race -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEditionReview|TestBulkEnrichmentEditionReview|TestEnrichmentJobService_EditionReview|TestApplyMergedToBook' -count=1
go test -timeout=20m -race -count=1 -tags fts5 ./...
npm run check:agent-workflow
```

The full race suite, repository agent workflow, backend coverage gate, and
static analysis passed. The new review helper reached 100% statement coverage.

The candidate policy reduced wrong automatic selections from three to two
across eight cases and preserved both verified ISBN controls. A blanket
review for undated, ISBN-less books caught one further collision and also
deferred a correct match. The implementation uses conflicting titles and
years as the review signal. The remaining ambiguity and tested alternatives
are documented in the evaluation. Issue #237 stays open through delivery.
The offline test reproduces the five policy totals from the eight labeled
cases, using the recorded baseline decisions and running the current rule.
[Holdout results](../docs/metadata-matching-evaluation.md#reused-isbns-and-indistinguishable-editions)

## Review and visual evidence

GitHub stores the visual comparisons on `pr-visual-evidence` and displays
them in the PR description through commit-pinned image links. The new
guidance records this alongside GitHub's attachment controls.

The fresh hosted review reported that two unrelated titles could share a
verified ISBN. The service regression reproduced a catalog write with the
same ISBN attached to _Pride and Prejudice_ and _The Matrix_. With the fix,
the book goes to review and the catalog row stays intact even without dates.
A provider that extends _Frankenstein_ with a subtitle and series text
still passes. The existing eight-case evaluation produced the same totals.
