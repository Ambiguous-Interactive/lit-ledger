# Skill: Static Analysis Gates

<!-- trigger: errcheck, gosec, govulncheck, nilaway, eslint security, no-floating-promises, await-thenable, golangci-lint, lint gate, static analysis, license gate, go-licenses, copyleft, GPL, secret scan, gitleaks, .gitleaks.toml, leaked credential | Project linter / static-analysis gate policy: errcheck, gosec, govulncheck, nilaway (Go), security/type-aware ESLint (frontend), the dependency license gate and the secret scan | Core -->

**Trigger**: Touching lint configuration, adding a `//#nosec` /
`exclude-functions` entry, debugging a CI lint failure, or extending the
ESLint flat config.

---

## When to Use

- Adding or relaxing a Go linter rule (`golangci-lint`, `errcheck`,
  `gosec`, `govulncheck`)
- Triaging a `nilaway` finding before a risky refactor
- Touching `web/eslint.config.js` (security plugin, type-aware rules,
  parser project list)
- Reviewing a PR that bypasses one of these gates

## When NOT to Use

- General "did I run the linter?" check — see
  [validate-before-commit](./validate-before-commit.md).
- Formatting (`gofmt`/`goimports`/`prettier`) — see
  [formatting](./formatting.md).

---

## Go: errcheck

`golangci-lint run ./...` enforces `errcheck`; new unchecked errors fail
the lint gate. Whitelisted idiomatic discards (deferred Close on read-side
resources, defer Tx.Rollback after Commit-or-fail, idempotent os.Remove)
are documented in `.golangci.yml` under `linters.settings.errcheck`. The
same list is mirrored to `.errcheck-excludes` so standalone
`errcheck -exclude .errcheck-excludes ./...` matches the lint gate.

## Go: govulncheck (`make check-vuln`)

`make check-vuln` is part of the gate: it runs `govulncheck` against the
backend (with `GOTOOLCHAIN=auto` so the patched stdlib pinned in `go.mod` is
used) and fails on any called vulnerability not listed in
`scripts/govulncheck-suppress.yaml`. Escape hatch: set
`GOTOOLCHAIN_OVERRIDE=1` to scan against the host runtime stdlib instead;
`GOVULNCHECK_STALE_FAIL_DAYS=<N>` (default 90) tunes the review_by
hard-fail window for emergencies.

## Dependency licenses (`make check-licenses`)

The `License Check` CI job fails when a shipped artifact depends on a
package whose license `scripts/license-policy.json` does not allow. It
reports Go modules in `./cmd/server` and `./cmd/supervisor` for every
release target with go-licenses (pinned by commit, cached in
`.cache/tools`), and the production npm closure of every workspace with
`npm ls --omit=dev --package-lock-only`. Use the npm version pinned in
`packageManager`; older npm rejects the lockfile.

- Do not use `npm sbom --omit dev`: it drops any package that some
  workspace lists as a devDependency, so react vanished from web's closure.
