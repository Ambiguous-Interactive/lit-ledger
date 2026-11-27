# Session 248 · Review reused ISBNs without catalog dates

The GitHub connector confirmed that main matched local `origin/main` at
`871cd42537d0f9212ef1422960f83020bf2e356e` and that
[CI Success passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45955803947/job/140363650236).
No draft PRs were open. The last two proposals still had failed CI Success
jobs. Web and mobile already use TypeScript 7.0.2 through the native alias.
Root tools and web lint use TypeScript 6.0.3. Web uses React and React DOM
19.3.1 and mobile uses 19.3.0. Neither proposal was incorporated.
[Root group #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

The Library of Congress describes publishers reusing ISBNs for unrelated
resources. The existing Open Library fixture has this shape. Bulk
enrichment trusted that ISBN when dates were missing. Its service test
also applied a description for unrelated titles when their dates agreed.
[Library of Congress discussion](https://www.loc.gov/marc/marbi/2004/2004-dp04.html) ·
[Catalog records and holdout](../docs/metadata-matching-evaluation.md#reused-isbns-and-indistinguishable-editions)

The focused tests failed on both cases before the fix. They passed after
the service used its existing title comparison for both provider agreement
and catalog agreement. The known reused ISBN goes to review with or without
the catalog date. The review path leaves the book and its cover generation
untouched. The eight-case holdout reduces wrong automatic selections from
two to one and keeps both verified ISBN controls eligible.
The remaining collision has the same recorded title and first author.
[Issue #237](https://github.com/Ambiguous-Interactive/lit-ledger/issues/237)

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run '^(TestBulkEditionReviewAmbiguousWorkHoldout|TestBulkEnrichmentEditionReview)$' -count=1
```

Review reproduced a regression with undated catalog titles that matched
the beginning of a provider's longer title. The final rule keeps the
existing date check for those titles. A verified _Frankenstein_ listing
with an undated subtitle extension still applies. A dated _Dune Messiah_
listing under the _Dune_ ISBN still goes to review. Translated and alternate
titles with little overlap can also go to review because the current
catalog fields cannot distinguish them from an ISBN reused for another work.

The focused coverage run covered 100% of statements in the review
decision and its date check, and 95.2% in the title comparison.
Metadata package statement coverage moved from 79.5% to 79.6%.
