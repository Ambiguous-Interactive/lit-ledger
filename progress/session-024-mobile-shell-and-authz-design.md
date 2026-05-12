# Session 024 — Mobile Shell And Resource/Authz Design

**Date**: 2026-05-11
**Scope**: Phase 1 completion (Expo mobile shell) + Phase 2 (resource,
permission, and authorization design)

## Summary

Two PLAN.md slices landed in one session:

1. **Phase 1 completion**: Added `apps/mobile/` as an Expo Router app
   workspace shell that typechecks under the monorepo's npm workspaces.
   This was the last open Phase 1 implementation item.
2. **Phase 2**: Established the resource/permission/authorization model
   without yet shipping runtime auth. Deliverables are the ADR, two
   machine-readable YAML fixtures, a Go contract test that enforces
   route-to-classification drift in both directions, a Node consistency
   checker, and the shared `LibraryRole` / `LibraryPermission` /
   `ContactState` / `RouteClassification` TypeScript exports.

Both slices went through implementation → adversarial review →
fix-implementation → second-pass adversarial review until both reviewers
converged on the 110/100 quality bar.

## Phase 1 — `apps/mobile/` Expo Router shell

### Files added

- `apps/mobile/package.json` — `@lit-ledger/mobile`, private, pinned to
  Expo SDK 52's bundled native module set (`expo@~52.0.49`,
  `expo-router@~4.0.22`, `react@18.3.1`, `react-native@0.76.9`). Workspace
  deps `@lit-ledger/api-client` and `@lit-ledger/domain` are declared
  as `"*"`.
- `apps/mobile/tsconfig.json` — self-contained strict TS config:
  `moduleResolution: "Bundler"`, `jsx: "react-jsx"`, `skipLibCheck: true`,
  `noEmit: true`. `typeRoots` is pinned to `./node_modules/@types` AND
  `paths` anchors `react` / `react-dom` (and the JSX runtimes) to
  `apps/mobile/node_modules/@types/react` so transitive React Navigation
  `.d.ts` files cannot silently pull the hoisted `@types/react@19` from
  the root (web/ is on React 19, mobile is on React 18; this is an
  irreducible divergence that the resolver must respect).
- `apps/mobile/metro.config.js` — monorepo-aware Metro bundler config:
  `watchFolders = [workspaceRoot]`,
  `nodeModulesPaths = [local, workspaceRoot]`,
  `disableHierarchicalLookup = true`.
- `apps/mobile/app.json` — minimal Expo config (`plugins:["expo-router"]`,
  `scheme:"litledger"`, typed routes experiment, `newArchEnabled:true`).
- `apps/mobile/babel.config.js` — `babel-preset-expo` (required by
  Expo Router 4).
- `apps/mobile/index.ts` — `import "expo-router/entry";`.
- `apps/mobile/expo-env.d.ts` — `/// <reference types="expo/types" />`.
- `apps/mobile/app/_layout.tsx` — Expo Router root `Stack`.
- `apps/mobile/app/index.tsx` — empty home screen rendering `View` +
  `Text`. Imports `apiPaths` from `@lit-ledger/api-client` AND `LibraryRole`
  from `@lit-ledger/domain` so the typecheck genuinely exercises the
  workspace wiring rather than just declaring it.
- `apps/mobile/.gitignore` — Expo + native-build entries only (root
  `.gitignore` already covers `node_modules/` and `*.tsbuildinfo`).

### Files modified

