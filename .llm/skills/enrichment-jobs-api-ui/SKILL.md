---
name: "enrichment-jobs-api-ui"
description: "Bulk enrichment API surface and frontend contracts: the seven /api/enrichment/jobs endpoints with 202/409/429 semantics and rejectPaginationParams on /active, per-client-IP rate limiting with proxy-aware identification, the intentionally unlimited /preview with 400ms debounced filter dialog, SSE refresh via the jobs topic with string-ID detail cache keys, and the 023/024 migration notes with expectedMigrationCount bumping. Use when changing enrichment endpoints or the EnrichmentJobs/FilterDialog UI."
metadata:
  trigger: "/api/enrichment/jobs, preview endpoint, rate limit cooldown, TrustProxyHeaders, useDebouncedValue, SSE jobs topic, JobProgress, ListResponse EnrichmentJob, expectedMigrationCount, migration 023 024"
  category: "feature"
---

# Skill: Enrichment Jobs — API & Frontend

Child of [enrichment-jobs](SKILL.md); the single-active-job
invariant lives in the parent.

## API Surface

- `POST /api/enrichment/jobs` — Enqueue. 202 success, 409 with the
  existing job id on conflict, 429 on rate-limit.
- `POST /api/enrichment/jobs/preview` — count. NOT rate-limited.
- `GET /api/enrichment/jobs/active` — `{ data: <job-or-null> }`.
  Pagination params rejected.
- `GET /api/enrichment/jobs` — paginated `ListResponse[EnrichmentJob]`.
- `GET /api/enrichment/jobs/:id` —
  `ItemResponse[{ job, books: ListResponse[EnrichmentJobBook] }]`.
- `POST /api/enrichment/jobs/:id/cancel` — 204; observed between books.

Pagination follows CLAUDE.md rule 14 and rule 20
(`rejectPaginationParams` for `/active`).

## Rate Limiting & Frontend Debounce

- `Enqueue` and `Cancel` share a per-client-IP cooldown (1 hit / 10 s).
  IP extraction honors `cfg.TrustProxyHeaders` /
  `cfg.TrustedProxyCIDRs` via `requestRateLimitIdentifier`, so two
  operators behind the same reverse proxy do not share a cooldown.
- `Preview` is INTENTIONALLY NOT rate-limited (read-only, single SQL
  query). The filter dialog
  ([`web/src/components/EnrichmentFilterDialog.tsx`](../../../web/src/components/EnrichmentFilterDialog.tsx))
  debounces the assembled filter via
  [`useDebouncedValue`](../../../web/src/hooks/useDebouncedValue.ts)
  (400ms trailing) so the practical request rate is one preview per
  edit burst even with continuous typing.

## Frontend Realtime Refresh

[Enrichment Jobs](../../../web/src/pages/EnrichmentJobs.tsx) refreshes its active,
recent, and detail queries through SSE on the `jobs` topic. The detail cache key
uses `["enrichment-jobs", "detail", String(jobID), offset]`. The server sends
the string-ID prefix so progress and status events refresh the visible book page.
Paging selects the job explicitly so it stays visible after it finishes.

[Library](../../../web/src/pages/Library.tsx) also subscribes to the `jobs` topic.
Its active-job query polls every two seconds while the job is running as a
fallback. That interval stops when the job leaves the running state.

## CHANGELOG / Migration Notes

Adding the subsystem ships:

- [`023_enrichment_jobs.sql`](../../../internal/db/migrations/023_enrichment_jobs.sql)
  — base tables & indexes.
- [`024_enrichment_jobs_unique_active.sql`](../../../internal/db/migrations/024_enrichment_jobs_unique_active.sql)
  — partial UNIQUE active-job guard.

Bumping `expectedMigrationCount` in
[`internal/db/migrate_test.go`](../../../internal/db/migrate_test.go) is
mandatory whenever a new migration lands under
`internal/db/migrations/`.

## Related Skills

- [enrichment-jobs](SKILL.md) — parent skill: single-active-job
  invariant, race guard, common mistakes.
- [enrichment-jobs-filters](../enrichment-jobs-filters/SKILL.md) — the filter
  shape the enqueue endpoint and filter dialog carry.
- [realtime-by-default](../realtime-by-default/SKILL.md) — the SSE-first
  refresh contract the `jobs` topic implements.
