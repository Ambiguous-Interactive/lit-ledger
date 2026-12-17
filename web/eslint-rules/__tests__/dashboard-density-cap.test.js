// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for lit-ledger/dashboard-density-cap.
 *
 * The rule is file-scoped to `pages/Dashboard.tsx`. Valid cases include
 * unrelated files (skipped) and a Dashboard under the caps. Invalid
 * cases push `<StatCard>` or `<Card>` over their respective caps.
 */

import { RuleTester } from "eslint";
import rule, { DASHBOARD_DENSITY_CAPS } from "../dashboard-density-cap.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
});

// Fixtures are generated so the test stays in sync with the caps — raising
// `DASHBOARD_DENSITY_CAPS.statCard` automatically lifts the fixture
// boundary rather than leaving a stale literal number behind.
const statCardCap = DASHBOARD_DENSITY_CAPS.statCard;
const cardCap = DASHBOARD_DENSITY_CAPS.card;

function repeatJsx(tag, count) {
  return Array.from({ length: count }, () => `<${tag} />`).join("\n");
}

ruleTester.run("dashboard-density-cap", rule, {
  valid: [
    // Unrelated file — rule is a no-op outside Dashboard.tsx.
    {
      filename: "web/src/pages/Library.tsx",
      code: `
        function Library() {
          return (
            <div>
              ${repeatJsx("StatCard", statCardCap + 5)}
              ${repeatJsx("Card", cardCap + 5)}
            </div>
          );
        }
      `,
    },
    // Exactly at the caps — still valid (inclusive).
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              ${repeatJsx("StatCard", statCardCap)}
              ${repeatJsx("Card", cardCap)}
            </div>
          );
        }
      `,
    },
    // Under the caps.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              <StatCard />
              <Card />
            </div>
          );
        }
      `,
    },
  ],
  invalid: [
    // One over the StatCard cap.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              ${repeatJsx("StatCard", statCardCap + 1)}
            </div>
          );
        }
      `,
      errors: [{ messageId: "densityCapExceeded" }],
    },
    // One over the Card cap.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              ${repeatJsx("Card", cardCap + 1)}
            </div>
          );
        }
      `,
      errors: [{ messageId: "densityCapExceeded" }],
    },
    // Both caps exceeded — two reports.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              ${repeatJsx("StatCard", statCardCap + 1)}
              ${repeatJsx("Card", cardCap + 1)}
            </div>
          );
        }
      `,
      errors: [
        { messageId: "densityCapExceeded" },
        { messageId: "densityCapExceeded" },
      ],
    },
  ],
});
