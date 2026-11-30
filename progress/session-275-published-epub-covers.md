# Session 275 — Published EPUB covers in OPDS

The working branch started at main commit
`324b1667030a6a02411134ec4f25d16138fe25e4`.
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46349647847/job/141622498381).
Both open dependency PRs had a failed CI run on their current revisions
([#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)).
The root and web lint still use TypeScript 6, while web and mobile
already use the TypeScript 7 native compiler alias. Neither dependency
proposal was incorporated.

## Reader outcome

In the KOReader catalog, search for the EPUB, select it, and open **Book
cover**. On main the action was disabled for an EPUB with an embedded cover.
With this change the action opened the fixture image. The before and after
captures use KOReader v2026.07.1 at 600 × 800 pixels with the same cover
fixture and reader settings.
[KOReader captures](https://github.com/Ambiguous-Interactive/lit-ledger/tree/bce1633b555b13c4f7f35acd7cbe7a2594e7fab6/pr-visual-evidence/published-epub-covers)

The visible cover follows the published copy's library access. The server
recognizes the EPUB 3 manifest property or EPUB 2 cover metadata, and uses
the OPDS artwork relation recognized by KOReader. Publication records the
validated member path alongside the attachment. A temporary read error is
retryable. An absent or invalid cover leaves the ebook downloadable.
[EPUB 3.3 cover metadata](https://www.w3.org/TR/epub-33/#sec-cover-image) ·
[OPDS 1.2 artwork relations](https://specs.opds.io/opds-1.2#522-artwork-relations)

## Verification

```bash
go test -tags fts5 ./internal/api -run '^TestOPDSCoverFollowsPublishedCopyAccess$' -count=1
go test -tags fts5 ./internal/services -run 'PublishedEPUBCover|InspectEPUBPackage|EPUBRootfilePath' -count=1
go test -tags fts5 ./internal/db -run '^(TestOPDSRepositoryContract|TestUploadSessionRepositoryContract)$' -count=1 -v
```

The API regression initially failed because the feed omitted the image link.
It now checks catalog, search and collection listings, JPEG output, HEAD,
anonymous and unrelated credentials, revocation with the copy still attached,
and detachment. The existing handler returned an invalid-range response
without its private cache header. The direct cover response preserves that
header even when a client sends a Range header. The database contracts passed
on SQLite and a disposable PostgreSQL 15 cluster.

Hosted review found that an EPUB declaring `IMAGE/PNG` lost its cover. A
focused test reproduced the omission. It now passes after normalizing the
manifest media type before comparing it with the decoded image format.
[RFC 2045 §5.1](https://www.rfc-editor.org/rfc/rfc2045.html#section-5.1)

The focused run instrumented the API, database, and service packages together
and exercised more than 90% of statements in Go blocks that intersect changed
lines. The full suites with the same instrumentation improved coverage in
all three packages compared with main. Two consecutive independent defensive
rechecks found no actionable issues after remediation.

[Issue #292](https://github.com/Ambiguous-Interactive/lit-ledger/issues/292)
tracks covers in copies published before indexing. The plan also retains
cover generation for books with no embedded image.
