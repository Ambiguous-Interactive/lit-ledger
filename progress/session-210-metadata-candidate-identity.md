# Session 210 — Metadata candidate identity

Local main matched GitHub at `5147f59`. Its
[CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45239200663/job/137922431207)
passed, and there were no open pull requests to resume. The preceding
[dependency refresh](https://github.com/Ambiguous-Interactive/lit-ledger/pull/177)
was already merged. The session took the next curation workflow in
[the family-library tracker](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183).

## Before and after

Run the focused backend and picker checks from the repository root.

```bash
go test -tags fts5 ./internal/metadata -run 'TestDedupKey_MirrorsFrontend|TestMergeBestCandidate' -count=1
npm test --workspace web -- src/lib/__tests__/candidates.test.ts src/components/__tests__/EnrichmentPanel.candidate-picker.test.tsx
```

With the original code, both 雪国 by 川端康成 and 三体 by 刘慈欣 joined the
same `tk:|` group. The bulk test also reproduced an unrelated OCLC identifier
filling the winning record even though the ISBNs disagreed.

With the fix, the picker presents both books independently. Selecting 三体
switches the proposed page count from the first result's 120 to the selected
result's 360. Two hits with the same title and no author remain individually
selectable. The bulk merge excludes the unrelated OCLC identifier and records
the supplying candidate's confidence when compatible metadata fills a field.

Both runtimes read the same labeled fixtures. Unicode canonical normalization
makes composed and decomposed spellings comparable. Preserving script-specific
characters keeps identity evidence available after normalization. The [Unicode
normalization standard](https://www.unicode.org/reports/tr15/) and [ECMAScript
case conversion rules](https://tc39.es/ecma262/multipage/text-processing.html#sec-string.prototype.tolowercase)
informed the implementation.

[Issue 194](https://github.com/Ambiguous-Interactive/lit-ledger/issues/194)
tracks a held-out evaluation of false merges, missed matches, and review
volume before tuning confidence thresholds.

## Review and verification

Review found that stripping Latin accents still joined distinct Vietnamese
titles. The shared cases now distinguish `Ma` and `Má`, preserve numeral
and technical-symbol distinctions, and group canonically equivalent accents.
The picker and backend now use the same tie-break order. The checks also
cover placeholders, contradictory ISBN pairs, equivalent ISBN-10 and ISBN-13
edition evidence, and Open Library work-level results.

The [Open Library ISBN endpoint](https://openlibrary.org/dev/docs/api/books)
resolves an ISBN to an edition. An explicit conflicting response leaves the
lookup unverified. The [Library of Congress query parameter](https://www.loc.gov/apis/json-and-yaml/requests/parameters/#q)
performs a keyword search. The verification fixture put that keyword hit
ahead of Open Library in provider order. The original merger selected the
keyword hit. With the fix, the verified edition wins the tie and supplies
its 412-page result. The [International ISBN Agency](https://www.isbn-international.org/content/changes-united-states-isbn-prefixes)
explains why equivalent ISBN-10 evidence is only available in the 978 range.

The bulk service test used the normal SQLite-backed apply path at a floor of
zero for both merge policies. Before the guard, it wrote the keyword hit's
512-page count, bumped cover generation, and replaced the saved source. After
the guard, both policies leave the book and saved source intact. The job audit
records a skip, and the per-book picker still allows using the result
manually. A second test confirmed that a runner which fails to verify the
lookup cannot donate its ISBN or page count to a verified result.

An Open Library HTTP 200 with `{}` or `null` had previously supplied the
requested ISBN and a constructed cover URL. The provider fixture now returns
an error for empty responses and only infers the ISBN from the lookup route
when the body supplies a concrete edition key. Matching explicit ISBNs and
legitimate edition responses still verify.

The focused service and provider regressions passed with the race detector.

PR review added two identity cases. Both engines initially treated a
shared invalid ISBN as exact identity and grouped `#1` with `1`. After
the fix, they validate ISBN-10 and ISBN-13 checksums and retain leading
technical symbols in titles with other identity evidence. The shared
fixture also covers a valid ISBN-10 alongside an invalid ISBN-13 and
titles with symbols alone.

The final web suite passed 1,509 tests across 185 files. The final backend
coverage gate passed at 75.2% of statements.
