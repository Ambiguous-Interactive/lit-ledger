/**
 * @fileoverview Shared density caps for the Dashboard. Exported as a plain
 * JS module so both the `lit-ledger/dashboard-density-cap` ESLint rule and
 * the `web/src/__tests__/dashboard-density.test.tsx` Vitest contract consume
 * the same numbers — raising a cap takes one edit, not two out-of-sync edits.
 *
 * Plan budget (see `.llm/plans/the-main-ui-of-adaptive-chipmunk.md` Phase 1,
 * "First-paint card count target: ≤ 14 (summary 4 + source ≤4 + media ≤4
 * + shelves 2 + recent 2)"). The budget is 14 visible TOP-LEVEL surfaces;
 * the caps below split that budget by primitive so the ESLint rule can
 * count by JSXOpeningElement and the Vitest contract can count by DOM.
 *
 *  - statCard: 12 — 4 summary + 4 source strip + 4 media strip = 12.
 *  - card:     14 — top-level `<Card>` openers that are NOT nested inside
 *                   a StatCard wrapper. StatCards compose Card internally;
 *                   the Vitest contract filters those out by testid-prefix
 *                   so the counting semantic matches this rule.
 *                   14 aligns with the plan's 14-card first-paint budget
 *                   and covers: summary strip wrapper + source strip
 *                   wrapper + media strip wrapper + 2 reading shelves +
 *                   2 recent-activity cards, with headroom for one further
 *                   non-stat panel before the ceiling binds.
 *
 * SHARED SEMANTIC BETWEEN RULE AND CONTRACT:
 *  - Rule counts JSXOpeningElements whose opener-name is `Card` or
 *    `StatCard` (AST-exact; aliased imports such as
 *    `import { Card as Panel }` are NOT detected — see the rule header).
 *  - Vitest contract counts:
 *      * StatCards via `[data-testid^="stat-card"]`,
 *      * Cards via `[data-card-root="true"]` on the `Card` primitive root
 *        (top-level only; the contract excludes nodes nested inside a
 *        StatCard wrapper to match the "top-level Card" semantic above).
 *
 * Raising a cap: document the rationale in a comment next to the bump.
 * See .llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract.
 */

export const DASHBOARD_DENSITY_CAPS = Object.freeze({
  statCard: 12,
  card: 14,
});

export default DASHBOARD_DENSITY_CAPS;
