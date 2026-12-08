# Session 348 · Move the web lint's native rules to oxlint

The owner asked whether the repo depends on slow tools, such as Prettier or
other formatters, that Rust tools could replace in local iteration or CI.
This session measured every formatter and linter, then made the two changes
the owner chose: oxlint for the web lint, and `ruff format` in place of
`black` in the agent instructions.

## Outcome

`npm run lint --workspace web` runs oxlint (`web/.oxlintrc.json`), then
ESLint. oxlint runs 89 of the 118 rules ESLint enabled: core,
typescript-eslint (including the type-aware `no-floating-promises` and
`await-thenable` through `oxlint-tsgolint`), the React Compiler rules,
`react-refresh` and `jsx-a11y`. ESLint keeps the 13 lit-ledger rules,
`eslint-plugin-security`, `no-octal` and `no-useless-assignment`.
`eslint-plugin-oxlint` turns off in ESLint every rule oxlint runs. CI's
Lint Frontend job runs oxlint with GitHub annotations before ESLint.

Two React Compiler option validators, `react-hooks/config` and
`react-hooks/gating`, run nowhere now. oxlint has no equivalent, and either
one alone reruns the full compiler pass in ESLint: `react-hooks/config`
cost 10.0 s of rule time. The repo sets no compiler options for them to
check.

## Measurements

Local timings are warm runs on the 16-core devcontainer. CI timings come
from main run 47617350674 on 2-vCPU `ubuntu-latest`.

| Tool                        | Where it runs                              | Measured                               | Rust or native swap      |
| --------------------------- | ------------------------------------------ | -------------------------------------- | ------------------------ |
| Prettier (md/json/yaml)     | Local only; the pre-commit hook only warns | 0.19 s a file, 5.7 s for all 514 files | Not worth it             |
| ESLint (web)                | Local and CI Lint Frontend                 | 24 s local, 37 s CI step               | oxlint, done here        |
| `black`                     | Agent docs only, not installed             | n/a                                    | `ruff format`, done here |
| gofmt, goimports, tsc, Vite | Local and CI                               | Already native (Go, TS 7, Rolldown)    | n/a                      |
| yamllint, actionlint        | CI Lint Workflows                          | 10 s job                               | No                       |
| shellcheck                  | Preflight and dev reliability              | 28 s for 121 files, serial             | No Rust equivalent       |

No formatter is slow, and none runs in CI. The CI critical path runs through
the Postgres contracts (267 s), supervisor compose (245 s), Vitest with
coverage (204 s), and Go vet, staticcheck, golangci-lint and tests
(142–176 s). Those are compile- and test-bound.

ESLint's 24 s broke down as:

- `react-hooks/static-components`: 8.7 s, 58% of rule time. It carries
  the React Compiler pass that all the compiler rules share.
- The two type-aware rules: 2.5 s, plus building four TypeScript programs.
- `lit-ledger/no-reactnode-truthiness`: 1.4 s.

ESLint can't drop type information, because `no-reactnode-truthiness`,
`no-reactnode-in-paragraph` and `no-raw-tab-roles` read the TypeScript
checker. Without it they silently do nothing.

| Warm local run                                          |      Before |       After |
| ------------------------------------------------------- | ----------: | ----------: |
| ESLint                                                  | 23.2–26.1 s |   9.8–9.9 s |
| oxlint                                                  |         n/a |   0.6–2.1 s |
| `npm run lint --workspace web` (with dependency guards) |  about 25 s | 10.7–13.0 s |

The gate was 60% of the baseline or less, and the result is about 46%. The
CI Lint step should fall from 37 s to about 15–20 s. CI wall-clock time
doesn't change, because Lint Frontend (85 s) is not on the critical path.

## Parity checks

- **Rule sets.** `web/eslint-rules/__tests__/lint-split.test.js` checks
  eight kinds of file. Every rule the ESLint config enables, before the
  oxlint entries turn some off, must run in exactly one tool. ESLint may
  keep only the lit-ledger, security and two core rules, with type
  information. It also checks the plugin lists and handler lists below.
  Three deliberate config breakages each failed the test.
- **Behavior.** I seeded violations of 12 rules into temporary `.tsx`,
  `.test.tsx` and `e2e` files. The old ESLint config and the new oxlint
  plus ESLint pair reported the same 27 findings, matched on file, line and
  rule. The probe files were then deleted.
- **Clean tree.** Both tools report nothing on the current tree. All 190
  web test files pass.

## Pitfalls found

- **Override plugins.** oxlint silently ignores a `typescript/`, `react/` or
  `jsx-a11y/` rule in an override whose own `plugins` list doesn't name
  that plugin. The test-file override turned nothing off until it listed
  `react`.
- **Handler defaults.** oxlint's `jsx-a11y` interaction rules default to
  fewer handlers than `eslint-plugin-jsx-a11y`. Drop zones and
  `<img onError>` went unflagged. `.oxlintrc.json` now lists jsx-a11y's own
  defaults from `jsx-ast-utils`.
- **Suppression comments.** oxlint reads `eslint-disable` comments by
  default and then reports the ESLint-only ones as unused.
  `respectEslintDisableDirectives: false` makes each tool read and audit
  only its own comments. 23 comments for moved rules now say
  `oxlint-disable-next-line`, with `react-hooks/` and `react-refresh/`
  rule names becoming `react/`.
- **New finding.** oxlint's `react/set-state-in-effect` flagged
  `web/src/components/ui/avatar.tsx`, which ESLint's copy missed. The
  component now resets a failed image during render. A new test pins the
  retry when `src` changes.
- **tsgolint lookup.** oxlint finds `tsgolint` relative to the working
  directory. Running a copy installed elsewhere needs
  `OXLINT_TSGOLINT_PATH`.

## Not done

- **Prettier → oxfmt.** oxfmt formats Markdown, JSON and YAML natively, but
  per-file Prettier already takes 0.2 s. Nothing enforces Prettier today,
  and 29 tracked files drift from it: 4 workflow files, where yamllint's
  two-spaces-before-a-comment rule disagrees with Prettier, and 25
  Markdown files. Enforcing a formatter is a separate owner decision.
- **shellcheck.** It runs serially over all 121 shell files in 28 s, and
  running it in parallel could cut that. Not a Rust swap.
