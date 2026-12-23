---
name: "recommendation-provider-contract"
description: "Invariants every recommendation provider must honor before being registered in the Engine"
metadata:
  trigger: "recommendation provider, recommendations.Provider, suggest, capability similar_to_book, availability cache, LLMProvider, TasteDive"
  category: "feature"
---

**Trigger**: When adding, editing, or reviewing any file under
`internal/recommendations/` or
`internal/services/recommendation_service.go`, or wiring a new
recommendation engine into `cmd/server/main.go`.

**Audience**: Any contributor — human or LLM — adding a new
recommendation engine (TasteDive-as-provider, Goodreads, OpenLibrary,
Hardcover, a vector search variant, …) or reshaping the existing
`LLMProvider`.

---

## The Invariant

Every Provider registered in the shared Engine MUST simultaneously satisfy
ALL of the following:

1. **Implements `recommendations.Provider`**
   (`internal/recommendations/provider.go`). Five methods: `ID`,
   `DisplayName`, `Capabilities`, `Available`, `Suggest`.
2. **Registered via `Engine.RegisterProvider`**. The process-scoped
   Engine (constructed in `cmd/server/main.go`) wraps every registration
   in an `availabilityCache` with a 30-second TTL. Register via the
   public method — do NOT reach into `engine.providers` directly.
3. **Stable, non-empty `ID()`**. Must be unique within the Engine and
   stable across releases. The ID is persisted in the
   `recommendation_cache.source` column and in UI deep-links
   (`/recommendations?engine=<id>`); renaming is a breaking change.
4. **Non-empty `DisplayName()`**. Shown on the engine switcher tab.
5. **Honest capabilities**. The slice returned by `Capabilities()` is
   what the Engine dispatches on. A provider that receives a request it
   cannot serve MUST return `ErrUnsupported` (wrapped with context is
   fine — callers use `errors.Is`). Returning an empty slice is NOT a
   substitute — the Engine cannot distinguish "opted out" from "no
   matches found" without the sentinel.
6. **`Available(ctx)` is cheap and panic-safe**. The Engine calls it on
   every `/api/recommendations/providers` request (behind a 30s TTL
   cache). Constraints:
   - MUST return within a short deadline (context-aware — honor `ctx.Done()`); heavy network probes are banned.
   - MUST NOT panic when the underlying dependency is nil or unreachable — a crashed `Available()` takes down the whole /providers endpoint.
   - When the remote is unreachable or the API key is absent, return `false` — do NOT surface the error.
7. **`Result` populates at minimum `Title` and first `Authors` entry**.
   Best-effort fields: `CoverURL`, `Description`, `Year`,
   `Identifiers`. Providers that know these values SHOULD populate them
   so the Recommendations page can render rich cards; providers that
   don't, leave them zero and the page degrades gracefully.
8. **`req.Limit` is a best-effort hint, not a hard contract**. Providers
   SHOULD stop gathering results once they have `req.Limit` entries (a
   non-positive Limit means "unbounded"), but the Engine clamps the
   returned slice to `req.Limit` on the way out — including the
   `AllProvidersID` fan-out path, where N providers each returning
   `req.Limit` entries would otherwise push the merged output past the
   handler's advertised `meta.limit`. A provider that over-returns wastes
   work but cannot violate the HTTP-wire contract. See
   `TestEngine_Suggest_ClampsOverReturningProvider` /
   `TestEngine_Suggest_ClampsFanOut` in
   `internal/recommendations/engine_provider_test.go` and the handler-side
   belt-and-suspenders clamp in `internal/api/recommendations.go`
   (`GetRecommendations`).

## Why

- The Engine's fan-out mode (`engineID == AllProvidersID`) iterates every
  registered provider and merges; a provider that panics in `Available`
  or silently returns wrong data poisons the merged result for everyone.
- `ErrUnsupported` is the only way the Engine's dispatcher can distinguish
  "this provider does not serve this capability" from "an empty result is
  correct"; providers that return `nil, nil` for unsupported verbs look
  identical to "no matches" and skew dedup scoring.
- The availability cache exists because `Providers()` is called on every
  list render. Without honest, cheap `Available()` implementations the
  page stampedes every configured provider on every paint.

