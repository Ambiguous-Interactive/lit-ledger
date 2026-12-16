# Session 354 · Mobile catalog: library switcher, browse and search (M2)

Focus item M2 ([#372](https://github.com/Ambiguous-Interactive/lit-ledger/issues/372),
tracker #360). The signed-in mobile screen is now a catalog: a library
switcher, the paginated book list and full-text search, on the generated
client, with loading, empty and error states per
`.llm/skills/ui-empty-error-states.md`.

## What changed

- **Server:** `GET /api/books` and `GET /api/search` accept an optional
  `libraryId` query parameter. The service authorizes the scope — instance
  admins or active members pass; a revoked or missing membership answers
  `services.ErrForbidden`, which the wire contract renders as the canonical
  403 `{"error":{"code":403,"message":"forbidden"}}`. The repository applies
  `b.library_id = ?` in `BookRepository.List`, and search uses the existing
  `SearchInLibrary` path behind the same check. Without the parameter both
  routes keep the union-of-visible-libraries behavior. The parameter makes
  the switcher real and gives the gate's "revoked-membership 403" a live
  server contract: read paths used to answer revoked members with silent
  empty lists everywhere.
- **Spec and client:** both operations are documented in `docs/openapi.yaml`
  (`listBooks`, `searchBooks`, a shared `ListBooksResponse`, `BookPayload`
  mirroring `bookListDTO`). The S1 allowlist shrank 193 → 191: the two
  route lines are deleted and the count lowered. `packages/domain` gains
  `BookPayload` / `ListBooksResponse`; `npm run generate:api-client`
  regenerated `packages/api-client` (`listBooks`, `searchBooks`).
- **Mobile:** `src/catalog/catalogApi.ts` holds `useLibraries`, and the
  infinite-query `useBooks` / `useBookSearch` (20 per page, next page when
  `offset + len(data) < meta.total`). `src/catalog/CatalogScreen.tsx`
  renders the switcher chips (All libraries + each visible library), the
  search field, and the rows; states follow the skill's ladder — a
  `role="status"` empty state ("No books yet" / "No books match your
  search."), a degraded error state with Retry (no HTTP status text), and a
  persistent notice when a scoped request answers 403: the selection falls
  back to every visible library and the catalog cache refetches, so the
  lost library leaves the switcher and the list at once. `app/index.tsx`
  redirects authenticated sessions to the new `app/catalog` route and keeps
  sign-in; the principal panel moved into the catalog header.
- **E2E captures:** the compose spec seeds _Dune_, _Hyperion_ and _Ilium_
  through the admin API so the stack has a catalog. The Maestro
  `catalog.yaml` flow runs after sign-in: catalog browse, search results,
  an empty search, and a library-scoped list, with screenshots the workflow
  already uploads as `android-sign-in-captures`.

## Baseline and result

`internal/api/books_library_scope_test.go` was written first. On the
unchanged tree it failed for the expected reasons:

```text
books_library_scope_test.go:114: /api/books?libraryId=2 status = 200, want 403. body={"data":[],...}
books_library_scope_test.go:155: /api/search?q=Needle&libraryId=2 status = 200, want 403.
```

The invalid-`libraryId` cases first failed as `404` because the test built
`/api/books&libraryId=abc` (no `?`); fixed in the test, then the handler
made them 400.

A mobile mutation check ran the revoked-membership test with the
fallback's `setSelectedLibraryId(null)` removed: the test failed on
`expect(visibleText()).not.toContain("Dune")` (the revoked library's books
stayed on screen). Restoring the line turned it green again.

## Measurements

| Check                                       | Before (`1224ae7e`) | After                                                                     |
| ------------------------------------------- | ------------------- | ------------------------------------------------------------------------- |
| S1 undocumented-route allowlist             | 193                 | 191                                                                       |
| `npm run test:mobile`                       | 92 tests, 12 files  | 99 tests, 13 files                                                        |
| Go `internal/api` library-scope tests       | absent              | 3 (list, search, invalid param)                                           |
| Revoked-member scoped request               | `200 []` (silent)   | `403 forbidden`                                                           |
| Catalog states covered by interaction tests | none                | list, pagination, scoped search, empty, no-match, 5xx retry, 403 fallback |

## Verification

- `go test -tags fts5 ./internal/... ./cmd/... -count=1` — all green.
- `go test -tags fts5 ./internal/api -run 'TestRegisteredAPIRoutesAreDocumented|TestDocumentedOpenAPIRoutesAreRegistered|TestCompareUndocumentedAPIRoutes|TestParseUndocumentedAPIRouteAllowlist|TestContractWalkerMatchesRuntimeRoutes|TestRouteClassificationCoversEveryRegisteredRoute'`
  — green; prints `allowlists 191 undocumented /api routes`.
- `npm run check:api-client`, `npm run typecheck:packages`,
  `npm run typecheck:mobile`, `npm run test:mobile` (98/98),
  `npm run check:mobile-unused-exports` — green.
- Screenshots ride the `Mobile E2E` workflow's emulator job and are
  attached to the PR.

## Follow-up

- Covers and book detail (M3, #375) come next; the catalog rows already
  carry `hasCover` / `coverImageUrl` for it.
- The scoped 403 currently also applies to instance admins only as a
  bypass; a future item could scope admin search results per library the
  same way OPDS does.