- root `package.json` — added `"typecheck:mobile": "npm run typecheck
--workspace @lit-ledger/mobile"`.
- root `package-lock.json` — regenerated (+21,248 lines, 1005 new
  packages added by Expo's transitive deps).
- `.github/workflows/ci.yml` — extended the existing `api-contracts` job
  with `typecheck:packages`, `typecheck:mobile`, and `check:permissions`
  steps so Phase 1 + Phase 2 acceptance criteria are CI-enforced.

### Deferred (intentional)

- TypeScript pinned at `~6.0.3` for monorepo consistency; Expo doctor
  reports a warning that Expo 52 expects `~5.3.3`. TS is forward-
  compatible, so the divergence is safe; revisit when EAS support
  catches up.
- Two major Expo versions appear in the resolved tree (root hoist:
  `expo@55` via `expo-router@4`'s transitive `@expo/dom-webview`; nested
  in `apps/mobile`: `expo@52`). Metro's monorepo config + nested install
  ensures the bundler picks the correct copy; defer dedupe to a future
  PR once `expo-router@5` lands.

## Phase 2 — Resource, permission, and authorization design

### Files added

- `docs/adr/0002-resource-permission-authz.md` — ADR locking the
  resource/role/permission/identity model: libraries-as-root,
  collections-inside-libraries, five roles (`instance_admin`,
  `library_admin`, `contributor`, `reader`, `revoked`), contacts as a
  separate vocabulary with five states (`unlinked`, `invited`, `claimed`,
  `merged`, `revoked`), OIDC `iss` + `sub` as the stable identity key,
  dual-layer authz enforcement (middleware + service/repository).
  Status: `Accepted (design-only; implementation tracked in Phase 4-7)`.
  Includes a TARGET-vs-current paragraph clarifying that classifications
  describe the boundary Phase 6 wiring must enforce, not the current
  behavior.
- `docs/permissions/permission-matrix.yaml` — machine-readable
  vocabulary: 5 roles, 24 permissions, 5 contact states, and the
  role-to-permission grant matrix. `instance_admin` description spells
  out the dual-gate (`unsafeAdmin` middleware + role check) for
  `instance.run_unsafe_admin`. `library_admin` description enumerates
  loans, contacts, source configs, collections, library-scoped backups.
- `docs/permissions/route-classification.yaml` — every registered API
  route (193 entries across `internal/api/router.go::RegisterRoutes`
  AND `cmd/server/main.go::run`) tagged as `public`, `authenticated`,
  `library-scoped`, `admin-scoped`, or `unsafe-admin`. Per-book
  user-content endpoints (rating, review, reading-status, personal
  recommendations) are classified `library-scoped` since the rationale
  requires library-membership filtering at the repository layer.
- `internal/api/route_classification_contract_test.go` — two AST-based
  contract tests (no build tag; matches sibling test convention):
  - `TestRouteClassificationCoversEveryRegisteredRoute` walks
    `router.go::RegisterRoutes` AND `cmd/server/main.go::run` via a
    variadic `routeWalkTarget` API, resolves `http.MethodX` constants,
    expands the calibre-backup range-loop slice literal (175 direct
    routes + 9 range entries × 2 prefix aliases = 193), and asserts
    bi-directional drift against the YAML.
  - `TestPermissionMatrixFixtureIsInternallyConsistent` verifies role
    and permission ID uniqueness, scope enum validity, complete matrix
    coverage, AND that every permission granted to any role is also
    granted to `instance_admin` (superset invariant — guards against
    silent drops of implicit admin grants).
  - The AST walker fails loud (`t.Errorf` with source path / function
    name / loop frame metadata) when it encounters an unhandled range
    source pattern, converting silent route loss into a CI failure.
- `scripts/check-permission-matrix.mjs` — Node mirror of the matrix
  consistency check (no Go toolchain needed). Mirrors the same superset
  invariant.

### Files modified

- `packages/domain/src/index.ts` — exports `LIBRARY_ROLES`,
  `LIBRARY_PERMISSIONS`, `CONTACT_STATES`, `ROUTE_CLASSIFICATIONS`
  const tuples and matching types, all 1:1 with the YAML. Deprecated
  `USER_ROLES` / `UserRole` / `PERMISSIONS` / `Permission` aliases
  introduced earlier in this round were deleted after confirming zero
  callers in `web/`, `apps/`, or `packages/`.
- root `package.json` — added `"check:permissions": "node
scripts/check-permission-matrix.mjs"`.
- `.github/workflows/ci.yml` — `check:permissions` step (shared with
  Phase 1 work above).

### Route count math

- 175 direct `e.METHOD(...)` calls in `RegisterRoutes`.
- 2 `e.Add(...)` calls inside the calibre-backup range loop, expanded
  through a 9-entry slice literal × 2 prefix aliases (`/api/backups/...`
  and the deprecated `/api/calibre/backup/...` alias) = 18.
- 2 routes in `cmd/server/main.go::run`: `/api/health` and `/*`.
- Total: 175 + 18 = 193 in `RegisterRoutes`; +2 in `run` = 195 — the
  YAML carries all 195 entries and the contract test enforces parity.

## Adversarial review loop

Two reviewers ran in parallel against the initial implementation; both
returned ACCEPT-WITH-FIXES verdicts. The consolidated fix list was
applied as a single sub-agent pass:

- **Slice A (mobile shell)**: 3 critical fixes (deprecated alias
  import, missing Metro config, redundant `paths` block), 1 important
  (typeRoots constraint), 1 important (CI integration), 1 nit
  (`.gitignore` duplicates trimmed).
- **Slice B (Phase 2)**: 5 critical (route walker dual-source +
  missing `/api/health` and `/*`; user-content flip to library-scoped;
  deletion of dead deprecated aliases; misleading `fts5` claim in YAML
  headers), 5 important (ADR status nuance, library_admin description,
  unsafe-admin dual-gate prose, TARGET-vs-current ADR paragraph,
  superset invariant in both Go and Node checkers, walker fail-loud
  path), 2 nits (helper godocs, ADR follow-up list completeness).

A second-pass adversarial review ran in parallel against the fixed
state. Phase 2 returned ACCEPT (110/100) with no blocking issues. Phase 1
flagged one residual N1: transitive `.d.ts` resolution in
`@react-navigation/core` could still find the hoisted `@types/react@19`
despite `typeRoots`. A final narrow fix anchored `react` /
`react-dom` (and the JSX runtimes) under `paths` to the local
`@types/react` directory. Post-fix `tsc --listFiles | grep @types/react`
returns a single entry under `apps/mobile/node_modules/@types/react`,
closing the divergence risk for skipLibCheck-off futures.

## Verification

All commands run from repo root and exited zero:

- `npm install`
- `npm run typecheck:mobile`
- `npm run typecheck:packages`
- `npm run build:packages`
- `npm run check:api-client`
- `npm run check:permissions`
- `go test ./internal/api -run 'TestRouteClassification|TestPermissionMatrix' -count=1 -v`
- `go test ./internal/api -count=1`
- `go test ./internal/api -run TestDocumentedOpenAPIRoutesAreRegistered -count=1`
- `go vet ./...`
- `gofmt -l internal/api/route_classification_contract_test.go`
- `goimports -l internal/api/route_classification_contract_test.go`
- `npx prettier --write -- docs/adr/0002-resource-permission-authz.md docs/permissions/*.yaml`

Drift sanity:

- `grep -rn 'USER_ROLES\|UserRole\b' web/ apps/ packages/` returns empty.
- `tsc --listFiles | grep @types/react` returns a single
  `apps/mobile/node_modules/@types/react/index.d.ts` (no
  cross-version dual resolution).

## Known follow-ups for later phases

- **Phase 4**: wire OIDC and bind the role/permission vocabulary to
  request middleware + invite-redemption + session handling. Re-examine
  the `/api/webhooks/ebook-ready` classification (currently `public`)
  for per-source HMAC.
- **Phase 6**: implement membership-filter SQL for every
  `library-scoped` row in the YAML. The rationales already name the
  filter requirement per route. Move `/api/feeds/recent.xml` to a
  tokenized per-user URL model.
- **Phase 6**: maintain the superset invariant — when introducing a new
  `library.*` permission, add it to `instance_admin`'s grant list or
  the contract test fails.
- **Mobile**: deduplicate Expo major versions when `expo-router@5`
  lands (drops the transitive `@expo/dom-webview` that pulls expo@55).
- **Mobile**: revisit TypeScript pin (~6.0.3 vs Expo's ~5.3.3) when
  EAS catches up.
