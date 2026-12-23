---
name: "source-metadata-coverage-lessons"
description: "The historical silent-metadata-drop regressions behind the source-metadata-coverage invariant: the Calibre Language/Publisher/Series gap, the LibraryThing Summary/Description misrouting, the numeric-work-id tag pollution, and the lost-author import — each an upstream field the mapper quietly dropped with nothing in CI noticing. Use to understand why per-field coverage tests exist or when arguing for coverage on a new connector."
metadata:
  trigger: "metadata loss, silent drop, calibre mapper gap, Summary vs Description, tag pollution 1586826, lost author, Magician's Nephew, wave regressions, mapper rationale"
  category: "core"
---

# Skill: Source Metadata Coverage — Lessons

Child of [source-metadata-coverage](../source-metadata-coverage/SKILL.md); the invariant,
enforcement layers, and playbook live in the parent and in
[source-metadata-coverage-playbook](../source-metadata-coverage-playbook/SKILL.md).

## Why

The mapper layer silently loses metadata by default. Every concrete
regression this skill exists to prevent had the same shape: the upstream
feed provided a field, the mapper quietly dropped it, and the loss only
surfaced when a user clicked the book-detail page and noticed an empty
cell. Recent examples from Waves 1–5:

- Calibre exposes `publisher` / `series` / `language` / `rating` on
  every book, but the pre-Wave-1 mapper only read title/authors/tags.
  `/books/:id` rendered "Language: —", "Publisher: —" for every book
  even though the data was right there in `metadata.db`.
- LibraryThing's TSV carries both `Summary` and `Description`. The
  pre-Wave-3 importer routed `Summary` into `books.description`, and
  whatever LibraryThing had written to `Description` (physical
  dimensions like `"6.9 x 4.1 x 0.5 inches"`) landed on the book as if
  it were prose.
- LibraryThing's TSV `Tags` column includes their internal numeric
  work id alongside real tags. The pre-Wave-3 importer wrote `1586826`
  into the tag table as a bare tag, producing orphan "tag pages" with
  a single book.
- Author-parsing: rows whose structured-author columns were empty but
  whose `Primary author` / `Author` columns had data silently lost the
  `books.author` relationship — "The Magician's Nephew" imported with
  no author at all.

All four bugs share the same failure mode: a field existed upstream,
the mapper silently dropped it, and nothing in CI noticed because no
test asserted "this field must be set". The coverage tests close that
hole by asserting field-by-field that either a value flowed through or
the omission was recorded on an allowlist.

## Related Skills

- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — parent skill: the invariant
  these lessons motivate.
- [source-connector-contract](../source-connector-contract/SKILL.md) —
  the transport-shape invariants that pair with this payload-shape
  skill.
