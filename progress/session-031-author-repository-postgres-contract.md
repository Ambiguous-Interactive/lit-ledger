# Session 031 - Author Repository Postgres Contract

## PLAN Items Advanced

- Phase 3: Postgres and database portability.
- Advanced the dual-DB repository contract harness with the first concrete
  repository slice: `AuthorRepository` CRUD.

## Changes

- Converted `AuthorRepository` SQL to route placeholders through the active
  database dialect.
- Replaced SQLite-only `LastInsertId` author creation with portable
  `INSERT ... RETURNING id`.
- Added `TestAuthorRepositoryContract`, which exercises author create, get by
  ID, get by name, pagination, update, delete, and not-found behavior.
- The contract runs against SQLite on every local test run and against Postgres
  when `LIT_LEDGER_TEST_POSTGRES_DSN` points at a disposable database.
- Extended the existing `postgres-migrations` CI job so the live
  `postgres:17-alpine` service runs both migration-up coverage and the author
  repository contract before build artifacts.
- Realigned the Compose-pinned Calibre and Ollama dependency images with the
  supervisor's canonical defaults after full validation exposed existing image
  tag drift.
- Updated `PLAN.md` to record this as the initial repository-contract slice,
  while leaving the broader dual-DB repository/service harness open.

## Review Loop

- Explorer review identified Phase 3 dual-DB repository contracts as the next
  highest-priority incomplete item and recommended a small repository slice
  instead of starting Phase 4 auth schemas.
- Worker implementation converted `AuthorRepository` and added the initial
  dual-DB contract.
- Adversarial review found no correctness-blocking issues, but flagged that
  the CI check name overclaimed broad repository coverage.
- Follow-up worker narrowed the CI and workflow-contract wording to
  "Postgres Migration-Up And Author Repository Contract."
- Final adversarial review found the workflow contract needed to bind the DSN
  export and exact `go test` command to the named execution step's `run:` body,
  not only the broad job block. A follow-up worker added that named-step scanner
  and order check.
- A subsequent adversarial pass found the named-step scanner still accepted
  matching text inside non-executed shell constructs. A follow-up worker
  hardened the scanner so the named step has no step-level `if:` and the export
  plus `go test` command must be exact top-level run-body commands outside
  comments, heredocs, shell control blocks, functions, and grouping blocks.
- The final adversarial pass found that parsing shell executability was still
  brittle around continuations and multi-line quoted strings. The guardrail was
  simplified to an exact-body contract: the named CI step must have no
  step-level `if:` and its `run: |` body must normalize to exactly the four
  expected commands, with no comments, heredocs, continuations, control flow, or
  extra shell text.
- A final follow-up review found YAML key-order and `continue-on-error` gaps in
  that scanner. The contract now tracks the full step mapping containing the
  target `name`, regardless of key order, and rejects top-level `if:` or
  `continue-on-error:` on that step before comparing the exact `run: |` body.
- The next adversarial pass found quoted YAML keys and job-level
  `continue-on-error` bypasses. The scanner now canonicalizes quoted keys before
  comparison, rejects job-level `continue-on-error` on `postgres-migrations`,
  and includes self-test fixtures for quoted job/step bypass shapes.
- The next adversarial pass found explicit YAML mapping key syntax could bypass
  the same checks. The scanner now fails closed on explicit mapping keys in the
  `postgres-migrations` job and includes self-test fixtures for explicit
  `continue-on-error` and `if` bypass shapes.
- The next adversarial pass found YAML double-quoted key escapes could decode
  into guarded keys such as `if` and `continue-on-error`. The scanner now fails
  closed on double-quoted mapping keys containing backslash escapes and includes
  self-test fixtures for escaped step-level `if` and job-level
  `continue-on-error`.
- Final-review follow-up found the Postgres author contract cleanup still
  trusted any supplied DSN. The contract now refuses non-`lit_ledger_test`
  databases, runs in a generated `lit_ledger_test_author_*` schema, validates
  that schema before cleanup, and only deletes contract-prefixed author rows.
