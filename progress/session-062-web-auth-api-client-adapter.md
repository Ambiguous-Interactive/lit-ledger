# Session 062: Web Auth API Client Adapter

## PLAN Items Advanced

- **Phase 1 — Start moving web API calls toward `packages/api-client` for new
  surfaces.**

## Summary

Added a focused web adapter for the generated OpenAPI auth/session client rather
than refactoring the existing monolithic web API module. The new
`web/src/lib/auth-api.ts` wrappers call `@lit-ledger/api-client` for
first-admin bootstrap, invitation redemption, current-principal lookup, and
logout, then unwrap the generated `{ data: ... }` envelope into payloads that
future web auth UI can consume directly.

Bearer-session handling is centralized in `withBearerHeaders`, which preserves
caller-provided headers and replaces any existing `Authorization` header
case-insensitively before delegating to the generated client.

## Implementation Notes

- Added typed wrappers around:
  - `bootstrapFirstAdmin`
  - `redeemInvitation`
  - `getAuthMe`
  - `logout`
- Reused `@lit-ledger/domain` request and payload types so the web adapter stays
  aligned with `docs/openapi.yaml` and the generated client.
- Normalized caller headers into a plain object before passing options to the
  generated client. The helper handles records, tuple arrays, same-realm
  `Headers`, and cross-realm-like header objects exposing non-enumerable
  `forEach`.
- Left existing legacy web API calls alone, matching the PLAN's explicit
  instruction not to rewrite all current web client code in one refactor.

## Tests

Added `web/src/lib/__tests__/auth-api.test.ts` covering:

- Bootstrap request URL, method, JSON body, content type, and response unwrapping.
- Invitation redemption request URL, method, JSON body, content type, and
  response unwrapping.
- Bearer `Authorization` header wiring for `getAuthMe` and `logout`.
- Preservation of caller headers from object, tuple-array, `Headers`, and
  cross-realm-like `Headers` inputs.
- Case-insensitive replacement of a pre-existing authorization header.
- Propagation of the generated client's `ApiError` on non-2xx responses.

## Adversarial Review Loop

1. Initial scoping agent identified the auth/session surface as the smallest
   high-value Phase 1 migration target because the OpenAPI contract, generated
   client, and shared domain DTOs already existed.
2. Implementation agent added the adapter and focused tests.
3. First adversarial review found a low-severity header-normalization issue:
   `instanceof Headers` could drop headers from cross-realm `Headers` objects.
4. Fix agent switched to structural normalization and added same-realm
   `Headers` coverage.
5. Second adversarial review found that the new test did not directly lock the
   cross-realm failure mode.
6. Fix agent added a cross-realm-like non-enumerable `forEach` regression test
   and a structural `forEach` path.
7. Consensus review reported no remaining issues.

## Validation

- `npm run test --workspace web -- auth-api.test.ts`
- `npx prettier --check -- web/src/lib/auth-api.ts web/src/lib/__tests__/auth-api.test.ts`
- `npx tsc -p web/tsconfig.app.json --noEmit`
- `npm run lint:eslint --workspace web -- src/lib/auth-api.ts src/lib/__tests__/auth-api.test.ts`
- `npm run check:api-client`
- `npm run typecheck:packages`
- `npm run test:api-client-headers`

## Files Touched

- `web/src/lib/auth-api.ts`
- `web/src/lib/__tests__/auth-api.test.ts`
- `PLAN.md`
- `progress/session-062-web-auth-api-client-adapter.md`

## Follow-Up

- Build the actual web auth screens on top of `web/src/lib/auth-api.ts`.
- Migrate additional new OpenAPI-backed web surfaces incrementally as they gain
  UI call sites.
