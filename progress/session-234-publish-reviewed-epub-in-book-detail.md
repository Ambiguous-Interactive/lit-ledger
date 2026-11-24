# Session 234 — Publish reviewed EPUBs from Book Detail

Main matched `08f3763` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45455438730/job/138666835104).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

For [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187),
contributors can publish a clean reviewed EPUB from Book Detail. The
browser sends the edition choice displayed to the contributor. The
server checks it before copying bytes and rechecks the saved target
when committing publication. Using POST prevents older servers from
handling a conditional request as a legacy publication. Existing PUT
clients retain their original behavior.

```bash
go test -race -tags fts5 ./internal/api -run '^(TestLocalReviewedEPUBPublication|TestDocumentedOpenAPIRoutesAreRegistered|TestRouteClassificationCoversEveryRegisteredRoute)$' -count=1
go test -tags fts5 ./internal/db -run '^TestUploadSessionRepositoryContract$' -count=1
npm run test:e2e --workspace web -- private-epub-publication.spec.ts
```

The API regression first returned 405. The new method rejects an absent
confirmation or a stale choice and preserves the existing unpublished
state. The browser initially stopped at the missing publication action.
The route contract caught a missing permissions classification. The POST
now carries the same library scope as the original publication method.
The passing scenarios publish to an existing edition, recover a distinct
edition after a change in another tab, resend the original file if staged
bytes are missing, and reconcile a lost response through upload status.
The new copy appears under its edition beside the existing paperback.

Review reproduced an obsolete edition remaining selectable after a
publication conflict and the success message disappearing after a
catalog refresh failed. Publication conflicts refresh the catalog as
well as upload status. An acknowledged publication stays visible for
the current book and authorization scope while the catalog reloads.
Reading the completion status of another upload also refreshes the
catalog, so two published copies can appear under the same edition.

Multi-library copy removal and the real reader journeys remain in
[#187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187) and
[#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
