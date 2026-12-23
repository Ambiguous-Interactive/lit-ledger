import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import reactRefresh from "eslint-plugin-react-refresh";
import jsxA11y from "eslint-plugin-jsx-a11y";
import security from "eslint-plugin-security";
import tseslint from "typescript-eslint";
import oxlint from "eslint-plugin-oxlint";
import { defineConfig, globalIgnores } from "eslint/config";
import litLedgerPlugin from "./eslint-rules/index.js";

// -----------------------------------------------------------------------------
// Lint split: oxlint runs first, ESLint runs what oxlint cannot.
//
// `npm run lint` runs oxlint (Rust, `.oxlintrc.json`) and then ESLint. oxlint
// owns every rule it implements natively: core, typescript-eslint (including
// the type-aware no-floating-promises/await-thenable via tsgolint), the React
// Compiler rules from eslint-plugin-react-hooks, react-refresh and jsx-a11y.
// The last entry below turns those rules off here, so each rule runs in
// exactly one tool. ESLint keeps the lit-ledger rules, eslint-plugin-security,
// and the core rules oxlint lacks (no-octal, no-useless-assignment).
//
// To add a rule oxlint implements, add it to `.oxlintrc.json`; everything else
// goes here. Suppress oxlint rules with `// oxlint-disable-next-line <rule>`.
// The split took ESLint from 24 s to about 10 s (session 348).
// -----------------------------------------------------------------------------

// -----------------------------------------------------------------------------
// Guardrail: no bare <Input>/<Textarea> path fields.
//
// Any UI that collects a server-side filesystem path MUST use
// <PathInputWithBrowser> from @/components/filesystem. The custom rule
// `lit-ledger/no-bare-path-input` (see ./eslint-rules/no-bare-path-input.js)
// walks the JSX AST and flags any Input-like opener whose placeholder
// (string literal, brace-wrapped string, or template literal) matches a
// filesystem-path anti-pattern.
//
// The sibling grep-based guard (`make lint-path-inputs` /
// scripts/lint-path-inputs.sh) provides belt-and-suspenders coverage:
//  - ESLint catches violations at authoring time / during `npm run lint`.
//  - The grep lint runs in pre-push and CI as a last-mile check.
//
// Escape hatch: add `data-pathinput-override="allowed"` on the opener
// (both linters honor this attribute). For narrowly-scoped per-line
// overrides, also add `// eslint-disable-next-line lit-ledger/no-bare-path-input`.
// See .llm/skills/ui-path-inputs/SKILL.md.
// -----------------------------------------------------------------------------

