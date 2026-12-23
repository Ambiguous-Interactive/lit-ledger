---
name: "static-analysis-gates-go"
description: "Go static-analysis gate policy — errcheck whitelist discipline, govulncheck with GOTOOLCHAIN pinning and suppressions, gosec nosec annotation rules, and advisory-only nilaway triage"
metadata:
  trigger: "errcheck, golangci-lint, govulncheck, check-vuln, GOVULNCHECK_STALE_FAIL_DAYS, gosec, nosec, nilaway, check-nil, unchecked error, vulnerability scan"
  category: "core"
---

# Skill: Static Analysis Gates — Go

Parent skill: [static-analysis-gates](../static-analysis-gates/SKILL.md)

**Trigger**: Adding or relaxing a Go linter rule, triaging a
`nilaway` finding, or debugging a Go lint/vuln gate failure.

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
