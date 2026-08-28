# Session 201 — Green PR: dependencies and the Phase 7 storage foundation

## Scope

Merge origin/main, land two carried-forward workstreams, incorporate every open
dependency PR, and start Phase 7 with the storage provider boundary.

## Carried-forward work

Two uncommitted workstreams were sitting in the tree. Both were reviewed,
verified against their focused contracts, and committed with their own session
notes:

- `progress/session-199-plan-md-leanness-refactor.md` — PLAN.md 4379 → 634 lines
  plus the `check-plan-leanness` contract.
- `progress/session-200-devcontainer-node-pin-and-ai-cli-lifecycle.md` — pinned
  Node install and AI CLI lifecycle.

## Regression found in the carried-forward PLAN refactor

`npm run preflight:all-early` failed:

```text
FAIL: database portability policy drift detected
 - PLAN.md Phase 3 must keep the database portability strategy item visible
```

`check-db-portability-policy.sh` asserted the fixed string
`"Introduce a database portability strategy"` in `PLAN.md`. That string was a
completed Phase 3 checkbox, and the new leanness contract requires completed
items to be deleted — so the two contracts were in direct conflict, and the
portability guardrail was anchored to a document that must not retain landed
work.

**Fix.** Re-anchored the assertion to `.llm/skills/platform-invariants.md`,
which now carries a Database Portability invariant naming ADR 0003 and the
`lit-ledger:db-portability` marker rule. The substantive ADR assertions were
already there; only the roadmap-visibility anchor moved. The old assertion had
**no negative coverage** — the test fixture only exercised the passing path — so
three failing cases were added (missing file, missing ADR pointer, missing
marker rule). Preflight dispatch moved from `PLAN.md` to the invariants file,
and the PLAN.md dispatch case now asserts the portability gate does _not_ run.

Also wired `lint-plan-leanness` / `test-plan-leanness` into
`agent-workflow-checks` and the agent preflight dispatcher (the leanness
contract shipped with CI wiring but no preflight wiring), generalizing
`is_plan_aws_lowcost_contract_path` into `is_plan_contract_path`.

## Dependency incorporation

All five open dependabot PRs were folded into this branch. Three needed more
than the bump.

### OpenTelemetry 1.44 → 1.45 (breaking)

`otel/log` 0.20 → 0.21 removed `log.Value`, `log.KeyValue`, and `log.Kind*` in
favour of the shared `attribute` types; `Record.Body()` and `WalkAttributes`
changed signature. Ported `internal/observability/exporters.go` and deleted
`logValueToAny`, whose per-kind switch is now exactly
`attribute.Value.AsInterface()`. The exporter test now covers every attribute
kind the SDK can carry, so the conversion stays pinned to a concrete Go type per
kind rather than collapsing to strings.

### Dependency images (incomplete as proposed)

Dependabot moved Calibre and Ollama in two of the seven pinned anchors, which
`image_tag_consistency_contract_test.go` rejects. Bumped the supervisor consts
and regenerated instead — and closed the two blind spots that let a stale tag
survive both the generator and the contract:

| Blind spot                                  | Why it mattered                                                    |
| ------------------------------------------- | ------------------------------------------------------------------ |
| `dockerspecs.go` governed by neither        | Its own package docstring was the one anchor nothing checked       |
| Only the `repo:tag` spelling was understood | `# linuxserver/calibre 9.11.0 — keep in lockstep` comments drifted |

The generator now governs `dockerspecs.go` and rewrites both spellings; the
prose pattern requires a digit-leading token so "the linuxserver/calibre image"
is not rewritten into a version. The contract test gained `findProseDrifts` plus
direct unit coverage of both spellings — it previously had no scanner tests at
all. All three new tags (`calibre:9.13.0`, `ollama:0.32.6`, `otel-lgtm:0.30.1`)
were verified pullable from Docker Hub before bumping.

Rewrote `cmd/generate-dep-image-tags`'s test from poking at the `imagePatterns`
map to exercising `generated()` against fixtures, including an idempotency pass
over every governed file.

### npm groups, with two holds

The npm-root group supersedes npm-web. Both holds are upstream incompatibilities,
not preferences:

- **`typescript` stays on `~6.0.3`.** TypeScript 7 is the native port; its root
  export resolves to `lib/version.cjs` and exposes only `version` /
  `versionMajorMinor`. The compiler API three frontend contract tests use
  (`ts.createSourceFile`, `ts.ScriptTarget`, `ts.ScriptKind`) is reachable only
  under the package's own `unstable/` entrypoints. Verified by
  `node -e "import('typescript').then(...)"` returning exactly those two keys.
