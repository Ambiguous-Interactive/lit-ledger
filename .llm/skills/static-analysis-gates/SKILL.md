---
name: "static-analysis-gates"
description: "Project linter / static-analysis gate policy: errcheck, gosec, govulncheck, nilaway (Go), security/type-aware ESLint (frontend), the dependency license gate and the secret scan"
metadata:
  trigger: "errcheck, gosec, govulncheck, nilaway, eslint security, no-floating-promises, await-thenable, golangci-lint, lint gate, static analysis, license gate, go-licenses, copyleft, GPL, secret scan, gitleaks, .gitleaks.toml, leaked credential"
  category: "core"
---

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
  [validate-before-commit](../validate-before-commit/SKILL.md).
- Formatting (`gofmt`/`goimports`/`prettier`) — see
  [formatting](../formatting/SKILL.md).

---

## Children

| Child                                                                                | Covers                                                                             |
| ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------- |
| [static-analysis-gates-go](../static-analysis-gates-go/SKILL.md)                     | errcheck, govulncheck, gosec, and advisory nilaway policy for the Go lint gate     |
| [static-analysis-gates-supply-chain](../static-analysis-gates-supply-chain/SKILL.md) | Dependency license gate (`go-licenses` + npm closure) and the gitleaks secret scan |
| [static-analysis-gates-frontend](../static-analysis-gates-frontend/SKILL.md)         | The oxlint/ESLint split, security plugin, type-aware rules, suppression discipline |

Every gate above blocks merge unless explicitly stated otherwise
(nilaway is advisory). Warnings are failures; new rules land with
findings already fixed.

---

## Related Skills

- [validate-before-commit](../validate-before-commit/SKILL.md) — parent skill
  that lists the full pre-commit gate stack and per-language workflows.
- [formatting](../formatting/SKILL.md) — `gofmt`/`goimports`/`prettier`
  formatters that run before these analyzers.
- [security-review](../security-review/SKILL.md) — when a `gosec` finding maps
  to a real OWASP risk.