export default defineConfig([
  globalIgnores([
    "dist",
    "coverage",
    "playwright-report",
    "test-results",
    "eslint-rules/__tests__/fixtures",
  ]),
  {
    files: ["**/*.{ts,tsx}"],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    plugins: {
      "lit-ledger": litLedgerPlugin,
      "jsx-a11y": jsxA11y,
    },
    languageOptions: {
      ecmaVersion: 2023,
      globals: globals.browser,
      // Type-aware lint rules (no-floating-promises, await-thenable,
      // no-unnecessary-condition) need the TypeScript parser to consult
      // the project's program. We list every tsconfig that includes lintable
      // files so each file resolves to a program: tsconfig.app.json (src,
      // production), tsconfig.test.json (src tests + test utilities — the
      // app config explicitly excludes *.test.tsx and src/test/**),
      // tsconfig.node.json (vite/vitest/playwright config), and
      // e2e/tsconfig.json (Playwright specs).
      parserOptions: {
        project: [
          "./tsconfig.app.json",
          "./tsconfig.test.json",
          "./tsconfig.node.json",
          "./e2e/tsconfig.json",
        ],
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      "lit-ledger/no-bare-path-input": "error",
      "lit-ledger/require-source-badge": "error",
      "lit-ledger/no-raw-dangerous-html": "error",
      "lit-ledger/no-ad-hoc-button": "error",
      "lit-ledger/stat-card-must-link": "error",
      "lit-ledger/detail-page-requires-backlink": "error",
      "lit-ledger/dashboard-density-cap": "error",
      "lit-ledger/no-raw-data-error-text": "error",
      "lit-ledger/stat-card-zero-policy": "error",
      "lit-ledger/no-raw-tab-roles": "error",
      "lit-ledger/no-reactnode-in-paragraph": "error",
      "lit-ledger/no-reactnode-truthiness": "error",
      // Phase 5 clickability rails: upgrade jsx-a11y rules that catch
      // dead-link / non-focusable interactive / static-element-with-handler
      // patterns to error so future agents cannot reintroduce stat-shaped
      // dead surfaces. The companion `<div onClick>` upgrades live in the
      // `src/**/*.tsx`-scoped block below (jsx-a11y runs on JSX, not .ts).
      "jsx-a11y/no-static-element-interactions": "error",
      "jsx-a11y/interactive-supports-focus": "error",
      "jsx-a11y/anchor-is-valid": "error",
      // Type-aware correctness rules. These rely on parserOptions.project
      // (set in languageOptions above) and catch latent bugs that the
      // syntactic ruleset cannot see: forgotten awaits on Promise-returning
      // calls and awaits on non-thenable values.
      //
      // We trialed @typescript-eslint/no-unnecessary-condition alongside
      // these and auto-applied the safe `?.` -> `.` suggestions (60 sites
      // across 15 files), but ~40 residual warnings remain in production
      // code. The remaining cases are largely defensive narrowing where
      // the static type is more permissive than runtime invariants suggest
      // (API responses, optional config fields) plus `??` fallbacks the
      // rule deems unreachable but which guard against API drift. With
      // `--max-warnings=0` in effect, the rule is all-or-nothing — it
      // should land in a follow-up PR with a coordinated audit of each
      // remaining site (fix vs. eslint-disable-next-line with WHY).
      "@typescript-eslint/no-floating-promises": "error",
      "@typescript-eslint/await-thenable": "error",
    },
  },
  {
    // eslint-plugin-security: recommended set covers eval, child_process,
    // unsafe regexes, non-literal fs/require/regexp, timing attacks, and
    // bidi characters. Scoped to src/** so config files (vite/vitest/eslint
    // configs themselves), scripts/, and eslint-rules/ — which legitimately
    // use child_process, dynamic require, and fs APIs — are not flagged.
    files: ["src/**/*.{ts,tsx}"],
    extends: [security.configs.recommended],
    rules: {
      // detect-object-injection has a high false-positive rate in TypeScript
      // codebases: it flags any computed property access (`obj[key]`) without
      // type-awareness, including legitimate Record<string, T> lookups,
      // typed enum/lookup tables, and array indexing. TypeScript's own type
      // checker plus our ESLint rules already prevent the prototype-pollution
      // class of bug this rule targets. Keeping it on adds noise without
      // catching real issues. See eslint-plugin-security GH issues #21, #154.
      "security/detect-object-injection": "off",
    },
  },
  {
    // Test files routinely read fixture files (path computed from
    // __dirname/import.meta.url) and build dynamic regexes for matchers.
    // The security plugin cannot distinguish a controlled test fixture path
    // from an attacker-controlled path. no-unnecessary-condition is also
    // noisy in tests, where defensive narrowing on optional fixture data is
    // intentional. Disable these in test files only.
    files: [
      "src/**/*.{test,spec}.{ts,tsx}",
      "src/**/__tests__/**/*.{ts,tsx}",
      "src/test/**/*.{ts,tsx}",
      "e2e/**/*.{ts,tsx}",
    ],
    rules: {
      "security/detect-non-literal-fs-filename": "off",
      "security/detect-non-literal-regexp": "off",
      "lit-ledger/no-dom-query-optional-assertion": "error",
    },
  },
  // ---------------------------------------------------------------------------
  // Guardrail: `<div onClick>` without a button role is an accessibility +
  // cursor-affordance regression.
  //
  // jsx-a11y/no-noninteractive-element-interactions flags non-semantic
  // elements (div, span, li, etc.) that wire interactive event handlers
  // without a matching `role`. The companion rule
  // click-events-have-key-events enforces keyboard parity on any element
  // that opts into `role="button"`.
  //
  // Scoped to `src/**/*.tsx` (not .ts — the rule only runs on JSX) so test
  // utilities and config files are not affected. See
  // `.llm/skills/ui-cursor-affordance/SKILL.md` for the full rule and escape
  // hatches.
  // ---------------------------------------------------------------------------
  {
    files: ["src/**/*.tsx"],
    plugins: {
      "jsx-a11y": jsxA11y,
    },
    rules: {
      "jsx-a11y/no-noninteractive-element-interactions": "error",
      "jsx-a11y/click-events-have-key-events": "error",
    },
  },
  {
    // Test files and test-only utilities don't ship to the browser, so the
    // Vite fast-refresh rules (which insist that files export only
    // components) don't apply. Disable them here so test helpers are free to
    // mix re-exports with convenience render functions. Test code can touch
    // both browser globals (window, document) and node globals (process).
    files: [
      "src/**/*.{test,spec}.{ts,tsx}",
      "src/test/**/*.{ts,tsx}",
      "e2e/**/*.{ts,tsx}",
    ],
    rules: {
      "react-refresh/only-export-components": "off",
    },
    languageOptions: {
      globals: {
        ...globals.browser,
        ...globals.node,
      },
    },
  },
  {
    // react-hooks/config and react-hooks/gating validate React Compiler
    // options this repo never sets, and oxlint has no equivalent. Leaving them
    // on would run the full compiler pass in ESLint again for no findings.
    files: ["**/*.{ts,tsx}"],
    rules: {
      "react-hooks/config": "off",
      "react-hooks/gating": "off",
    },
  },
  ...oxlint.buildFromOxlintConfigFile(`${import.meta.dirname}/.oxlintrc.json`),
]);
