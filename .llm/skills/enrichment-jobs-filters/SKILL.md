---
name: "enrichment-jobs-filters"
description: "Bulk enrichment filter semantics: filters resolve to a stable []int64 at Enqueue time (books added later are never surprise-included), the models.EnrichmentFilter field list (bookIds short-circuit, mediaType, source, author/title substring, missing OR), and the five-site recipe for adding a new filter field (model, SQL helper, service validation, frontend, tests). Use when adding or changing enrichment filter dimensions."
metadata:
  trigger: "EnrichmentFilter, filter fields, bookIds, mediaType, authorContains, titleContains, missing cover description pageCount, books_enrichment_filter, validateFilter, EnrichmentFilterDialog"
  category: "feature"
---

# Skill: Enrichment Jobs — Filter Resolution

Child of [enrichment-jobs](../enrichment-jobs/SKILL.md); the single-active-job
invariant lives in the parent.

## Filter Resolution Happens at Enqueue Time

The filter resolves to a stable `[]int64` inside `Enqueue` and is
persisted in `enrichment_job_books`. The worker NEVER re-runs the
filter against the live DB — books added after enqueue are NOT
surprise-included.

Filter fields (mirror `models.EnrichmentFilter`):

- `bookIds` — short-circuits all other fields.
- `mediaType` — `digital` / `physical` / `both` / `unknown`.
- `source` — registry id.
- `authorContains` / `titleContains` — case-insensitive substring.
- `missing` — OR over `cover` / `description` / `pageCount` / `publicationDate`.

## Adding a New Filter Field

Four sites in one PR:

1. **Model** —
   [`internal/models/enrichment_job.go`](../../../internal/models/enrichment_job.go):
   add field to `EnrichmentFilter` and update `Validate()` with a
   message that does NOT echo caller-supplied bytes.
2. **SQL filter helper** —
   [`internal/db/books_enrichment_filter.go`](../../../internal/db/books_enrichment_filter.go):
   parameterized `WHERE` fragment + bind-arg pair.
3. **Service validation** — registry checks belong in
   `validateFilter` so the model stays free of registry imports.
4. **Frontend** —
   [`web/src/lib/types.ts`](../../../web/src/lib/types.ts) +
   [`web/src/components/EnrichmentFilterDialog.tsx`](../../../web/src/components/EnrichmentFilterDialog.tsx).
5. **Test** — extend
   [`internal/db/enrichment_jobs_test.go`](../../../internal/db/enrichment_jobs_test.go)
   and
   [`web/src/components/__tests__/EnrichmentFilterDialog.test.tsx`](../../../web/src/components/__tests__/EnrichmentFilterDialog.test.tsx).

## Related Skills

- [enrichment-jobs](../enrichment-jobs/SKILL.md) — parent skill: single-active-job
  invariant and API surface index.
- [enrichment-jobs-api-ui](../enrichment-jobs-api-ui/SKILL.md) — the
  enqueue endpoint these filters are submitted to.
- [media-type-coverage](../media-type-coverage/SKILL.md) — the media
  type vocabulary the `mediaType` filter uses.