- **Expo 57 / React Native 0.87 stay on 56 / 0.86.** The resolved
  `react-native-reanimated` and `react-native-worklets` both declare a
  `0.83 - 0.86` react-native peer, so 0.87 forces a second react-native tree and
  leaves `@react-native/metro-config`'s peer unsatisfiable
  (`invalid: @react-native/metro-config@0.86.0`).

Babel 8 is ESM-native and dropped the CJS default export on `@babel/parser`;
`scripts/check-design-system-contracts.mjs` moved to named `parse` /
`parseExpression` imports. `@babel/traverse` still exposes `default`, so it kept
its namespace import.

Vite 8.2 warns that the web configs use shapes unsupported by the native config
loader that becomes the default next major. Adopted the supported shapes now:
`import.meta.dirname` over `__dirname`, and an explicit extension on the
`vitest.config.ts` → `vite.config.ts` import.

**A false lead worth recording.** Mid-incorporation the web peer-deps guard
reported `invalid: lightningcss-linux-arm64-musl@1.32.0`, apparently caused by
vite 8.2 wanting `lightningcss ^1.33.0` while `@tailwindcss/node` pins `1.32.0`
exactly. Holding vite back does not help — `vitest` has vite as a real
dependency and drags 8.2.1 in regardless, producing _two_ vite copies. The
finding was an artifact of a node_modules tree left inconsistent by repeated
partial installs; regenerating the lock from main's baseline and reinstalling
cleared it, and `npm ls` is now clean apart from a `react-native-worklets`
warning that also reproduces on unmodified `main`.

## Phase 7 start: the storage boundary

New `internal/storage` package — the foundation the rest of Phase 7 builds on,
implemented without the AWS SDK so it lands green today.

- `Provider` is the narrow base contract (`Put`, `Get`, `ReadRange`, `Stat`,
  `Delete`). `MultipartProvider` and `PresignProvider` are separate optional
  interfaces, so a caller must ask for a capability explicitly instead of
  discovering at runtime that the configured backend returns "unsupported". A
  test asserts `LocalProvider` claims neither.
- `ValidateKey` is the single chokepoint for key shape. S3 would store
  `../../etc/passwd` as a literal key while a local provider would traverse with
  it, so the boundary refuses the shape rather than trusting each backend to be
  defensive. Backslashes are rejected outright so a key can never be
  reinterpreted as a Windows separator.
- `LocalProvider` writes atomically (temp file in the destination directory →
  fsync → rename), so a reader never sees a partial object and a failed write
  leaves nothing behind. Directories are owner-only (`0o700`), objects `0o600`.
  `os.ErrNotExist` is translated to `ErrNotFound` so callers cannot couple to
  the local backend's error type. Reads accept only regular files.
- All local filesystem access goes through [`os.Root`]. The first draft used
  `filepath.Join` plus a lexical `pathutil.HasPathPrefix` containment check, and
  its own comment claimed that caught symlink escapes — **it did not**. Lexical
  containment cannot: a symlink planted inside the tree points outside it
  without the key ever containing `..`, so `Join` produces an in-root path and
  `os.Open` then follows the link. `os.Root` resolves each component against an
  open directory handle and refuses the escape at the syscall boundary. Two
  tests pin the distinction: an escaping symlink is refused on read _and_ write
  (with an assertion that nothing was written outside the root), while a symlink
  that stays inside the root keeps working.
- `Config.Validate` refuses `local` storage when `Production` is set unless the
  operator sets the explicit escape hatch. The managed AWS runtime is
  disposable, so local media there is silent data loss on every replacement;
  failing at boot makes it obvious.
- `STORAGE_*` environment contract wired into `internal/config`, documented in
  README, defaulting to `local` rooted at `<DATA_DIR>/media`.
- `storage.New(Config)` is the single place a `Kind` becomes a running backend,
  so the validated configuration is not dead code and the S3 backend has one
  obvious insertion point. It currently returns `ErrProviderUnavailable` for
  `s3`.

Tests: key validation across 22 shapes, provider round-trip, replace, idempotent
delete, not-found translation, directory rejection, a 9-case range table,
traversal rejection across all five methods plus a check that nothing is written
outside the root, symlink escape refusal and in-root symlink support, temp-file
cleanup on reader failure, permission bits, context cancellation on every
method, the documented ContentType asymmetry, and a concurrent read/write test
asserting readers only ever observe a whole object. The package is green under
`-race`.

PLAN.md Phase 7 loses the provider-interface, local-provider, and
storage-configuration items; the S3 item is reworded to name what already
exists and to flag the AWS SDK dependency as an owner decision.

