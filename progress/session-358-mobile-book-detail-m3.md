# Session 358 — Mobile book detail; open in an external reader (M3)

Focus item **M3** (#375), tracker #360. One PR: the mobile book detail screen
with the clean published files and the external-reader handoff, the
`GET /api/books/{id}` OpenAPI documentation behind a generator extension for
path parameters, and the compose-stack wiring that lets the Mobile E2E job
publish an EPUB and photograph the handoff.

## What the item needed

Issue #375's gate: tests cover detail, download progress and failure, and an
unauthorized asset; preview builds open an EPUB in an external reader (capture
in the PR). Its "Next" said to document the book detail and file download
routes — the download and asset-list routes were already documented, so the
remaining spec work was `GET /api/books/{id}`.

## Baseline (failing first)

- `apps/mobile/src/book/BookDetailScreen.test.tsx` was written first and
  failed on the unchanged tree for the expected reason — the screen did not
  exist: `Test Files 1 failed | 13 passed (14)`, a failed module resolution
  (screens absent, the issue's recorded baseline).
- After the spec gained `GET /api/books/{id}`, the S1 route-parity contract
  failed for the expected reason before the allowlist shrank:

  ```text
  openapi_route_parity_contract_test.go:71: openapi-undocumented-routes.txt
    lists routes docs/openapi.yaml now documents (1); delete their lines and
    lower "# Count:": GET /api/books/:id
  ```

## What landed

- **Generator:** `scripts/generate-api-client.mjs` supports required
  operation-level path parameters (`operationPathParameters`), emits a
  `withPath` URL builder, and still rejects path-item-level parameters. The
  previously undocumented route would otherwise have been undocumentable:
  every `/api/*` path must generate a client function, and the generator
  only accepted header and query parameters.
- **Spec and client:** `GET /api/books/{id}` is documented as `getBook`
  with `BookDetailPayload` (extends the list payload with `libraryId`, the
  operator-facing cover path, publisher/series summaries, formats, editions,
  and Calibre download formats). The undocumented-route allowlist shrank
  **191 → 190**. `npm run generate:api-client` exposes `getBook`.
- **Mobile:** `src/book/` gains `bookApi.ts` (`useBook`, `useBookEpubAssets`),
  `downloadEpub.ts` (streams the generated client's binary Response with
  content-length progress, maps 404 to "unavailable"), and `shareEpub.ts`
  (expo-file-system cache write + expo-sharing with the EPUB MIME type).
  `BookDetailScreen` renders the cover placeholder, metadata, files, download
  progress/failure/retry, and the not-available state for a 404 book.
  Catalog rows are pressable and navigate to `app/book/[id]`.
- **Compose stack:** `cmd/clamd-clean` (mirroring the smoke test's fake) is
  a clean-verdict clamd stand-in; `docker-compose.oidc-test.yml` mounts its
  socket into the server via `STORAGE_CLAMD_SOCKET`, so the background scan
  worker can clear the staged EPUB the spec publishes. Without it the review
  step 409s forever ("upload must pass validation and scanning") because the
  scan worker only starts with a clamd socket configured. The compose spec
  seeds the fixture EPUB onto Dune through the private intake and asserts the
  reader can list it; `maestro/book-detail.yaml` captures the detail screen
  and the share sheet.

## Verification

| Check                               | Before                            | After                                                                                                |
| ----------------------------------- | --------------------------------- | ---------------------------------------------------------------------------------------------------- |
| S1 undocumented-route allowlist     | 191                               | 190                                                                                                  |
| `npm run test:mobile`               | 100 tests, 13 files               | 110 tests, 15 files                                                                                  |
| Route-parity contract               | `GET /api/books/:id` undocumented | documented, allowlist 190                                                                            |
| Local intake with `cmd/clamd-clean` | —                                 | reserve/stage → clean → review/publish → asset listed → download byte-identical (sha256 `0d82dc8c…`) |

- `go test -tags fts5 ./internal/api -run TestRegisteredAPIRoutesAreDocumented`
  — green, prints `allowlists 190 undocumented /api routes`.
- `npm run check:api-client`, `typecheck:packages`, `typecheck:mobile`,
  `test:mobile` (110), `check:mobile-unused-exports` — green.
- Local end-to-end proof without Docker (devcontainer has none): the fixture
  EPUB (`web/e2e/compose/fixtures/dune.epub`, 1383 bytes) was published
  against a locally built server + `cmd/clamd-clean`, polled clean in one
  pass, published, listed for the admin, and downloaded with a matching
  SHA-256.
- `make lint-plan-leanness`, `check:plan-checkboxes`,
  `preflight:changelog` — green.

## Follow-ups

- Cover image rendering stays on the letter-tile placeholder: authenticated
  media fetches are the open Phase 7 decision (browser/native media auth),
  and the cover route is still on the undocumented allowlist.
- iOS capture: the Mobile E2E job photographs Android; there is no iOS
  simulator CI job, and expo-sharing's iOS path is unit-tested only.

## Hand-off (session ended at the three-hour limit)

PR **#441** is open at head `7747c0d8` with every check green except the two
`Mobile E2E` jobs, which are blocked by a GitHub-runner-wide Docker Hub auth
throttle (429 "too many failed login attempts" / 401 on `library/golang`,
`library/node`, `library/alpine` pulls, 2026-12-16 20:19 → 21:02, runs
49890415195 / 49898790111 and reruns). Nothing in the diff causes it: the
same compose builds passed at 19:52 (run 49890415195's OIDC job was green,
including the new EPUB seeding — the spec reached its final assertion, which
read one envelope level too deep and was fixed in `64273cef`).

State at hand-off:

- **Code:** complete and reviewed. Both bot findings rounds are answered and
  all six review threads resolved; CodeRabbit was rate-limited (evidence on
  the PR, head 493175d1, no findings). Follow-up issue #442 tracks the
  reader-visible `coverImagePath` redaction (pre-existing server behavior).
- **Verified:** local end-to-end intake (reserve → clean → publish → list →
  byte-identical download) against the built server + `cmd/clamd-clean`;
  CI's compose job publishing the fixture EPUB and the reader listing it
  (OIDC job green on run 49890415195); all unit/type/contract gates.
- **Missing for the gate:** the emulator Maestro flow has not yet exercised
  the new `book-detail.yaml`, so the `08-book-detail` and `09-open-in-reader`
  captures do not exist yet. Nothing is merged; the M3 queue line removal
  lives in the unmerged PR.

Resume recipe for the next session:

1. Resume PR #441 (open draft rules: it is the current item's PR).
2. `gh run rerun <latest Mobile E2E run> --failed` once Docker Hub auth
   answers again; the APK is cached, so the job is ~15 minutes.
3. If Maestro fails on the share-sheet step, read the emulator job's
   `maestro-debug` output; the flow asserts the chooser title
   "Open with a reader" (set by `openEpubWithReader`'s dialogTitle).
4. Download the artifacts (`gh run download`), attach `08-*`/`09-*` to the
   PR description (replace the placeholder sentence), verify the gate, then
   merge under the standing authorization, mirror #360 (M3 checked, O7
   named), close #375, and note the session in the tracker.
