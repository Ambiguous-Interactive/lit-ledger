# Session 337 · Fail on undocumented `/api` routes (S1)

Focus item S1 ([#363](https://github.com/Ambiguous-Interactive/lit-ledger/issues/363)).
`TestRegisteredAPIRoutesAreDocumented` in
`internal/api/openapi_route_parity_contract_test.go` now fails when the
server registers an `/api/*` route that `docs/openapi.yaml` does not
document. Routes that predate the contract are listed in
`internal/api/testdata/openapi-undocumented-routes.txt`, and that list
only shrinks. OPDS and KOSync routes live under `/opds`, so the `/api/`
prefix leaves them out. `docs/opds.md` documents them.

## Baseline and result

| Routes at `db08612`                           | Count |
| --------------------------------------------- | ----: |
| Registered (router plus `cmd/server/main.go`) |   260 |
| Registered under `/api/`                      |   246 |
| Documented OpenAPI operations under `/api/`   |    53 |
| Undocumented, now allowlisted                 |   193 |

The issue estimated about 194 at `a11e04c`. The test was written first.
With an allowlist that held only `# Count: 0`, it failed for the expected
reason and listed all 193 routes:

```text
registered /api routes without a docs/openapi.yaml operation (193): DELETE /api/authors/:id, ...
```

The allowlist header records the count, and `go test -v` prints it:
`allowlists 193 undocumented /api routes`.

## Rules the allowlist enforces

- A registered route at `/api` or below needs an OpenAPI operation or an
  allowlist line. Method and path both count, so `DELETE /api/books` is separate
  from `GET /api/books`.
- An allowlisted route that the spec now documents fails, as does one the
  server no longer registers. Each failure names the lines to delete.
- `# Count: N` must equal the number of entries, so a net addition shows
  in review as a raised count. A PR that deletes one line and adds another
  keeps the count. Review has to read added lines too.
- Entries are `METHOD /api/path`, sorted by path and then method, with no
  duplicates, no extra whitespace and no CR.

## Finding: the forward walker missed loop-registered routes

The forward test, `TestDocumentedOpenAPIRoutesAreRegistered`, used its own
walker, `routesFromFunction`. That walker sees only direct `e.GET(...)`
calls. The calibre backup routes, and the deprecated `mega-backup` alias
for them, are registered by `e.Add` inside a `for range` loop. Those 18
routes are on the allowlist. If one of them were documented, the old
forward test would fail.

On a tree that documents `GET /api/backup/calibre/status`, the old test
says:

```text
documented OpenAPI routes must be registered in cmd/server/main.go or api.RegisterRoutes; missing: GET /api/backup/calibre/status
```

Both directions now use `registeredServerRoutes`, which wraps the route
classification walker. That walker already expands the loop. The
classification test calls the same helper, and `routesFromFunction` is
deleted. Before and after the change, the forward and classification
tests pass on the unchanged tree.

## The walker against the running router

The classification fixture test compares the YAML with the walker's
output, not with the router. Because three contracts now share one
walker, a registration shape it cannot parse would hide a route from all
three. `TestContractWalkerMatchesRuntimeRoutes` builds the real router
three ways: with no optional dependencies, with the Calibre scheduler,
and with the event bus, the telemetry ring, unsafe admin endpoints and
SNS push. Those cover every gated route block. The union of their routes,
plus the two routes `cmd/server/main.go` registers, must equal the
walker's set. Today they match exactly.

Each of these shapes passed all three contracts before this check. Now
each fails it:

| Registration in `RegisterRoutes`                  | Result                         |
| ------------------------------------------------- | ------------------------------ |
| `alias := e` then `alias.POST("/api/widgets", h)` | Red: `POST /api/widgets`       |
| `e.Any("/api/widgets", h)`                        | Red: `echo_route_any /api/...` |
| A path computed at runtime, then `e.GET(path, h)` | Red: `GET /api/widgets`        |

## Mutation check

Each mutation was applied to the real tree and then reverted:

| Mutation                                            | Result                                      |
| --------------------------------------------------- | ------------------------------------------- |
| None                                                | Green                                       |
| Register `POST /api/widgets` with no spec entry     | Red: names `POST /api/widgets`              |
| Document a loop route, keep its allowlist line      | Red: "now documents"                        |
| Then delete its line and lower the count            | Green, the intended shrink                  |
| Same tree, old forward walker                       | Red: reports the documented route missing   |
| Lower the count without deleting a line             | Red: count mismatch                         |
| Allowlist `GET /api/zzz-removed`                    | Red: "no longer registers"                  |
| Allowlist the documented `GET /api/health`          | Red: "now documents"                        |
| Register a route, add its line, and raise the count | Green: a deliberate edit, visible in review |

The last row is the limit of any list kept in the repo. A PR that adds a
line has to raise `# Count:`, unless it deletes another line in the same
PR. `.llm/context.md` says never to add a line. A CI check against the
base branch's allowlist would refuse any added line outright. That needs a
new required job and guard wiring, so it is deferred to
[#398](https://github.com/Ambiguous-Interactive/lit-ledger/issues/398).
The OpenAI review on `151a5e5` raised the same point.

`TestCompareUndocumentedAPIRoutes` and
`TestParseUndocumentedAPIRouteAllowlist` cover the same rules in
table-driven unit tests. Turning off any one of these checks makes at
least one case fail: the count check, the sort check, the
undocumented-route check or the `/api` scope filter.

## Review

A fresh-context reviewer read the diff and checked the walker against
`e.Router().Routes()`. It found no route that escapes today, and no way
for a malformed allowlist to parse. It raised four points:

| Finding                                                                  | Disposition                                                        |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------ |
| The walker misses aliases, `Any`/`Match`, helpers and computed paths     | Fixed: `TestContractWalkerMatchesRuntimeRoutes`                    |
| An undocumented route at exactly `/api` passed the `/api/` filter        | Fixed: `isAPIRoutePath` takes `/api` and below; table cases pin it |
| A swap of one allowlist line for another keeps the count                 | Documented; a CI base-diff guard is deferred to #398               |
| This note said the fixture test keeps the walker in sync with the router | Corrected; the runtime test now does that                          |

## Verification

```bash
export GOTOOLCHAIN=go1.27.4
go test -tags fts5 ./internal/api -run '^(TestRegisteredAPIRoutesAreDocumented|TestDocumentedOpenAPIRoutesAreRegistered|TestRouteClassificationCoversEveryRegisteredRoute|TestCompareUndocumentedAPIRoutes|TestParseUndocumentedAPIRouteAllowlist|TestContractWalkerMatchesRuntimeRoutes)$' -count=1 -v
go test -tags fts5 ./internal/api -count=1
make lint-backend
```

## Next

M-items document routes as the apps need them. Each one deletes the
route's allowlist line and lowers the count in the same PR.
