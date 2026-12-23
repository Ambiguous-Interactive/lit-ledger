/**
 * @fileoverview Cap the number of `<Card>` and `<StatCard>` JSX elements
 * inside `pages/Dashboard.tsx` so the page does not accrete widgets back
 * to its pre-redesign density. Raising a cap is deliberate — update
 * `DASHBOARD_DENSITY_CAPS` in `./dashboard-density-caps.js` with a
 * rationale comment (the Vitest contract imports the same constant, so
 * test and rule stay in sync by construction).
 *
 * KNOWN LIMITATION: alias imports like
 * `import { Card as Panel } from "@/components/ui/card"` are NOT detected
 * — the rule matches on the opener identifier (`Card` / `StatCard`)
 * literally. The Vitest contract provides the runtime backstop via the
 * `[data-card-root="true"]` / `[data-testid^="stat-card"]` DOM markers.
 *
 * See `.llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract`.
 */

import { DASHBOARD_DENSITY_CAPS } from "./dashboard-density-caps.js";

const DASHBOARD_SUFFIX = "/pages/Dashboard.tsx";

function getOpenerName(openingElement) {
  const name = openingElement.name;
  if (!name || name.type !== "JSXIdentifier") return null;
  return name.name;
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Cap <Card> and <StatCard> JSX counts inside Dashboard.tsx.",
      recommended: true,
    },
    schema: [],
    messages: {
      densityCapExceeded:
        "Dashboard density cap exceeded ({{kind}}={{count}}; max={{cap}}). Adding another widget requires splitting the page or raising the cap in dashboard-density-cap.js with a rationale comment. See .llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract.",
    },
  },
  create(context) {
    const filename = context.filename || context.getFilename?.() || "";
    const normalized = filename.replace(/\\/g, "/");
    if (!normalized.endsWith(DASHBOARD_SUFFIX)) return {};

    let statCardCount = 0;
    let cardCount = 0;
    let lastStatCardNode = null;
    let lastCardNode = null;

    return {
      JSXOpeningElement(node) {
        const name = getOpenerName(node);
        if (name === "StatCard") {
          statCardCount += 1;
          lastStatCardNode = node;
        } else if (name === "Card") {
          cardCount += 1;
          lastCardNode = node;
        }
      },
      "Program:exit"(programNode) {
        if (statCardCount > DASHBOARD_DENSITY_CAPS.statCard) {
          context.report({
            node: lastStatCardNode ?? programNode,
            messageId: "densityCapExceeded",
            data: {
              kind: "StatCard",
              count: String(statCardCount),
              cap: String(DASHBOARD_DENSITY_CAPS.statCard),
            },
          });
        }
        if (cardCount > DASHBOARD_DENSITY_CAPS.card) {
          context.report({
            node: lastCardNode ?? programNode,
            messageId: "densityCapExceeded",
            data: {
              kind: "Card",
              count: String(cardCount),
              cap: String(DASHBOARD_DENSITY_CAPS.card),
            },
          });
        }
      },
    };
  },
};

export { DASHBOARD_DENSITY_CAPS };
export default rule;
