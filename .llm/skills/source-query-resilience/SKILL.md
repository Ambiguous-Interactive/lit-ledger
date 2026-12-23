---
name: "source-query-resilience"
description: "Every title-search provider must run the querynorm.Variants cascade and return ranked []Candidate so decorated titles still match"
metadata:
  trigger: "querynorm, Variants, SearchByTitle, decorated title, candidate ranking, ScoreCandidate, MaxCandidates, narnia bug, no results found, title cascade, source query, provider top-K"
  category: "feature"
---

**Trigger**: When touching any `internal/metadata/<source>.go` file's
`SearchByTitle` method, when adding a new title-search provider, or when
designing the candidate-picker UI on top of `SourceResult.Candidates`.

**Audience**: Any contributor — human or LLM — implementing or modifying a `metadata.Provider`
whose `SearchByTitle` calls a third-party API (Google Books, Open Library, Library of Congress,
future Hardcover / Goodreads / TasteDive, …).

---

## The Invariant

Every `Provider.SearchByTitle` implementation MUST simultaneously satisfy
ALL of the following. A method that breaks any of them is one
decorated-title query away from "no results found":

1. **Use `querynorm.Variants(title, author)`**. Hand-rolled query
   normalization is forbidden. Variants returns the ordered cascade
   (`original`, `stripped-decoration`, `stripped-subtitle`, `no-author`);
   calling it once and iterating is the contract.
2. **Return `[]metadata.Candidate` ranked by `ScoreCandidate`**: after accumulating hits from
   the variant cascade, score each candidate against the _original_ (decorated) title/author,
   sort by confidence descending with stable tie-break on insertion order, and cap at
   `metadata.MaxCandidates` (5).
3. **Stop the cascade at the first variant that yields hits**. Continuing into later variants —
   especially the `no-author` fallback — dilutes the candidate set with weaker matches. The
   variants are ordered most-precise-first; trust the order.
4. **On a full miss, return an error listing every variant attempted**. The
   error message is the only diagnostic the caller has when an enrichment
   turns up empty. The convention is
   `<source>: no results for %q (tried: original, stripped-decoration, …)`.
5. **No `regexp.Compile` per request**. Decoration patterns live in
   `querynorm`'s package-level `init()`. Re-compiling per query burns CPU
   and serialises across goroutines unnecessarily.
6. **Each `Candidate.Reason` records the variant label that produced it**;
   the candidate-picker UI uses this for the "matched on
   stripped-decoration" tooltip.
7. **`SourceResult.Metadata` mirrors `Candidates[0]`**. The enricher
   handles this — providers do not need to set both fields, but they MUST
   NOT set `Metadata` to a value that disagrees with `Candidates[0].Metadata`.

## Why

`"The Horse and His Boy (The Chronicles of Narnia, No. 5)"` is the
canonical bug. Both Google Books and Open Library refuse a verbatim search
with the trailing `(The Chronicles of Narnia, No. 5)` parenthetical — their
`intitle:"..."` operator matches the entire string, decoration and all. The
variant cascade strips the decoration and tries again; the second attempt
succeeds. Without the cascade, the per-source merge layer has nothing to
merge and the user sees "no results found" for every Narnia book in their
library.

