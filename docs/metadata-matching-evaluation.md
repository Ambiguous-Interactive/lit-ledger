# Metadata matching evaluation

Keep the default bulk confidence floor at **0.85**. Raising it to 0.92
deferred 11 more cases on the fixed holdout and still admitted incorrect
targets. Grouping equivalent ISBN-10 and ISBN-13 identifiers recovered
two missed picker matches and is now used by the picker.

## Run the evaluation

Run from the repository root with the Go toolchain from `go.mod`, Node 22
or newer, the workspace dependencies, and Playwright Chromium installed.

```bash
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