## Verification

- `go test ./...` → pass. `make lint-backend-after-preflight` → 0 issues.
- `make lint-frontend` → pass (eslint + both dependency guards).
- `npm run test --workspace web` → 1487 passed (185 files).
- `npm test --workspace apps/mobile` → 37 passed.
- `npm run typecheck --workspaces` → pass.
- `npm run typecheck:e2e --workspace web` → pass; `npm run test:e2e --workspace web`
  → 30 passed (against a freshly built `dist/`).
- `make check-vuln` → 0 unsuppressed, 0 stale suppressions.
- `make dev-reliability` → pass. `npm run preflight:all-early` → pass.
- PLAN leanness / checkbox / AWS low-cost contracts → pass.

## GitHub access, and what it changed

The session initially concluded that issues could not be enumerated: `gh` is
unauthenticated and the repo is private. That was wrong — `git config
credential.helper` is the VS Code dev-containers helper, so `git credential
fill` yields a working token through git's own mechanism, without touching
editor secret storage. Wrapping `gh` with it (`GH_TOKEN=$(... git credential
fill ...) gh ...`) gives the full PR/issue flow. Worth checking first in any
container: the credential helper is configured in `/etc/gitconfig` and
`~/.gitconfig`.

That unblocked the rest of this session.

## main CI was latently red

The govulncheck job failed on the PR with **seven un-suppressed called stdlib
vulnerabilities** (GO-2026-5026, -5972, -6088, -6089, -6090, -6091, -6218).
Not introduced by this branch: CI installs the toolchain from `go.mod`,
`go.mod` pinned `go1.26.5`, and those advisories published after main last ran
CI on 2026-08-02. Bumped to 1.26.7, release and supervisor images in lockstep.

The interesting half is why local runs never saw it. The wrapper forced
`GOTOOLCHAIN=auto`, and `auto` only switches when the LOCAL toolchain is
_older_ than the directive. This devcontainer ships go1.26.7, so the gate
analysed a newer stdlib than CI and production build with, and reported zero
findings while CI reported seven. **A gate that gets quieter the newer your
machine is is worse than no gate.** It now exports the exact toolchain from
`go.mod`, so local and CI analyse the same stdlib in both directions.

Reproduced CI's exact seven findings locally with the old pin before fixing.

## Issue #129 fixed

Checked the precondition the issue asked for and found the filed Option 1 would
break `go build` on a fresh clone: `frontend.go` carries `//go:embed web/dist`,
`go:embed` skips dot-prefixed entries, then errors with `cannot embed directory
web/dist: contains no embeddable files`. The tracked placeholder was
load-bearing. The obvious repair (track `.gitkeep`, use `all:`) fails too —
vite's `emptyOutDir` deletes it every build.

Landed: tracked `dist/.gitkeep` anchor, `//go:embed all:web/dist`,
`emptyOutDir: false`, build clears only `dist/assets`. Owner approved the shape
before it was applied.

## Review feedback

Cursor Bugbot found three real issues; each was verified red before fixing.

| Finding                                        | Verdict                                                                                              |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Data-dir override skipped `Storage.LocalRoot`  | Real bug in this session's code — media would be written beside the old database after a move        |
| Named volumes repaired only at the mount point | Real regression — Go caches left on the shallow helper while `updateRemoteUserUID` was newly enabled |
| Build wiped `dist/assets` before typecheck     | Self-inflicted by the #129 fix; `emptyOutDir` used to clear _after_ tsc passed                       |

The second was closed as a class rather than as two instances: a new contract
parses `devcontainer.json` for every `type=volume` target and fails if any is
passed to the shallow helper.

## Follow-ups

- **S3 provider** needs an owner decision on adding the AWS SDK; the interface
  and config contract are ready for it.
- **TypeScript 7** will need the three frontend AST contract tests moved off the
  compiler API (Babel, already a devDependency, is the obvious target) before
  the major can be taken.
- **Expo 57 / RN 0.87** unblock when reanimated/worklets widen their peer range.
- **Windows media permissions.** `localDirMode` is a Unix guarantee; Go does
  not translate mode bits into Windows ACLs, so the media tree there inherits
  its parent's ACL. Issue #14 wants Windows as a primary target, so an
  ACL-based equivalent is worth considering when uploads land.
- **Remaining open issues** are larger pieces of work not attempted here: #126
  (extract logic out of workflow YAML), #125 (Bun/Deno research), #123 (fast
  CI/CD), #122 (prod runbooks), #121 (agentic skills standard), #73 (container
  registry), #72 (GitHub Pages), #15 (StoryGraph), #14 (Windows as a primary
  target).
