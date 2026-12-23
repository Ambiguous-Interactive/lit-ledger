---
name: "source-connector-contract-playbook"
description: "Step-by-step playbook for adding a new source connector (registry entry, migration CHECK list, connector package, router wiring, contract-test row, frontend form, CHANGELOG, full test gate), the enforcement-layer table, and the common-mistakes table for the source connector contract. Use when introducing or reviewing a new internal/sources/<name> connector."
metadata:
  trigger: "add connector, new connector playbook, registry.go, 012_book_source, connector_test.go, contract_test, SourceConfigForm, Sources.tsx, connector mistakes, ErrUnsupported mistakes"
  category: "feature"
---

# Skill: Source Connector Contract — Playbook & Enforcement

Child of [source-connector-contract](../source-connector-contract/SKILL.md); invariants 1-9 and
the Why live in the parent.

## Enforcement Layers

| Layer                                                      | What it catches                                                                                                  | Runner                                     |
| ---------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| Go test `internal/sources/connector/contract_test.go`      | Every connector honors the full contract (SourceID valid + schema parses + capabilities honest + ErrUnsupported) | `go test ./internal/sources/connector/...` |
| Go test `internal/sources/<name>/connector_test.go`        | Per-connector unit-level behavior (happy path, path-validation, dispatch to adapter)                             | `go test ./internal/sources/<name>/...`    |
| Go test `internal/sources/registry_test.go`                | Registry shape, CHECK-list drift, SourceID↔RouteSlug transform                                                   | `go test ./internal/sources/...`           |
| Go test `internal/api/sources_handler_test.go`             | `/api/source-connectors` and `/api/source-configs/*` responses; capability gates return HTTP 400                 | `go test ./internal/api/...`               |
| Vitest `web/src/pages/settings/__tests__/Sources.test.tsx` | UI renders the connector list, capability-gated action buttons, new-config dialog                                | `cd web && npx vitest run`                 |

---

## When to Add a New Connector (Playbook)

1. **Add the registry entry** in `internal/sources/registry.go`. Pick a
   stable lowercase id (e.g. `"goodreads"`), set `DisplayName`, `Icon`,
   `Surfaced`. Mirror the entry into the frontend registry mirrors as
   documented in the `media-source-coverage` skill.
2. **Update migration 012** (`internal/db/migrations/012_book_source.sql`)
   to extend the `source CHECK(...)` list. Keep alphabetical order.
3. **Create the connector package** at
   `internal/sources/<name>/connector.go`. Define a narrow adapter
   interface (the connector only needs the subset of a service it uses);
   the real service satisfies it in production, fakes satisfy it in
   tests.
4. **Implement `Connector`**. Declare capabilities honestly; return
   `ErrUnsupported` from every method whose capability is not declared.
5. **Wire it in `router.go`** via
   `connectorRegistry.Register(<name>.New(<adapter>))`.
6. **Add the connector to the contract-test table** in
   `internal/sources/connector/contract_test.go`. This is the guardrail
   that keeps #2-#5 honest across future refactors.
7. **Extend `SourceConfigForm.tsx`** only if your JSON schema needs a
   type beyond the default string/password/number/integer/boolean.
8. **Update the CHANGELOG** under `## [Unreleased]`. A new connector is
   user-facing.
9. **Run the full gate**:
   ```sh
   go test -race -tags fts5 ./internal/sources/... ./internal/api/...
   cd web && npx vitest run && npx eslint src/
   make lint-llm-instructions lint-skill-sizes
   ```

---

## Common Mistakes

| Mistake                                                      | Consequence                                                                                                                       |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------- |
| Forgetting to register in `router.go`                        | `/api/source-connectors` silently omits the connector; `Sources.tsx` never lists it; the scheduler cannot dispatch.               |
| Declaring a capability without implementing it               | UI offers the action, the backend accepts the request, and the user gets a 500 at runtime. Contract test catches this pre-CI.     |
| Returning `nil` instead of `ErrUnsupported` for missing caps | `errors.Is` checks in the dispatcher never fire; callers cannot distinguish "nothing to do" from "wrong verb".                    |
| Writing directly to the DB instead of through a repository   | Bypasses source-stamping and hashing; rows silently fall back to `source='manual'` and disappear from filters.                    |
| Shipping a SettingsSchema that isn't valid JSON              | Frontend form renderer renders a blank dialog; user sees no fields; `json.Valid` fails in the contract test.                      |
| Renaming `SourceID()` without updating the registry          | `Register` fails at startup with `"connector source id X is not in sources.Registry"`; server logs the error.                     |
| Inserting editions outside `EditionsRepository`              | Bypasses dedup; produces duplicate `(book_id, NULL, format)` rows that break migration 021's stamp pass and brick server startup. |

---

## Related Skills

- [source-connector-contract](../source-connector-contract/SKILL.md) — parent skill: invariants 1-9.
- [source-connector-contract-editions](../source-connector-contract-editions/SKILL.md) —
  the editions-write rule referenced by the last mistake row.
- [media-source-coverage](../media-source-coverage/SKILL.md) — the
  frontend-mirror steps in playbook step 1.
