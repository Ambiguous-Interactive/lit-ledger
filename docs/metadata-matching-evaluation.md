# Metadata matching evaluation

Keep the default bulk confidence floor at **0.85**. Raising it to 0.92
deferred 11 more cases on the fixed holdout and still admitted incorrect
targets. Grouping equivalent ISBN-10 and ISBN-13 identifiers recovered
two missed picker matches and is now used by the picker.

## Run the evaluation

Run from the repository root with the Go toolchain from `go.mod` and Node.js
26, as in CI. Install the workspace dependencies and the Chromium version used
by the web workspace before generating the report.

```bash
npm ci --workspaces --include-workspace-root
npm exec --workspace web -- playwright install chromium
node scripts/evaluate-metadata-matching.mjs > /tmp/metadata-matching-evaluation.json
```

The JSON includes the calibration summary, holdout strata, per-case
decisions, and exact browser and server keys. The recorded run used Go
1.27.4, Go Unicode and normalization tables version 17.0.0, and Chromium
159.0.8154.6. Repeated runs on those runtimes produced identical output.

The tables below record the policy comparison at
[`b644c03`](https://github.com/Ambiguous-Interactive/lit-ledger/commit/b644c0392102ca746c8aaaf35b29d7215ab2ae74).
Run the command from a checkout of that revision to reproduce the separate
picker columns. With canonical grouping enabled, the live picker produces
the canonical column and the two bulk columns retain their recorded counts.

## Sample and method

[The fixture](../testdata/metadata-matching-evaluation.json) contains four
separate calibration pairs and 30 fixed holdout pairs. Records are synthetic,
with fields matching the normalized output of the Google Books, Open Library,
and Library of Congress adapters. Each pair names its scripts and labels whether the records
describe the same work and the same edition. Translations can share a work
while belonging to different editions. The first record is the intended
catalog target. The sample deliberately stresses collisions, missing hints,
and script boundaries, so the measured rates describe this sample.

The server harness calls the production scorer and enrichment merger.
Provider stubs return the recorded fields without a network call. Neutral
source-specific fields reveal which candidate contributed work-level or
edition-level metadata without changing identity or scoring. The browser
runs the production picker functions on the same results. The evaluation
compares two independent policy changes.

- **Canonical picker** converts a valid, noncontradictory ISBN-10 picker key
  to its equivalent ISBN-13 key. Work summaries keep their existing rules.
- **Bulk 0.92** raises the bulk floor for the evaluation and retains the
  production ISBN verification requirement and merge rules.

A picker match means the two records share one card. A bulk work match means
the eligible result drew fields from both records. A bulk edition match
requires edition markers from both records. A picker review count means
the alternative is shown when the picker opens. A bulk review count means
the floor or ISBN verification skips automatic application. Bulk records
skips in its job audit, where librarians can find cases for individual
review. Under the default blank-wins policy an eligible result can leave
every stored field intact.

## Fixed holdout results

False merges use the number of distinct pairs as the denominator. Missed
matches use the number of true pairs. Review uses all pairs.

| Policy           | False work merges | Missed work matches | False edition merges | Missed edition matches | Review |
| ---------------- | :---------------: | :-----------------: | :------------------: | :--------------------: | :----: |
| Current picker   |       1/13        |        10/17        |         2/17         |          7/13          | 22/30  |
| Canonical picker |       1/13        |        8/17         |         2/17         |          5/13          | 20/30  |
| Current bulk     |       1/13        |        9/17         |         0/17         |          9/13          | 12/30  |
| Bulk 0.92        |       0/13        |        13/17        |         0/17         |          9/13          | 23/30  |

Among eligible bulk cases, 4/18 used a wrong work and 5/18 used a wrong
edition under the current floor. The higher floor retained 1/7 wrong work
and 2/7 wrong edition cases. These counts include a wrong top candidate as
well as unsafe contributions by the second candidate. The higher floor
also skipped all 18 ISBN-less pairs.

Each cell below lists **false work / missed work / false edition / missed
edition / review** in that order, written as counts over their respective
denominators. A zero denominator means the stratum has no such labels.
ISBN strata count records with an ISBN claim, including unverified claims.

| Stratum         | Current picker                 | Canonical picker               | Current bulk                  | Bulk 0.92                      |
| --------------- | ------------------------------ | ------------------------------ | ----------------------------- | ------------------------------ |
| Latin           | 1/8 · 6/9 · 2/11 · 4/6 · 13/17 | 1/8 · 5/9 · 2/11 · 3/6 · 12/17 | 1/8 · 6/9 · 0/11 · 4/6 · 5/17 | 0/8 · 7/9 · 0/11 · 4/6 · 12/17 |
| Mixed           | 0/0 · 2/2 · 0/1 · 1/1 · 2/2    | 0/0 · 2/2 · 0/1 · 1/1 · 2/2    | 0/0 · 2/2 · 0/1 · 1/1 · 1/2   | 0/0 · 2/2 · 0/1 · 1/1 · 2/2    |
| CJK             | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    | 0/1 · 0/1 · 0/1 · 1/1 · 1/2   | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    |
| Cyrillic        | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    | 0/1 · 0/1 · 0/1 · 0/1 · 1/2   | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    |
| Arabic          | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    | 0/1 · 1/1 · 0/1 · 1/1 · 2/2   | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    |
| Greek           | 0/0 · 0/1 · 0/0 · 0/1 · 0/1    | 0/0 · 0/1 · 0/0 · 0/1 · 0/1    | 0/0 · 0/1 · 0/0 · 1/1 · 0/1   | 0/0 · 1/1 · 0/0 · 1/1 · 1/1    |
| Devanagari      | 0/0 · 0/1 · 0/0 · 0/1 · 0/1    | 0/0 · 0/1 · 0/0 · 0/1 · 0/1    | 0/0 · 0/1 · 0/0 · 0/1 · 0/1   | 0/0 · 0/1 · 0/0 · 0/1 · 0/1    |
| Hebrew          | 0/1 · 0/0 · 0/1 · 0/0 · 1/1    | 0/1 · 0/0 · 0/1 · 0/0 · 1/1    | 0/1 · 0/0 · 0/1 · 0/0 · 1/1   | 0/1 · 0/0 · 0/1 · 0/0 · 1/1    |
| Todhri          | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    | 0/1 · 0/1 · 0/1 · 0/1 · 1/2    | 0/1 · 0/1 · 0/1 · 1/1 · 1/2   | 0/1 · 1/1 · 0/1 · 1/1 · 2/2    |
| No ISBN claims  | 1/9 · 4/9 · 2/10 · 4/8 · 12/18 | 1/9 · 4/9 · 2/10 · 4/8 · 12/18 | 1/9 · 5/9 · 0/10 · 8/8 · 9/18 | 0/9 · 9/9 · 0/10 · 8/8 · 18/18 |
| One ISBN claim  | 0/3 · 4/4 · 0/6 · 1/1 · 7/7    | 0/3 · 4/4 · 0/6 · 1/1 · 7/7    | 0/3 · 4/4 · 0/6 · 1/1 · 3/7   | 0/3 · 4/4 · 0/6 · 1/1 · 4/7    |
| Two ISBN claims | 0/1 · 2/4 · 0/1 · 2/4 · 3/5    | 0/1 · 0/4 · 0/1 · 0/4 · 1/5    | 0/1 · 0/4 · 0/1 · 0/4 · 0/5   | 0/1 · 0/4 · 0/1 · 0/4 · 1/5    |

## Disagreements

- **Equivalent ISBN formats.** The original picker separated the Latin and
  Cyrillic records with equivalent ISBNs. Both probes request an ISBN-10.
  Google Books returns the equivalent ISBN-13 and Open Library returns the
  requested ISBN-10 on an edition. The merger accepts compatible edition
  fields in both cases. The canonical picker shows one card for each pair.
  [Implementation #214](https://github.com/Ambiguous-Interactive/lit-ledger/issues/214)
- **Edition hints.** Different date precision and a missing publisher split
  same-edition pairs in both paths. An ISBN-less pair with identical weak
  labels illustrates the opposite risk. The picker combines it, while
  bulk accepts work fields and keeps edition fields distinct. A verified
  ISBN can win over an unverified Library of Congress ISBN-search hit.
  Open Library work-search summaries keep their existing restriction on
  edition fields. Contradictory or unverified ISBNs provide no edition evidence.
- **Titles with symbols.** The picker keeps C++ and C# apart. The scorer can
  still tie the candidates at 0.90, and the winning provider can supply the
  wrong title. Raising the floor leaves a different high-scoring wrong
  target when the wrong record supplies an ISBN and a cover. This sample
  supports collecting more labeled real responses before tuning the gate.
  [Follow-up #215](https://github.com/Ambiguous-Interactive/lit-ledger/issues/215)
- **Unicode.** The original exact keys matched across both runtimes on 28/30 holdout
  pairs, including U+105C0 in the Todhri cases. On the two 65-mark cases,
  Go's final NFC rendering inserted two U+034F markers per key. Chromium's
  keys matched after removing those markers. Both runtimes grouped the
  equivalent pair and separated the distinct pair. Go and Chromium now
  use canonically decomposed candidate keys and agree on all 30 of the
  same holdout pairs. The 30 picker and bulk decisions stayed the same
  after the Unicode change. The shared identity fixture also checks that
  a mark reorders across a stream-safe boundary and that a different
  mark still distinguishes the titles.
  [Implementation #213](https://github.com/Ambiguous-Interactive/lit-ledger/issues/213)

## Edition review on real records

Run the seven labeled provider-record scenarios through the production scorer,
merger, and review rule with the same 0.85 floor.

```bash
go test ./internal/metadata -run '^TestBulkEditionReviewProviderHoldout$' -count=1 -v
```

The fixture transcribes matching fields from Google Books, Open Library,
and the Library of Congress. Each case controls which recorded candidates
appear in the list. The rates describe the selected holdout cases.

| At the 0.85 floor                      | Current | With edition review |
| -------------------------------------- | ------: | ------------------: |
| Sent to manual review out of all cases |     0/7 |                 5/7 |
| Wrong work among accepted cases        |     1/7 |                 0/2 |
| Wrong edition among accepted cases     |     4/7 |                 0/2 |
| Correct ISBN-less matches deferred     |     0/2 |                 1/2 |
| Correct verified-ISBN matches deferred |     0/1 |                 0/1 |

Review catches a C# suggestion for C++, a 2002 reprint for a 1917
catalog record, and two results for the same title and author with
different ISBNs. It also catches the two different publication years
when the providers return both books and the catalog date is blank.
The job marks the book Skipped and provides a review reason. Open the book
and choose Enrich to fetch the matches for manual review. A provider that
verifies the catalog ISBN can disambiguate an edition when years disagree.
Catalog entries without an ISBN can go to review for an adjacent-year
difference even when the books are the same edition.
[C++ in Open Library](https://openlibrary.org/books/OL489331M) ·
[C# in Google Books](https://books.google.com/books?id=WKhVAAAAMAAJ) ·
[1917 Pride and Prejudice](https://www.loc.gov/item/18001222/) ·
[2002 Penguin record](https://books.google.com/books?id=obMP1xBBhh8C) ·
[2003 Collector's Library record](https://books.google.com/books?id=mYmMtKx_nwUC) ·
[Penguin record in Open Library](https://openlibrary.org/books/OL37076991M)

## Reused ISBNs and indistinguishable editions

Open Library returned the 1974 Jaffe edition in a live lookup of ISBN
`0815199120`, also listed on the 1972 Lalli edition. The production enricher
marked the lookup verified at confidence 1.00. Title, date, and page count
distinguish these two editions. The Library of Congress found 22 titles
with this ISBN in its catalog analysis.
[Lalli edition](https://openlibrary.org/books/OL5448407M) ·
[Jaffe edition](https://openlibrary.org/books/OL4282460M) ·
[Library of Congress analysis](https://www.loc.gov/ead/flbra/full_report/flbraReport_2014.pdf)

An eight-case holdout uses published catalog records and supplies a fixed
provider response for each scenario. Catalog dates are withheld in three
cases to simulate incomplete records. The separate synthetic evaluation
still exercises records with deliberately identical work evidence.

| Policy                                                                   | Auto-applies | Wrong works accepted | Wrong edition fields eligible | Correct ISBN-less matches deferred | Correct verified ISBNs deferred |
| ------------------------------------------------------------------------ | -----------: | -------------------: | ----------------------------: | ---------------------------------: | ------------------------------: |
| Previous edition review                                                  |            7 |                    3 |                             3 |                                  0 |                               0 |
| Require a verified ISBN with an exact normalized title                   |            1 |                    0 |                             0 |                                  2 |                               1 |
| Same requirement for edition fields, allow work fields without an ISBN   |            4 |                    1 |                             0 |                                  0 |                               1 |
| Require years at least two apart to corroborate a catalog title conflict |            6 |                    2 |                             2 |                                  0 |                               0 |
| Review catalog title conflicts with or without dates                     |            5 |                    1 |                             1 |                                  0 |                               0 |
| Also review books with neither an ISBN nor a publication year            |            3 |                    0 |                             0 |                                  1 |                               0 |

Bulk apply sends a verified ISBN to review when non-prefix provider and
catalog titles have low overlap, even with missing or matching publication
years. Non-prefix titles use normalized tokens and a similarity cutoff of
0.2. A translated or alternate title with low overlap can also require
manual review. When one normalized title extends the other, the extension
still needs publication years at least two apart to trigger catalog review.
A colon or comma can identify a subtitle. Provider titles for the same
verified ISBN still need to agree with the merged result. The Lalli and
Jaffe titles measured 0.056. The rule preserves the verified _Frankenstein_
edition with a longer catalog title and the verified _Kindred_ edition with
adjacent years. The short fiction and novel _Nightfall_ share a title and
first author, so work-only application still selects the wrong work with
sparse data. A blanket sparse-record rule would defer a correct _Kindred_
match as well. The eight cases do not establish catalog-wide review rates or
a general rule for sparse records.
[Nightfall short fiction publication](https://www.penguinrandomhouse.ca/books/203444/foundation-foundation-and-empire-second-foundation-by-isaac-asimov-introduction-by-michael-dirda/9780307593962/excerpt) ·
[Nightfall novel](https://books.google.com/books?id=A6F8AAAACAAJ) ·
[Kindred at Beacon Press](https://www.beacon.org/Kindred-P489.aspx) ·
[Kindred in Open Library](https://openlibrary.org/books/OL3691635M) ·
[Frankenstein in Arcadia University's catalog](https://koha.arcadia.edu/cgi-bin/koha/opac-detail.pl?biblionumber=342002) ·
[Frankenstein in Open Library](https://openlibrary.org/books/OL3701481M/Frankenstein) ·
[#237](https://github.com/Ambiguous-Interactive/lit-ledger/issues/237)

The test prints and checks the six rows above. It replays recorded decisions
for the first four rows and runs the edition rule without author credits for
the last two.

```bash
go test ./internal/metadata -run '^TestBulkEditionReviewAmbiguousWorkHoldout$' -count=1 -v
```

### Additional author credits on undated records

The short story and later novel _Nightfall_ share a title and first author.
Robert Silverberg is credited on the novel. The same pattern appears in
_The Ugly Little Boy_. The works can also be distinguished by date and
length when the catalog retains those fields. For _Flowers for Algernon_,
Daniel Keyes wrote both versions under the same title. A title search on an
undated record can return the novel for the short story with no conflict
in the author credits.
[Nightfall catalog record](https://discover.bklynlibrary.org/item?b=11651477) ·
[The Ugly Little Boy original bibliography](https://www.asimovonline.com/oldsite/sf_fantasy_story_list.html#The_Ugly_Little_Boy) ·
[The Ugly Little Boy novel record](https://books.google.com/books/about/The_Ugly_Little_Boy.html?id=EatOPgAACAAJ) ·
[Daniel Keyes on both versions](https://danielkeyesauthor.com/faq.html) ·
[Flowers for Algernon novel record](https://books.google.com/books/about/Flowers_for_Algernon.html?id=0kxQNdebNBoC)

The six-scenario holdout uses titles outside the original eight-case
evaluation. It replays public bibliographic fields through the scorer and
merger with one candidate per scenario. Catalog projections omit dates and
usually omit ISBNs. The three _Talisman_ cases vary the catalog's author
credits and ISBN while keeping the Scribner edition fixed. The _Flowers for
Algernon_ pair has identical input and opposite expected identities.
The earlier synthetic probes remain in the separate matching fixture.
[The Talisman publisher record](https://www.simonandschuster.com/books/The-Talisman/Stephen-King/9781501192272)

| Policy                                   | Eligible targets | Wrong targets accepted | Wrong edition fields eligible | Correct ISBN-less matches deferred | Correct verified ISBNs deferred |
| ---------------------------------------- | ---------------: | ---------------------: | ----------------------------: | ---------------------------------: | ------------------------------: |
| Previous bulk policy                     |                6 |                      2 |                             2 |                                  0 |                               0 |
| Work fields only without a verified ISBN |                6 |                      2 |                             0 |                                  0 |                               0 |
| Require a verified ISBN                  |                1 |                      0 |                             0 |                                  3 |                               0 |
| Review an additional author credit       |                4 |                      1 |                             1 |                                  1 |                               0 |

Bulk apply reviews a catalog book with a blank publication date and one
author when an exact normalized title match with an ISBN credits that
author and adds someone else. A provider that verifies the catalog ISBN can still confirm
that book. A sparse record of a real collaboration can also be sent to
review, as in the one-credit _Talisman_ scenario. The work-only policy
would still accept both wrong targets. In these scenarios the title already
matches, and bulk apply does not write the merger's other work-level
fields. The work-only comparison therefore models eligibility, while the
description, date, page count and cover would be excluded. Extra author credits
offer no signal when every credited author matches, as in the _Flowers for
Algernon_ pair. These counts describe the six scenarios.
[Follow-up #255](https://github.com/Ambiguous-Interactive/lit-ledger/issues/255)

```bash
go test ./internal/metadata -run '^TestBulkEditionReviewAuthorCreditHoldout$' -count=1 -v
```

### Identical titles and author credits

Two catalog pairs share a title and all credited authors. _Flowers for
Algernon_ appeared as short fiction in 1959 and as a novel in 1966.
_Ender's Game_ appeared in _Analog_ in 1977 and as a novel in 1985.
The replay supplies a single recorded novel edition for each title.
The editions are the 2004 Harcourt reprint and the 1991 Tor edition,
respectively. _Kindred_ is an unrelated sparse control.
[Daniel Keyes on both versions](https://danielkeyesauthor.com/faq.html) ·
[Harcourt reprint](https://books.google.com/books/about/Flowers_for_Algernon.html?id=0kxQNdebNBoC) ·
[Analog's publication record](https://www.thehugoawards.org/hugo-history/1978-hugo-awards/) ·
[Orson Scott Card's account and the Tor edition](https://us.macmillan.com/books/9780312932084/endersgame/) ·
[Kindred at Beacon Press](https://www.beacon.org/Kindred-P489.aspx)

The 13 scenarios project those bibliographic records into catalog fields
and replay the candidate fields through a fixture provider. The labels
track the intended text, short fiction or novel. Edition-level fields can
still differ between printings of the same novel. For each pair, the sparse projections contain
the same title and author, with blank dates and ISBNs. The candidate scores
1.00 for both, while only the novel is a correct target. Retaining the
short work's publication year triggers review through the existing date
conflict check. A correct ISBN-less novel also goes to review when the
catalog has the original novel year and the candidate is a later printing.
The same supplied date leaves the verified ISBN control eligible.

| Policy                                             | Automatic matches eligible | Wrong targets eligible | Correct ISBN-less matches deferred | Verified ISBN matches retained |
| -------------------------------------------------- | -------------------------: | ---------------------: | ---------------------------------: | -----------------------------: |
| Omit catalog dates                                 |                      13/13 |                    4/4 |                                0/7 |                            2/2 |
| Retain catalog dates                               |                       9/13 |                    2/4 |                                2/7 |                            2/2 |
| Also review sparse titles with known collisions    |                       5/13 |                    0/4 |                                4/7 |                            2/2 |
| Also review all records with neither date nor ISBN |                       4/13 |                    0/4 |                                5/7 |                            2/2 |

The known-collision comparison assumes a curated list containing the two
pairs. Applying it in production would require evidence that the list covers
the library's actual collisions. Reviewing all sparse records protects the
same four wrong targets in this sample and adds an unnecessary review for
_Kindred_. Both approaches need a librarian to check the source file or
catalog entry and skip the candidate if its identity cannot be confirmed.
Use **Enrich** on the book to inspect candidates before applying fields.
The scenario counts measure eligibility under fixed responses. They cannot
estimate catalog-wide review volume or provider recall.

```bash
go test ./internal/metadata -run '^TestBulkEditionReviewShortFictionHoldout$' -count=1 -v
```

#### What imports retain

- **Publication date**. Calibre maps `books.pubdate` to the catalog date.
  CSV and LibraryThing can carry an explicitly supplied date. Bulk apply
  compares catalog and candidate years. The first publication year and the
  printing year can differ on a correct match.
- **ISBN and other identifiers**. CSV with a mapped ISBN and LibraryThing
  imports retain ISBN identifiers for enrichment. Calibre reads ISBNs for
  its dedupe lookup. The Calibre probe found an empty identifier list on
  each imported book, leaving enrichment without the source ISBN.
  Enrichment queries use only ISBNs from the identifier list.
- **Source IDs, UUIDs, format, and hashes**. Calibre retains source IDs
  and UUIDs in mappings and tracks format and file identity in editions
  and digital files. Both versions can be EPUB. Source IDs distinguish
  local records and hashes distinguish byte versions. The replayed
  provider records offer no corresponding ID or hash to join against.
- **Page count**. Mapped CSV and LibraryThing rows can carry page counts.
  The Calibre import left the catalog count at zero even when the source
  fixture supplied a custom page-count value. Bulk review ignores page
  counts. Print length, estimated ebook length, and the length of a
  containing issue measure different things.
- **Embedded EPUB metadata**. Staged EPUB validation extracts title and
  creator for review and computes file identity. The metadata it extracts
  omits the embedded ISBN and edition date.

These paths were checked against the [Calibre mapper](../internal/calibre/mapper.go),
[Calibre sync](../internal/services/calibre_sync_service.go),
[CSV and LibraryThing import](../internal/services/import_service.go),
[staged EPUB inspection](../internal/services/upload_epub.go), and the
[enrichment inputs](../internal/services/enrichment_service.go).
Calibre's own tools support publication dates and identifiers and document
that metadata availability varies by file format.
[Calibre metadata manual](https://manual.calibre-ebook.com/generated/en/ebook-meta.html)

A disposable sync used the repository's minimal Calibre SQLite schema. For
each title it seeded source ID 2 with the novel edition's date, ISBN, an
EPUB format row, a UUID, and a custom page count column. It repeated the
sync in a fresh catalog after adding the short version at source ID 1,
with its own date, UUID, and EPUB format row. In both single-record runs,
the imported book retained the novel date and edition external ID 2,
with zero pages and no catalog ISBN. In both paired runs, the two source
mappings pointed to one catalog book with one EPUB edition. The catalog
date and edition external ID came from source ID 1. The probe exercised
catalog metadata and format rows using a disposable library, with no
ebook content files. The findings are tracked in
[Calibre source ISBN retention #258](https://github.com/Ambiguous-Interactive/lit-ledger/issues/258)
and [Calibre same-title import separation #257](https://github.com/Ambiguous-Interactive/lit-ledger/issues/257).
