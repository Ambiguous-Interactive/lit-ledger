# Session 255 · Short fiction edition evidence

The GitHub connector confirmed main at
`8b939cfd3da88d9485ffb7bd8b2e97e55a2ecba0` with a successful
[CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46106324810/job/140861098600).
[PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238) was
already merged. Both open dependency PRs failed `CI Success`. Main uses
the native TypeScript 7 alias for web and mobile builds and TypeScript
6.0.3 for root tooling and web lint. Web already uses React and React DOM
19.3.1. Mobile pins React and React DOM 19.3.0.
[Root dependency check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web dependency check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

For [#255](https://github.com/Ambiguous-Interactive/lit-ledger/issues/255),
the existing author-credit holdout reproduced a wrong match on the
undated short version of _Flowers for Algernon_. The new 13-case replay
adds documented short and novel records for _Ender's Game_, retains the
published years in selected scenarios, and exercises correct ISBN-less
and verified ISBN controls.

```bash
go test ./internal/metadata -run 'TestBulkEditionReview(AuthorCredit|ShortFiction)Holdout' -count=1 -v
go test -tags fts5 ./internal/calibre ./internal/services \
  -run 'TestMapBook|TestMapIdentifiers|TestEnrichBookAndApply_UndatedAuthorCredits|TestBulkEnrichmentEditionReview' -count=1
```

Omitting catalog dates left all four wrong-target scenarios eligible.
Retaining the available years caught two and deferred two correct novels
whose catalog dates described their first editions. Sending both known
sparse collisions to review caught the remaining two wrong-target
scenarios and deferred two more correct novels. Reviewing all sparse
records added one more correct deferral. Both verified ISBNs remained
eligible under each policy. The evaluation uses fixed responses and
records the sample's limits. The session makes no production policy
change.
[Source records, replay, and import inventory](../docs/metadata-matching-evaluation.md#identical-titles-and-author-credits)

The disposable Calibre probe imported each novel individually, then
repeated each test with the earlier fiction also present. Isolated novels
retained their publication dates and edition IDs, with no catalog ISBN or
page count. With both versions present, both source UUIDs remained in
mappings, but both pointed to the same catalog book, with one EPUB edition.
The short fiction supplied the retained date and edition ID.
[Same-title import follow-up #257](https://github.com/Ambiguous-Interactive/lit-ledger/issues/257) ·
[Source ISBN follow-up #258](https://github.com/Ambiguous-Interactive/lit-ledger/issues/258)

The full backend coverage check passed at 75.1% of statements.
The metadata package stayed at 82.4%. Backend vet, staticcheck, and
golangci-lint passed.