- Final-review follow-up also found the workflow scanner locked the named
  step's `run:` body but not its execution context. The scanner now requires
  `shell: bash`, rejects `working-directory`, and carries self-test fixtures for
  both regressions.
- Latest adversarial follow-up found the execution-context scanner still missed
  inherited `defaults.run.working-directory` at job and workflow scope. The
  scanner now rejects those inherited non-root working-directory paths and
  carries fixtures for both bypass shapes.
- The next adversarial pass found workflow-level `defaults` could still be
  hidden behind an escaped double-quoted key or explicit mapping syntax before
  the workflow-defaults scanner entered scope. That scanner now fails closed on
  those forms before scope entry and carries fixtures for both bypass shapes.
- The latest adversarial pass found escaped nested keys inside flow-style
  `defaults` mappings, such as
  `defaults: { run: { "working\x2ddirectory": internal/db } }`, still bypassed
  the inherited working-directory scanner. The scanner now fails closed on
  backslash escapes in inline `defaults` / `defaults.run` mapping values at
  both job and workflow scope, with self-test fixtures for each shape.
- The latest adversarial pass found multiline flow-style `defaults.run`
  mappings could split the inline value before a nested `working-directory`.
  The scanner now fails closed on unmatched `{` in inline `defaults` /
  `defaults.run` mapping values at both job and workflow scope, with self-test
  fixtures for each shape.
- The latest adversarial pass found flow-map child values and YAML aliases could
  still hide inherited `defaults.run.working-directory`. The scanner now fails
  closed on flow-map child values and alias/anchor markers under
  `defaults`/`defaults.run` at both job and workflow scope, with self-test
  fixtures for each bypass shape.
- The next adversarial pass found YAML merge keys could hide protected job,
  step, or defaults keys, and that Postgres DSN search-path rejection did not
  detect empty, duplicate, or spaced `options` / `search_path` keys. The
  scanner now fails closed on merge keys in protected scopes, and the author
  contract DSN guard now rejects those URL and keyword/value DSN forms before
  appending the test-owned `search_path`.
- The latest adversarial pass found the Postgres job's required job-level
  `if:` was only protected by a broad block regex. The scanner now binds the
  top-level `if:` value to the `postgres-migrations` job and requires the exact
  normalized guard expression, with self-test fixtures for disabled and
  narrowed guards that include decoy required text elsewhere in the job block.
- The next adversarial pass found inherited environment variables could alter
  the protected shell or Go invocation. The scanner now rejects job-level and
  target-step `env`, rejects workflow-level execution-shaping env keys, and
  carries self-test fixtures for those bypass shapes.
- Full agent-workflow validation then exposed gosec taint false positives for
  dialect-rewritten, repository-owned SQL, the test cleanup helper, and SQLite
  parent directory creation. Those call sites now carry narrow `#nosec`
  annotations with `--` rationale explaining why caller data remains
  parameter-bound or project-configured.
- Full agent-workflow validation then exposed existing dep image tag drift:
  Compose files had advanced Calibre/Ollama image entries beyond the
  supervisor's canonical defaults. The drifted entries were realigned to
  `linuxserver/calibre:9.7.0` and `ollama/ollama:0.22.1`, and Docker Hub
  reachability was confirmed with `make check-dep-images`.
- Two final adversarial review passes found no actionable issues after the
  workflow scanner hardening, DSN safety guard, `#nosec` annotations, and image
  tag alignment. The residual gap is explicit: live Postgres execution depends
  on CI or a local `LIT_LEDGER_TEST_POSTGRES_DSN`; the full repository/service
  parity harness remains future Phase 3 work.

## Verification

- `go test -tags fts5 ./internal/db -run '^(TestAuthorRepository|TestAuthorRepositoryContract|TestPostgresMigrationUpWithDSN|TestNoNewSQLiteOnlyRepositorySQL)$' -count=1` -
  PASS locally; Postgres subtests skip without `LIT_LEDGER_TEST_POSTGRES_DSN`.
