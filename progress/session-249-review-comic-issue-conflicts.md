# Session 249 · Review conflicting comic issue numbers

The GitHub connector confirmed main matched local `origin/main` at
`496d5edf5c2caa2191456ede94ddb398d4030703`. Its push workflow passed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46052203079/job/140687973818).
The open dependency PRs still failed CI. Web already uses TypeScript 7.0.2
through its native alias, with TypeScript 6.0.3 for web lint and root tools.
The web React and React DOM versions are 19.3.1. Neither dependency PR was
incorporated.
[Root group #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

DC lists the 2016 Batman issues #1 and #2 as separate releases by Tom King.
The regression uses their titles and publication dates and assigns a shared
ISBN in the test to simulate erroneous provider verification.
[Issue #246](https://github.com/Ambiguous-Interactive/lit-ledger/issues/246) ·
[DC issue #1](https://www.dc.com/comics/batman-2016/batman-1) ·
[DC issue #2](https://www.dc.com/comics/batman-2016/batman-2)

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEditionReview|TestBulkEnrichmentEditionReview|TestEnrichmentJobService_EditionReviewMarksSkipped' -count=1
```

Before the fix, the service test applied the provider description even when
the catalog and verified provider gave different issue numbers. The existing
edition-review outcome now leaves the book and cover generation untouched
and the job records Skipped. The controls still apply when equivalent
titles use different marker spacing or omit the marker.

The comparison uses the first explicit issue identifier in each title
after the same normalized series name. This avoids interpreting a bare
series year or a later subtitle number as the issue. It preserves dotted,
fractional, signed, and letter-suffixed identifiers. Fullwidth markers and
digits match their halfwidth forms. Matching marker spacing and meaningful language
symbols such as C# are covered by the existing service controls.
[DC series-year guidance](https://www.dc.com/blog/2026-01-21/how-to-start-reading-batman-comics) ·
[Marvel fall 2014 catalog](https://images.abovethetreeline.com/ea/TW/pdfs/CATALOGMARVEL-Sept-Dec2014.pdf) ·
[Marvel’s fractional issue listing](https://www.marvel.com/comics/collection/73550/hulk_the_dogs_of_war_trade_paperback)

A separate probe still applied a result for `Batman (2016) #2` to
`Batman #1` because only one title included the series year. The next
catalog evaluation should establish when series qualifiers can be
compared safely. [Follow-up #248](https://github.com/Ambiguous-Interactive/lit-ledger/issues/248)

The last review reproduced the half-issue glyph and spaced fractions
against a whole issue number. The user chose to track those spellings
separately. [Follow-up #249](https://github.com/Ambiguous-Interactive/lit-ledger/issues/249)

Metadata package statement coverage rose from 79.6% on main to 81.0%.
The combined focused run covered every statement in the changed edition
review decision and its issue parser.

CodeRabbit found that the early return for an unmarked title kept fullwidth
digits in its matching key. The added competing-ISBN test initially missed
the review for `Batman ＃１` and `Batman １`. Folding both title keys now
sends those distinct ISBN candidates to review.
[CodeRabbit finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/250#discussion_r4723162084)
