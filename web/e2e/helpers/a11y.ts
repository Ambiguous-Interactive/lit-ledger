import { expect, type Page } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

interface AxeRuleNode {
  target: string[];
  html: string;
  failureSummary?: string;
  any?: Array<{
    id: string;
    message: string;
    data?: unknown;
  }>;
}

interface AxeViolation {
  id: string;
  impact?: string | null;
  help: string;
  nodes: AxeRuleNode[];
}

function summarizeViolation(violation: AxeViolation) {
  return {
    id: violation.id,
    impact: violation.impact,
    help: violation.help,
    nodes: violation.nodes.map((node) => ({
      target: node.target,
      html: node.html,
      messages: node.any?.map((check) => ({
        id: check.id,
        message: check.message,
        data: check.data,
      })),
      failureSummary: node.failureSummary,
    })),
  };
}

export async function expectNoSeriousOrCriticalAxeViolations(
  page: Page,
  pathLabel: string,
  allowedViolationIDs: readonly string[] = [],
) {
  const results = await new AxeBuilder({ page }).analyze();
  const blocking = results.violations
    .filter(
      (violation) =>
        (violation.impact === "serious" || violation.impact === "critical") &&
        !allowedViolationIDs.includes(violation.id),
    )
    .map((violation) => summarizeViolation(violation as AxeViolation));

  expect(
    blocking,
    `serious/critical axe violations on ${pathLabel}:\n${JSON.stringify(
      blocking,
      null,
      2,
    )}`,
  ).toEqual([]);
}