- `go test -tags fts5 ./internal/db -run '^(TestAuthorRepositoryContract|TestPostgresMigrationUpWithDSN)$' -count=1` -
  PASS locally; Postgres subtests skip without `LIT_LEDGER_TEST_POSTGRES_DSN`.
- `go test -tags fts5 ./internal/db -count=1` - PASS.
- `bash scripts/workflow-contracts.test.sh` - PASS.
- `bash scripts/contract-assertions-lib.test.sh` - PASS.
- `bash -n scripts/workflow-contracts.test.sh scripts/lib/contract-assertions.sh` -
  PASS.
- `shellcheck -x scripts/workflow-contracts.test.sh scripts/lib/contract-assertions.sh` -
  PASS.
- Follow-up inherited working-directory validation:
  `bash -n scripts/workflow-contracts.test.sh`,
  `shellcheck -x scripts/workflow-contracts.test.sh`, and
  `bash scripts/workflow-contracts.test.sh` - PASS.
- `git diff --check` - PASS.
- `gofmt -d internal/db/authors.go internal/db/authors_contract_test.go` -
  clean.
- `npx prettier --check -- .github/workflows/ci.yml CHANGELOG.md PLAN.md progress/session-031-author-repository-postgres-contract.md` -
  PASS.
- `go test -race -tags fts5 ./internal/supervisor -run '^TestImageTagConsistencyContract$' -count=1` -
  PASS.
- `make check-dep-images` - PASS; confirmed `alpine:3.23`,
  `linuxserver/calibre:9.7.0`, and `ollama/ollama:0.22.1` are reachable on
  Docker Hub.
- `npm run preflight:changelog` - PASS.
- `npm run preflight:all-early` - PASS, with existing skill-size critical
  warnings for `.llm/skills/dependency-autohost.md` and
  `.llm/skills/quick-launch-dev.md`; both remain under the hard 300-line limit.
- `make agent-workflow-checks` - PASS after the gosec false-positive
  annotations and dep image tag realignment; it still reports the existing
  non-failing skill-size critical warnings and the existing yamllint warning at
  `.github/workflows/ci.yml:676`.
- Follow-up workflow/script validation by sub-agent: `npx prettier --check --
.github/workflows/ci.yml`, `bash -n scripts/workflow-contracts.test.sh`,
  `shellcheck -x scripts/workflow-contracts.test.sh`,
  `bash scripts/check-workflows.sh` (PASS with the existing yamllint warning at
  `.github/workflows/ci.yml:676`), `make lint-dev-scripts`, and
  `make check-dev-reliability-deps`.
- Latest escaped flow-map defaults validation: `bash -n
scripts/workflow-contracts.test.sh`, `shellcheck -x
scripts/workflow-contracts.test.sh`, and
  `bash scripts/workflow-contracts.test.sh` - PASS.
- Latest multiline flow-map defaults validation: `bash -n
scripts/workflow-contracts.test.sh`, `shellcheck -x
scripts/workflow-contracts.test.sh`, and
  `bash scripts/workflow-contracts.test.sh` - PASS.
- Latest flow-map child and alias defaults validation: `bash -n
scripts/workflow-contracts.test.sh`, `shellcheck -x
scripts/workflow-contracts.test.sh`, and
  `bash scripts/workflow-contracts.test.sh` - PASS.
- Latest job-level `if:` scanner validation: `bash -n
scripts/workflow-contracts.test.sh`, `shellcheck -x
scripts/workflow-contracts.test.sh`, `bash scripts/workflow-contracts.test.sh`,
  and `git diff --check` - PASS.

## Remaining Phase 3 Work

- Expand dual-DB repository contracts beyond authors.
- Add service-layer parity coverage where repository contracts are not enough.
- Continue converting repository SQL to dialect-aware placeholders, upserts,
  JSON handling, timestamps, and search.
- Implement Postgres search parity for title, author, tags, source, media type,
  and reading status filters.
