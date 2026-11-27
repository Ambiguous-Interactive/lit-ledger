# Session 250 · Fractional comic issues in bulk review

GitHub confirmed that [PR #250](https://github.com/Ambiguous-Interactive/lit-ledger/pull/250)
merged into main at `68843d03ba14100eb86c3a3d16bfd8ed8c5442fd` and that
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46062274346/job/140721027030).
The signed commit reproduced the exact Git object ID using the matching
local tree. The working branch starts at that commit.

Both dependency proposals failed their explicit CI gate. Root and web lint
still use TypeScript 6.0.3, and web and mobile builds use the 7.0.2 native
alias. Web uses React and React DOM 19.3.1. Neither proposal was incorporated.
[Root update #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

Marvel lists `Hulk (1999) #1/2` separately in its collection contents.
An indexed reading-order catalog records the same Wizard half issue as
`#½`. The spaced slash is a formatting control. The regression uses
a synthetic shared ISBN to test erroneous provider verification.
[Issue #249](https://github.com/Ambiguous-Interactive/lit-ledger/issues/249) ·
[Marvel's collection contents](https://www.marvel.com/comics/collection/73550/hulk_the_dogs_of_war_trade_paperback) ·
[Wizard issue and cover record](https://www.comics.org/issue/89775/) ·
[Reading-order catalog](https://marvelreading.com/index.php/title/hulk)

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEditionReview|TestBulkEnrichmentEditionReview|TestEnrichmentJobService_EditionReviewMarksSkipped' -count=1
```

Before the fix, the verified provider cases with `#½` or `#1 / 2` applied a
description to a book cataloged as `#1`. The same cases now return the
edition-review reason and preserve the catalog row and cover generation.
The existing job test confirms the reason is recorded under Skipped.
The controls keep equivalent fractional spellings eligible and exercise
slash subtitles and collection ranges.

Review reproduced two qualifier regressions in the first patch.
`#1 / 2nd Printing` now keeps the whole issue, as does
`#1 — ½ Price Variant`. Explicitly marked range endpoints treat
`#½A` and `#1/2A` consistently. The focused cases failed on the
first patch and passed after those corrections.
A second recheck confirmed that a bare glyph range endpoint before a
colon, comma, parenthesis, or period follows the same rule as a slash
endpoint. The range controls passed after the fix, including a case with
a narrow no-break space before the delimiter.

The cold review also reproduced lost issue evidence for a spaced fraction
with a letter suffix and for a Spanish printing qualifier. The controls
now distinguish `#1 / 2A` from `#1` and recognize it as `#½A`.
When a different ISBN accompanies a candidate whose explicit issue
differs, a shared normalized title key alone no longer creates a
competing-edition warning. Equivalent fraction spellings with competing
ISBNs still require review.
Dotted ordinal forms `2.ª` and `2.º` after a spaced slash also preserve
the whole issue. The controls distinguish a genuine fraction followed
by a period. [RAE orthography](https://www.rae.es/diccionario-estudiante/docs/ortografia.pdf)

A final independent probe showed that `Hulk #½–#2A` could still be mistaken
for a standalone half issue. An explicit second number sign now uses
the same issue grammar as the standalone parser. Three focused cases
failed before the fix and passed afterward, including suffixed whole
and signed fractional endpoints. The bare decimal range and printing
qualifier controls also passed.
