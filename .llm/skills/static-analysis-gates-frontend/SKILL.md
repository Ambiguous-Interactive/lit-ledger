---
name: "static-analysis-gates-frontend"
description: "Frontend lint gate policy — the oxlint/ESLint rule split, eslint-plugin-security scoping, type-aware no-floating-promises/await-thenable parser projects, suppression discipline, and the warnings-block rule"
metadata:
  trigger: "oxlint, oxlintrc, eslint flat config, eslint-plugin-security, no-floating-promises, await-thenable, parserOptions.project, eslint-disable, oxlint-disable, max-warnings, lint-split, react-hooks, ESLINT_REQUIRED_MAJOR"
  category: "core"
---

# Skill: Static Analysis Gates — Frontend

Parent skill: [static-analysis-gates](../static-analysis-gates/SKILL.md)

**Trigger**: Touching `web/eslint.config.js`, `web/.oxlintrc.json`, a
frontend lint suppression, or debugging a frontend lint failure.

---

## Frontend: oxlint + ESLint

`npm run lint` runs `guard:eslint-major` and `guard:peer-deps`, then
`oxlint` (`web/.oxlintrc.json`), then `eslint . --max-warnings=0`. Each rule
runs in exactly one tool:

- **oxlint** (Rust, about 1 s) runs every rule it implements natively:
  core and typescript-eslint rules, the type-aware `no-floating-promises`
  and `await-thenable` (through `oxlint-tsgolint`), the React Compiler
  rules from `eslint-plugin-react-hooks`, `react-refresh` and `jsx-a11y`. Its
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
