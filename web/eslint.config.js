import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import reactRefresh from "eslint-plugin-react-refresh";
import jsxA11y from "eslint-plugin-jsx-a11y";
import tseslint from "typescript-eslint";
import { defineConfig, globalIgnores } from "eslint/config";
import litLedgerPlugin from "./eslint-rules/index.js";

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
// See .llm/skills/ui-path-inputs.md.
// -----------------------------------------------------------------------------

export default defineConfig([
  globalIgnores(["dist", "coverage", "playwright-report", "test-results"]),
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
      // Phase 5 clickability rails: upgrade jsx-a11y rules that catch
      // dead-link / non-focusable interactive / static-element-with-handler
      // patterns to error so future agents cannot reintroduce stat-shaped
      // dead surfaces. The companion `<div onClick>` upgrades live in the
      // `src/**/*.tsx`-scoped block below (jsx-a11y runs on JSX, not .ts).
      "jsx-a11y/no-static-element-interactions": "error",
      "jsx-a11y/interactive-supports-focus": "error",
      "jsx-a11y/anchor-is-valid": "error",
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
  // `.llm/skills/ui-cursor-affordance.md` for the full rule and escape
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
]);
