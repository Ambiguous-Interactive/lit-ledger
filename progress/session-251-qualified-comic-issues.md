# Session 251 · Comic series qualifiers in bulk review

The working branch starts at `5628a233b5cea6069adcdf351127d73bad6d346f`.
The GitHub connector confirmed it was the tip of main and that
[CI Success passed on it](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46068534814/job/140741261366).
The only open pull requests were dependency updates. Both had failed
CI Success. The current web and mobile builds already use the TypeScript
7.0.2 native alias. Root tools and web lint use 6.0.3. Web uses React
and React DOM 19.3.1 and mobile uses 19.3.0.
[Root update #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web update #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

For [#248](https://github.com/Ambiguous-Interactive/lit-ledger/issues/248),
DC's catalog separates the title and series fields for its 2016 Batman
issues. DC's digital edition includes the series start year followed by a
dash in the title. Grand Comics Database uses a parenthesized series
year with an optional publisher label. Marvel lists separate 2015 and 2018 issues of The Amazing Spider-Man with the same
issue number. The Key Collector catalog labels its 2016 Batman records as
volume 3. DC also uses volume labels for collected editions, so the rule
requires a marked single issue before considering either qualifier.
The tests combine these catalog labels with a synthetic shared ISBN to
simulate an incorrect provider verification.
[DC issue #1](https://www.dc.com/comics/batman-2016/batman-1) ·
[DC issue #2](https://www.dc.com/comics/batman-2016/batman-2) ·
[DC digital issue #2](https://www.dcuniverseinfinite.com/comics/book/batman-2016-2/c7f6c7c3-4bf9-4b63-8353-a83793836d77) ·
[DC series directory](https://www.dcuniverseinfinite.com/collections/wts-batman-comicseries) ·
[Grand Comics Database series entry](https://www.comics.org/series/103016/) ·
[DC reading guide](https://www.dc.com/blog/2026-01-21/how-to-start-reading-batman-comics) ·
[Marvel's Spider-Man reading list](https://share.marvel.com/comics/discover/1130/start-here-spider-man) ·
[Key Collector's Batman catalog](https://www.keycollectorcomics.com/series/batman-3%2C5723/?isVariant=true&showNonKeys=true) ·
[DC's Batman volume 3 collection](https://www.dc.com/graphic-novels/batman-2016/batman-vol-3-i-am-bane)

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run '^(TestBulkEditionReviewComicIssue|TestBulkEnrichmentEditionReview)$' -count=1
```

On the two wrong-edition cases that went through bulk apply, both
previously wrote the provider description. Both now return the review
reason before catalog or cover writes. The correct match in the same
series with different issue and qualifier formatting applied in both
runs. The focused title cases also exercise volume variants, bare title
numbers, subtitles, and collections. A year and a volume number can be
different labels for one run. The rule compares explicit years with
years and explicit volume numbers with volume numbers.

The first review reproduced missed conflicts for compact volume labels and
titles with both a year and a volume. A second review found the DC digital
edition spelling, the Grand Comics Database spelling, and a regression for
comma-separated issue lists. Regression tests now exercise those formats,
both year/volume orders, and collection endpoints with letter suffixes.
The start year identifies the run for both open and closed year spans.

The next recheck reproduced a wrong apply when a title ended with a
`#1 New York Times Bestseller` badge. It also reproduced false skips for
ampersand and slash issue lists. The final list boundary keeps the first
issue when the following hash belongs to a prose badge. Ampersand, slash,
and compound lists with marked endpoints retain collection handling.
The service regression checks that the badge case returns the review
reason and preserves the book and cover generation.

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEditionReview|TestBulkEnrichmentEditionReview|TestEnrichmentJobService_EditionReviewMarksSkipped' -count=1
```

The last review checked lists joined by “and” or a plus sign, and lists
followed by a terminal “Collected Edition” label. The controls include
prose that begins with the same words and a ranked badge after “and”.
DC's collection catalog uses a conjunction between marked issues.
[DC collection listing](https://www.dc.com/graphic-novels/superman-last-stand-of-new-krypton-2010/superman-last-stand-of-new-krypton-vol-1)

The first hosted Windows frontend run failed because an edit-mode
BookForm test read an empty cover input before React populated it from
the book response. Two tests checked the value as soon as the input
appeared. They now wait for the saved path before continuing. The focused
BookForm suite passed all 16 tests. [First Windows run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46079141751/job/140773780355)

```bash
npm run test --workspace web -- src/pages/__tests__/BookForm.fields.test.tsx
```
