# Session 254 · Review bulk matches that add an author credit

The GitHub connector confirmed that local `origin/main` matched main at
`7891a63db8461f61a14137ad912048689c1eb830`. No open PR was a draft.
Dependabot #203 and #236 had failed CI on their current heads. Web and mobile
already use TypeScript 7.0.2 through the native alias. Root tools and web lint
use TypeScript 6.0.3. Web uses React and React DOM 19.3.1, and mobile uses
React 19.3.0. The dependency updates were deferred.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46089855232/job/140809423290) ·
[Root group #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

Before the change, bulk apply wrote the provider description for an undated
catalog record of Asimov's _Nightfall_ from the later Asimov and Silverberg
novel. The focused regression expected the book and cover generation to
stay intact and failed on the catalog write. After the change, the same
case returns the existing edition-review error and preserves the book.
The bulk job records that error as Skipped. The case with both catalog
authors and the case with a verified ISBN still apply. A separate
fetch-to-apply test reproduced the wrong write against main and checked
that the verified novel still applied. The final decision reads the
catalog authors only if the credit can affect the outcome. Two independent
rechecks found no actionable issues after that revision.

A disposable SQLite job processed two _Nightfall_ records with the same
author and title. Only the novel had an ISBN. On main, both audit rows
said succeeded, both descriptions came from the novel, and both cover
generations advanced to one. With the new rule the short story was
skipped for conflicting edition evidence. Its description stayed blank
and its cover generation stayed at zero. The verified novel succeeded
with its description and cover.

```bash
go test -tags fts5 ./internal/services -run '^TestEnrichBookAndApply_UndatedAuthorCredits$' -count=1
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEdition|TestBulkEnrichmentEditionReview|TestApplyMergedToBook|TestEnrichmentJobService_EditionReview' -count=1
```

On six separate catalog scenarios, accepted wrong targets fell from two
to one. Four books remained eligible for automatic apply. The rule
deferred one correct ISBN-less match and preserved the verified ISBN
control. The original and expanded _Flowers for Algernon_ share the same
title and author, so sparse records of those versions still require
additional evidence to distinguish. The six-case comparison also shows
that restricting automatic writes to work fields would still select
both wrong targets.
[Holdout records and results](../docs/metadata-matching-evaluation.md#additional-author-credits-on-undated-records) ·
[Issue #237](https://github.com/Ambiguous-Interactive/lit-ledger/issues/237) ·
[Follow-up #255](https://github.com/Ambiguous-Interactive/lit-ledger/issues/255)

The full backend coverage run passed the repository ratchet. Metadata
statement coverage increased from 81.8% to 82.4%, and services increased
from 63.5% to 63.6%. Coverage blocks intersecting changed production lines
covered 54 of 59 statements. The existing job result and enrichment panel
suites passed all 43 frontend component tests.
