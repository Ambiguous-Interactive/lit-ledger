# Session 023 — API Contract Foundation

**Date**: 2026-05-11
**Scope**: Phase 1 API-contract foundation slice

## Summary

Implemented the first monorepo API-contract slice: root npm workspaces,
minimal OpenAPI for health/status, generated TypeScript API client with
freshness checking, shared domain constants/types, and a Go documented-route
registration contract test.

## Changes Made

- Converted the root npm setup to workspaces for `web`, `packages/*`, and
  `apps/*`.
- Added `packages/domain` with Phase 1 shared enums and health/status response
  types.
- Added `docs/openapi.yaml` with `GET /api/health` and
  `GET /api/system/status`.
- Added `scripts/generate-api-client.mjs` and generated
  `packages/api-client/src/index.ts`.
- Added root scripts for API client generation/freshness and package
  build/typecheck.
- Added CI API-contract checks for generated-client freshness, package build,
  and documented OpenAPI route registration.
- Added `internal/api/openapi_route_parity_contract_test.go` to ensure
  documented OpenAPI `/api` routes are registered in `cmd/server/main.go` or
  `internal/api.RegisterRoutes`.
- Addressed adversarial review findings by making the active web status client
  unwrap the generated `ItemResponse` shape, tightening unsupported generated
  route validation, moving frontend CI installs/scripts to the root workspace
  lockfile, and ignoring generated TypeScript package artifacts.
- Updated `PLAN.md` Phase 1 checkboxes for only the completed slice.

## Verification

- `npm install`
- `npm run generate:api-client`
- `npm run check:api-client`
- `npm run typecheck:packages`
- `npm run build:packages`
- `go test -tags fts5 ./internal/api -run TestDocumentedOpenAPIRoutesAreRegistered -count=1`

## Review Fix Verification

- `npm install --package-lock-only --ignore-scripts`
- `npm install --ignore-scripts`
- `npm ci --ignore-scripts`
- `npm run generate:api-client`
- `npx prettier --write -- .github/workflows/ci.yml PLAN.md progress/session-023-api-contract-foundation.md package.json package-lock.json web/package.json packages/api-client/package.json packages/domain/package.json docs/openapi.yaml scripts/generate-api-client.mjs web/src/lib/api.ts web/src/lib/types.ts web/src/test/msw-handlers.ts web/src/components/observability/__tests__/DependencyHealthPanel.test.tsx web/src/pages/__tests__/realtime-topics.contract.test.tsx`
- `gofmt -w internal/api/openapi_route_parity_contract_test.go`
- `npm run check:api-client`
- `go test -tags fts5 ./internal/api -run TestDocumentedOpenAPIRoutesAreRegistered -count=1`
- `npm run build:packages`
- `npm run test --workspace web -- DependencyHealthPanel`
- `npm run build --workspace web`
- `npm run lint:eslint --workspace web`
- `make check-workflow-lint-deps`
- `make check-dev-reliability-deps`
- `make lint-workflows`
- `bash scripts/workflow-contracts.test.sh`
- `shellcheck -x scripts/workflow-contracts.test.sh`
- `make lint-dev-scripts`
- `bash scripts/build-artifacts.test.sh`

## Final Review Fixes

- Removed the stale `web/package-lock.json` so root `package-lock.json` is the
  sole npm workspace lockfile.
- Updated `Makefile build-frontend` and `generate` to use root workspace
  commands.
- Kept private workspace package exports source-based (`src/index.ts`) with
  matching `files: ["src"]`, so clean-checkout dev/test commands can resolve
  shared packages before `dist/` exists.
- Added build-artifact contract coverage for root-workspace frontend builds.

## Remaining Phase 1 Work

- Expo mobile workspace shell.
- Web migration toward `packages/api-client` for new API surfaces.
