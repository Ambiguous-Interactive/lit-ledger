# Session 310 · Review ambiguous covers before bulk enrichment writes them

[Issue #337](https://github.com/Ambiguous-Interactive/lit-ledger/issues/337)
tracks incorrect automatic cover writes when the catalog identifies a book
by title and author. The production SQLite replay on `dced308` wrote a
different work's cover in two labeled cases. It wrote 11 covers across
30 records, sending 15 records to review.

The candidate routes an automatic cover write to existing edition review
when comparable title and author results disagree on the cover or provide
incompatible edition evidence for it. A verified catalog ISBN or agreement
on an edition ISBN can establish the cover's edition. The review uses the
bulk job's existing skipped outcome so librarians can select the result on
the book. Review occurs before catalog writes and cover-generation updates.

## Production replay

The [fixed 30-pair holdout](../testdata/metadata-matching-evaluation.json)
ran through `EnrichBookAndApply` with default blank-wins and the 0.85 floor,
first with catalog dates omitted and then with the intended dates retained
when supplied. The two affected cases were `same-label-different-works`
and `different-works-with-one-isbn`. Both catalog projections produced
the same results.

| Policy    | Records routed to review | Catalog records updated | Covers written | Wrong covers written |
| --------- | -----------------------: | ----------------------: | -------------: | -------------------: |
| Main      |                    15/30 |                   12/30 |          11/30 |                 2/11 |
| Candidate |                    17/30 |                   10/30 |           9/30 |                  0/9 |

The two wrong writes became edition reviews. The other nine covers were
saved in both runs. These counts describe a synthetic holdout.

## Separate edition projections and regression tests

The separate projections use Daniel Keyes's short-story and novel
distinction and the Penguin Classics edition of Jane Austen's book.
Provider cover URLs in these projections are fixture values.
[Keyes's account](https://danielkeyesauthor.com/faq.html) ·
[Penguin Classics edition](https://www.penguinrandomhouse.com/books/286387/pride-and-prejudice-by-jane-austen-edited-with-an-introduction-and-notes-by-vivien-jones-original-penguin-classics-introduction-by-tony-tanner-cover-by-coralie-bickford-smith/9780141439518/)

The short-story record in the separate sample routed the novel cover to
review. One projection of the same Penguin edition also routed to review
because both records omitted the ISBN and provided distinct cover URLs.
Five other Penguin projections kept their cover writes, including a
verified catalog lookup, agreement on an ISBN, and agreement on the cover
URL. The two projected titles are regression probes for the policy
boundary.

The service tests also reproduced cover-review differences for accented
titles and author names, reordered coauthors, equivalent HTTP cover URLs,
credential-bearing rival URLs, and writes that route to the cover already
stored on the book. All cases passed after the fixes. Repeating the
30-pair replay on the final code produced the counts above.

```bash
go test -tags fts5 ./internal/services -run '^TestBulkCoverReview$' -count=1
go test -race -tags fts5 -count=1 ./internal/metadata ./internal/services \
  -run '^Test(BulkCoverReview|BulkEditionReview|ApplyMergedToBook|EnrichBookAndApply)'
```

The repository's one-PR session limit keeps this candidate local after
[#335](https://github.com/Ambiguous-Interactive/lit-ledger/pull/335). Hosted
CI and review volume on live provider responses remain pending.