Top-K with confidence scoring is the second half of the fix: the
candidate-picker UI uses confidence to choose a sensible default, but also
surfaces the alternatives so a user can correct an obvious mismatch ("you
matched my Narnia book to a Pratchett cover") before the per-field selector
runs.

---

## False-Positive Cases the Decoration Regex Must NOT Strip

The `querynorm.StripDecoration` rules are intentionally narrow: they must
NOT collapse a legitimate parenthetical that happens to contain a
series-keyword as a non-decoration word. The table lists the canonical
false-positive shapes; the corresponding test rows in
`internal/metadata/querynorm/querynorm_test.go::TestStripDecoration` keep
them honest. Adding a new keyword to `innerDecorationPatterns` without
updating these tests is the documented path to a recall regression.

| Input                                    | Reason it must survive                                       | Test row                                  |
| ---------------------------------------- | ------------------------------------------------------------ | ----------------------------------------- |
| `Title (no decoration here)`             | Bare `no` without an adjacent digit is just an English word. | `no_decoration_with_no_token_inside_text` |
| `Foo (the cat is no good)`               | Same: `no` without a number is not a series token.           | `the_cat_is_no_good`                      |
| `Some Title (a book by author)`          | `book` without an adjacent digit is just an English word.    | `a_book_by_author_no_digit`               |
| `How to Read a Book (A Classic Guide)`   | No series-vocabulary, no digit-keyword: keep verbatim.       | `how_to_read_a_book_classic_guide`        |
| `Pride and Prejudice (Penguin Classics)` | Imprint name (Penguin Classics) is not a series tag.         | `penguin_classics_no_match`               |

These cases pair 1:1 with the per-keyword positive rows (`kw_series`,
`kw_book_with_number`, etc.) earlier in the same test table — every keyword
has both a "must strip with digit" positive and at least one "must NOT
strip without digit" negative.

## Enforcement Layers

| Layer                                                                            | What it catches                                                                                                 | Runner                                      |
| -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| Go AST contract `internal/metadata/title_search_uses_querynorm_contract_test.go` | Any `SearchByTitle` method that does not reference `querynorm.Variants` in source                               | `go test ./internal/metadata/...`           |
| Go unit `internal/metadata/querynorm/querynorm_test.go`                          | Decoration patterns (positive + negative cases), variant ordering and dedup, normalization                      | `go test ./internal/metadata/querynorm/...` |
| Go unit `internal/metadata/scoring_test.go`                                      | Score weights, weights sum-to-one + max-achievable invariants, identical/different/partial overlap, determinism | `go test ./internal/metadata/...`           |
| Go unit `internal/metadata/{googlebooks,openlibrary}_variant_test.go`            | httptest-driven cascade behavior: clean=1 call, decorated≥2 calls, no-results lists every variant               | `go test ./internal/metadata/...`           |
| Skill-size lint                                                                  | This file stays under 150 lines                                                                                 | `make lint-skill-sizes`                     |

---

## Playbook: Adding a New Title-Search Provider

1. **Drop a `internal/metadata/<name>.go` skeleton** that implements
   `metadata.Provider`. Follow the shape of `loc.go` (smallest provider).
2. **Inside `SearchByTitle`, iterate `querynorm.Variants(title, author)`**.
   Each variant becomes one upstream API call. Stop at the first variant
   that returns ≥ 1 hit. On a full miss, return an error that lists every
   `v.Label` attempted.
3. **Parse up to `metadata.MaxCandidates` results per call**: convert each
   result to `BookMetadata`, then wrap in a `Candidate` whose `Confidence`
   is `ScoreCandidate(origTitle, origAuthor, &md)` and whose `Reason` is
   the variant label.
4. **Call `rankCandidates(all, origTitle, origAuthor)` before returning**
   so the slice is sorted by confidence descending. Cap at `MaxCandidates`.
5. **Add an `httptest.Server` test mirroring
   `googlebooks_variant_test.go`**: at minimum cover (i) clean title fires
   one call, (ii) decorated title cascades, (iii) full miss lists every
   label.
6. **Run `go test -race -tags fts5 ./internal/metadata/...`**: the AST
   contract test will catch a missing `querynorm.Variants` reference; the
   variant tests will catch a missing cascade.

---

## Common Mistakes

| Mistake                                                                                 | Consequence                                                                                                    |
| --------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Forgetting to call `querynorm.Variants` and looping `(title, author)` directly          | Decorated titles silently regress to "no results found"; the contract test fails the build.                    |
| Continuing the variant cascade after a hit                                              | Later variants (`no-author`) accumulate weak matches that drown the high-confidence hits in the picker UI.     |
| Returning a single `*BookMetadata` from `SearchByTitle`                                 | Compile-time break; the interface is `[]Candidate`. The contract is enforced at the type level.                |
| Scoring against the variant title instead of the original                               | A `stripped-decoration` hit scores 1.0 against its own variant — meaningless. Always score vs. the _original_. |
| Re-compiling decoration regex per request                                               | CPU regression. The patterns are static; package-level `init()` is the only acceptable home.                   |
| Empty error message on full miss                                                        | The user sees "enrichment failed" with no diagnostic. The error MUST list every variant the cascade tried.     |
| Setting `SourceResult.Metadata` to a value that disagrees with `Candidates[0].Metadata` | Back-compat callers silently see different data than the candidate-picker UI. Let the enricher mirror it.      |

---

## Related Skills

- [source-connector-contract](../source-connector-contract/SKILL.md) — the transport-shape invariants every external source must honor; this skill is the title-search-specific extension.
- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — the candidate-picker UI that renders on top of the `SourceResult.Candidates` field.
- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — pairs with this skill for connector-side mappers that produce `models.Book` records.
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — the testing tiers used by `querynorm_test.go` and the variant tests (positive / negative / edge / determinism).