---

## Enforcement Layers

| Layer                                                        | What it catches                                                                                       | Runner                                   |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| Go test `internal/recommendations/provider_contract_test.go` | Every provider (including the REAL `LLMProvider`) honors the full contract                            | `go test ./internal/recommendations/...` |
| Go test `internal/recommendations/engine_provider_test.go`   | Registry dispatch, fan-out merge, availability-cache TTL, error-swallowing under degraded providers   | `go test ./internal/recommendations/...` |
| Go test `internal/api/recommendation_providers_test.go`      | `/api/recommendations/providers` response shape                                                       | `go test ./internal/api/...`             |
| Vitest `web/src/pages/__tests__/Recommendations.test.tsx`    | Engine switcher renders `available` flag correctly; "all" sentinel merges into a single combined view | `cd web && npx vitest run`               |

---

## When to Add a New Provider (Playbook)

1. **Create the provider package** under `internal/recommendations/`
   (or an adapter package if the implementation belongs next to an HTTP
   client). Define a small constructor that takes the dependencies it
   needs — repositories, HTTP clients, API-key config.
2. **Implement `Provider`**. Declare capabilities honestly; return
   `ErrUnsupported` from `Suggest` when the request shape doesn't match
   a declared capability.
3. **Wire it in `cmd/server/main.go`** via
   `engine.RegisterProvider(<provider>)`. The Engine wraps the registration
   in `availabilityCache` automatically — do not wrap yourself.
4. **Add it to the contract-test table** in
   [`internal/recommendations/provider_contract_test.go`](../../../internal/recommendations/provider_contract_test.go).
   Every registered Provider in production MUST appear there.
5. **Populate `Result` richly** — at minimum `Title` and `Authors[0]`,
   plus whatever the external source provides natively (`CoverURL`,
   `Description`, `Year`, `Identifiers`). These fields exist on the
   wire today so the Recommendations page can surface them as soon as
   any provider populates them.
6. **Update the CHANGELOG** under `## [Unreleased]`. A new engine is
   user-facing.
7. **Run the full gate**:
   ```sh
   go test -race -tags fts5 ./internal/recommendations/... ./internal/api/...
   cd web && npx vitest run
   make lint-llm-instructions lint-skill-sizes
   ```

---

## Common Mistakes

| Mistake                                                                 | Consequence                                                                                                                               |
| ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Returning `nil, nil` for a Suggest the provider doesn't support         | Engine fan-out merges the "empty" result as if it were a real opt-in; the contract test now catches this.                                 |
| `Available()` that blocks on a network call without honoring `ctx`      | `/api/recommendations/providers` hangs when the remote is slow; the availability cache absorbs the slowness but the first caller pays.    |
| Declaring `CapSimilarToUser` without implementing it                    | Fan-out sends the user-library request to the provider; it blows up; the Engine logs and moves on, but a column of the UI silently drops. |
| Forgetting to register in `cmd/server/main.go`                          | `/api/recommendations/providers` omits the engine; the switcher tab never appears.                                                        |
| Renaming `ID()` after release                                           | Caches and cross-link URLs break; persisted `recommendation_cache.source` rows are orphaned.                                              |
| Populating `Result.Score` outside 0..1                                  | Dedup's "keep highest score" policy becomes non-deterministic; scores cannot be compared across providers.                                |
| Reaching into `Engine.providers` directly instead of `RegisterProvider` | Bypasses the availability cache; `Available()` probes fire on every list render.                                                          |

---

## Related Skills

- [source-connector-contract](../source-connector-contract/SKILL.md) — the sister contract on the ingestion side; both enforce the same "declare-capabilities + ErrUnsupported + single registry" shape.
- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — the ingestion-side payload-coverage invariant: mappers MUST populate every model field the source provides. The "populate `Result` richly" rule in this skill is the recommendation-side analogue.
- [go-error-handling](../go-error-handling/SKILL.md) — how to wrap `ErrUnsupported` without losing the sentinel.
- [go-concurrency](../go-concurrency/SKILL.md) — the availability cache uses `sync.Mutex` in the style documented there.