- Do not use go-licenses `--ignore`: it matches by string prefix.
- A package whose code ships in a bundle belongs in `dependencies`, even
  when only the bundler reads it (tailwindcss's CSS ships in `web/dist`).
- A package outside the allowlist needs an exception for one artifact
  with a written reason. An exception that matches nothing fails the gate.
- The validator rejects copyleft ids on the allowlist. MPL-2.0 is the one
  weak-copyleft license allowed, and only with its written condition.

## Secrets (`make scan-secrets`)

The `Secret Scan` CI job runs gitleaks (pinned in
`scripts/tools/registry.json`) with `.gitleaks.toml` over a
`git archive HEAD` export and over the commits the event adds. The public
repo starts from an export, and later PR refs are public, so both matter.

- A finding is a credential until shown otherwise. Remove it and rotate
  it. A pushed secret stays in the branch history, so rewrite the branch.
- A test fixture gets an `[[allowlists]]` entry with a reason that names
  one rule, one path and one exact value under `condition = "AND"`. The
  tests reject broader entries and fail when an entry matches nothing.
- Inline allow comments are ignored, and a `.gitleaksignore` stops the
  scan. Both would skip a finding without a reason.
- The commit scan reads merge commits, octopus merges included, and binary
  diffs (`git log --text --diff-merges=first-parent`). It fails if git
  cannot resolve the range, as with a shallow checkout.
- The CI job checks out with `persist-credentials: false`: the scan reads
  local history only.
- gitleaks skips binary-looking files (SQLite, `.epub`), symlinks and its
  default allowlist's paths in the tree scan, and with `--dir`, files it
  cannot read. #396 tracks failing on those.
- Build planted keys at runtime in tests, as `scripts/scan-secrets.test.mjs`
  does, so the repo never holds a literal the scanner flags.

## Go: gosec

`gosec` is enforced via golangci-lint at medium+ severity; new findings
fail the lint gate. Per-finding `//#nosec <RULE> -- <WHY>` annotations
must include the `--` separator and a justification phrase.

## Go: nilaway (advisory only — `make check-nil`)

`make check-nil` runs `nilaway` over `./internal/...` and `./cmd/...`
(production code only — `-test=false` skips `_test.go` files). It is NOT
CI-gated and the make target's exit code is always 0 (`|| true`). Run
before risky changes only — large refactors, new error-handling paths,
code touching `interface{}`, type assertions, or new pointer flows.

Triage policy: most findings on a healthy codebase are false positives
(e.g. `req, _ := http.NewRequest(...)` then `req.Header.Set(...)` —
nilaway does not model that `NewRequest` only returns nil on parse
error). Do NOT add nil-checks for impossible-nil values — that
violates CLAUDE.md "Don't add error handling for scenarios that can't
happen". Treat output as a manual-review prompt; only act on a finding
when the nil path is genuinely reachable.

Install: `go install go.uber.org/nilaway/cmd/nilaway@latest`.

## Frontend: oxlint + ESLint

`npm run lint` runs `guard:eslint-major` and `guard:peer-deps`, then
`oxlint` (`web/.oxlintrc.json`), then `eslint . --max-warnings=0`. Each rule
runs in exactly one tool:

- **oxlint** (Rust, about 1 s) runs every rule it implements natively:
  core and typescript-eslint rules, the type-aware `no-floating-promises`
  and `await-thenable` (through `oxlint-tsgolint`), the React Compiler rules
  from `eslint-plugin-react-hooks`, `react-refresh` and `jsx-a11y`. Its
  `jsx-a11y` interaction rules list `eslint-plugin-jsx-a11y`'s default
  handlers, because oxlint's own defaults skip drag and image events.
- **ESLint** (about 12 s) keeps the `lit-ledger/*` rules,
  `eslint-plugin-security`, `no-octal` and `no-useless-assignment`.
  `eslint-plugin-oxlint` turns off every rule `.oxlintrc.json` enables.
  ESLint must never run a `react-hooks/*` rule: any of them, even
  `react-hooks/config`, reruns the React Compiler pass (about 10 s).
- **Suppressions** follow the tool: `// oxlint-disable-next-line <rule>`
  for oxlint rules (named `react/...`, not `react-hooks/...`), and
  `// eslint-disable-next-line <rule>` for ESLint rules. oxlint ignores
  `eslint-disable` comments, and each tool fails on its own unused ones.
- **Overrides**: an override in `.oxlintrc.json` must list the plugin of
  every plugin rule it sets in its own `plugins`, or oxlint silently ignores
  the rule. `web/eslint-rules/__tests__/lint-split.test.js` enforces the
  split, the plugin lists and the handler lists.

The ESLint major guard derives the supported
major from `eslint` and requires `@eslint/js` to stay on the same major, so
major upgrades can move forward without changing the guard; set
`ESLINT_REQUIRED_MAJOR` only when a branch intentionally pins a specific
major. The flat config (`web/eslint.config.js`) adds
`eslint-plugin-security` (recommended set, scoped to `src/**`;
`detect-object-injection` is off due to false positives on typed
`Record<...>` lookups; `detect-non-literal-fs-filename` and
`detect-non-literal-regexp` are off in tests where fixture paths and
matcher regexes are project-controlled), plus type-aware
`@typescript-eslint/no-floating-promises` and `await-thenable` (errors).
Type-aware rules need `parserOptions.project` pointing at every real
tsconfig (`tsconfig.app.json`, `tsconfig.test.json`, `tsconfig.node.json`,
`e2e/tsconfig.json`) so the parser has type info per file.
Custom ReactNode rules are policy-bearing: rich slots must not render inside
`<p>`, and optional `ReactNode` structural wrappers must use
`normalizeRenderableSlot` rather than truthiness or nullish-only checks so
valid `0` renders while booleans, empty strings, empty arrays/iterables, and
empty fragments do not leave empty wrappers.

`--max-warnings=0` (ESLint) and `denyWarnings` (oxlint) mean warnings
block the gate; new rule additions must land with findings already fixed.
`no-unnecessary-condition` is intentionally NOT enabled — it produces ~40
residual semantic warnings (defensive narrowing on API responses, `??`
fallbacks the rule deems unreachable). Session 348 measured the whole web
lint at 24 s before the split and about 13 s after (warm, 16 cores).

---

## Related Skills

- [validate-before-commit](./validate-before-commit.md) — parent skill
  that lists the full pre-commit gate stack and per-language workflows.
- [formatting](./formatting.md) — `gofmt`/`goimports`/`prettier`
  formatters that run before these analyzers.
- [security-review](./security-review.md) — when a `gosec` finding maps
  to a real OWASP risk.
