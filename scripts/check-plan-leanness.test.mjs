#!/usr/bin/env node
// Tests for scripts/check-plan-leanness.mjs.
import assert from "node:assert/strict";
import test from "node:test";

import {
  DEFAULT_MAX_LINES,
  MAX_BULLET_BODY_LINES,
  annotateLines,
  bulletBodies,
  parseArgs,
  validatePlan,
} from "./check-plan-leanness.mjs";
import {
  exportNotApplicableMessage,
  isPublicExportRun,
} from "./lib/public-export-context.mjs";

const POINTERS = `
Completed work is logged in progress/session-NNN-*.md and CHANGELOG.md.
Durable agent context lives in .llm/context.md.
`;

const leanPlan = `# Plan
${POINTERS}
## Open Work

- [ ] Implement the local storage provider for dev/single-node.
      Acceptance: uploads round-trip through the provider interface.
- [ ] Add quotas and upload size limits per server/library role.
`;

const findingsFor = (content, opts) =>
  validatePlan(content, opts).map((finding) => finding.toLowerCase());

const hasFinding = (content, needle, opts) =>
  findingsFor(content, opts).some((finding) => finding.includes(needle));

test("a lean forward-looking plan passes", () => {
  assert.deepEqual(validatePlan(leanPlan), []);
});

test("completed checkbox items are rejected", () => {
  const content = leanPlan.replace(
    "- [ ] Add quotas",
    "- [x] Shipped the thing\n- [ ] Add quotas",
  );
  assert.ok(hasFinding(content, "completed '- [x]' item"));
});

test("completed items are detected case-insensitively and for any bullet marker", () => {
  for (const bullet of ["- [x]", "- [X]", "* [x]", "+ [x]"]) {
    const content = `${leanPlan}\n${bullet} Shipped the thing\n`;
    assert.ok(
      hasFinding(content, "completed '- [x]' item"),
      `expected ${bullet} to be flagged`,
    );
  }
});

test("open items are never flagged as completed", () => {
  const content = `${leanPlan}\n- [ ] Still open\n`;
  assert.ok(!hasFinding(content, "completed '- [x]' item"));
});

test("completion-evidence markers are rejected", () => {
  const content = `${leanPlan}\n- [ ] Add quotas. ✅ Implemented in internal/storage.\n`;
  assert.ok(hasFinding(content, "completion evidence"));
});

test("retrospective session-log sections are rejected", () => {
  for (const heading of [
    "## Current Milestone Progress",
    "## Completed Work",
    "## Recently Completed",
    "## Session Log",
    "### Work Log",
  ]) {
    const content = `${leanPlan}\n${heading}\n\n- [ ] leftover\n`;
    assert.ok(
      hasFinding(content, "retrospective session-log section"),
      `expected ${heading} to be flagged`,
    );
  }
});

test("a forward-looking heading that merely contains a keyword is not flagged", () => {
  const content = `${leanPlan}\n## Done Criteria Are Defined Per Phase\n\n- [ ] leftover\n`;
  // "Done" only matches as a leading word boundary token, which this heading is.
  // Guard the inverse case that must stay clean:
  const safe = `${leanPlan}\n## Definition Of Done\n\n- [ ] leftover\n`;
  assert.ok(!hasFinding(safe, "retrospective session-log section"));
  assert.ok(hasFinding(content, "retrospective session-log section"));
});

test("oversized bullet bodies are rejected and sized in the message", () => {
  const body = Array.from(
    { length: MAX_BULLET_BODY_LINES + 3 },
    (_, index) => `      continuation line ${index}`,
  ).join("\n");
  const content = `${leanPlan}\n- [ ] Implement a thing.\n${body}\n`;
  const finding = validatePlan(content).find((entry) =>
    entry.includes("bullet body"),
  );
  assert.ok(finding);
  assert.match(
    finding,
    new RegExp(
      `bullet body is ${MAX_BULLET_BODY_LINES + 3} lines \\(max ${MAX_BULLET_BODY_LINES}\\)`,
    ),
  );
});

test("a bullet body exactly at the limit passes", () => {
  const body = Array.from(
    { length: MAX_BULLET_BODY_LINES },
    (_, index) => `      continuation line ${index}`,
  ).join("\n");
  const content = `${leanPlan}\n- [ ] Implement a thing.\n${body}\n`;
  assert.ok(!hasFinding(content, "bullet body"));
});

test("nested bullets reset the body counter instead of accumulating", () => {
  const nested = Array.from(
    { length: MAX_BULLET_BODY_LINES + 5 },
    (_, index) => `  - [ ] sub item ${index}`,
  ).join("\n");
  const content = `${leanPlan}\n- [ ] Parent item.\n${nested}\n`;
  assert.ok(!hasFinding(content, "bullet body"));
});

test("fenced code blocks are exempt from prose rules", () => {
  const body = Array.from(
    { length: MAX_BULLET_BODY_LINES + 5 },
    (_, index) => `line ${index}`,
  ).join("\n");
  const content = `${leanPlan}\n\`\`\`markdown\n- [x] example of a completed item ✅\n${body}\n\`\`\`\n`;
  assert.deepEqual(validatePlan(content), []);
});

test("tilde fences are also exempt", () => {
  const content = `${leanPlan}\n~~~markdown\n- [x] example ✅\n~~~\n`;
  assert.deepEqual(validatePlan(content), []);
});

test("content after a closed fence is checked again", () => {
  const content = `${leanPlan}\n\`\`\`text\nignored\n\`\`\`\n\n- [x] Shipped the thing\n`;
  assert.ok(hasFinding(content, "completed '- [x]' item"));
});

test("each required delegation pointer is enforced", () => {
  for (const [pointer, needle] of [
    ["progress/session-NNN-*.md", "progress/ session logs"],
    [".llm/context.md", ".llm agent context"],
    ["CHANGELOG.md", "changelog.md"],
  ]) {
    const content = leanPlan.replace(pointer, "removed");
    assert.ok(
      hasFinding(content, needle.toLowerCase()),
      `expected a finding for missing ${pointer}`,
    );
  }
});

test("the line budget is enforced and reports the real size", () => {
  const filler = Array.from({ length: 30 }, () => "- [ ] work item").join("\n");
  const content = `${leanPlan}\n${filler}\n`;
  const finding = validatePlan(content, { maxLines: 10 }).find((entry) =>
    entry.includes("line budget"),
  );
  assert.ok(finding);
  assert.match(finding, /PLAN\.md is \d+ lines, over the 10-line budget/);
});

test("a trailing newline does not inflate the measured line count", () => {
  const withoutTrailing = "# Plan\n- [ ] one";
  const withTrailing = `${withoutTrailing}\n`;
  const size = (content) =>
    validatePlan(content, { maxLines: 1 })
      .find((entry) => entry.includes("line budget"))
      .match(/is (\d+) lines/)[1];
  assert.equal(size(withTrailing), size(withoutTrailing));
  assert.equal(size(withTrailing), "2");
});

test("findings are truncated per rule so output stays readable", () => {
  const many = Array.from({ length: 50 }, () => "- [x] done").join("\n");
  const findings = validatePlan(`${leanPlan}\n${many}\n`);
  const completed = findings.filter(
    (entry) => entry.includes("[x]") || entry.includes("more"),
  );
  assert.ok(completed.some((entry) => /\.\.\. and \d+ more/.test(entry)));
  assert.ok(
    findings.filter((entry) => entry.includes("completed '- [x]' item"))
      .length <= 8,
  );
});

test("annotateLines marks fenced regions and numbers lines from one", () => {
  const annotated = annotateLines("a\n```\nb\n```\nc");
  assert.deepEqual(
    annotated.map(({ number, fenced }) => [number, fenced]),
    [
      [1, false],
      [2, true],
      [3, true],
      [4, true],
      [5, false],
    ],
  );
});

test("bulletBodies attributes continuation lines to the correct bullet", () => {
  const bodies = bulletBodies(
    annotateLines("- one\n  cont\n  cont\n\n- two\n  cont\n"),
  );
  assert.deepEqual(
    bodies.map(({ startLine, bodyLines }) => [startLine, bodyLines]),
    [
      [1, 2],
      [5, 1],
    ],
  );
});

test("table rows do not count as bullet bodies", () => {
  const bodies = bulletBodies(
    annotateLines("- item\n| a | b |\n| - | - |\n| c | d |\n"),
  );
  assert.deepEqual(bodies, [{ startLine: 1, text: "- item", bodyLines: 0 }]);
});

test("parseArgs defaults, overrides, and rejects bad input", () => {
  assert.deepEqual(parseArgs([]), {
    file: "PLAN.md",
    maxLines: DEFAULT_MAX_LINES,
  });
  assert.deepEqual(parseArgs(["--file=other.md", "--max-lines=42"]), {
    file: "other.md",
    maxLines: 42,
  });
  assert.equal(parseArgs(["--help"]).help, true);
  for (const bad of ["--max-lines=0", "--max-lines=-5", "--max-lines=x", "--max-lines=1.5"]) {
    assert.throws(() => parseArgs([bad]), /invalid --max-lines/);
  }
  assert.throws(() => parseArgs(["--nope"]), /unknown argument/);
});

test("the real PLAN.md satisfies the contract", async (t) => {
  const { existsSync } = await import("node:fs");
  const { readFile } = await import("node:fs/promises");
  const { dirname, resolve } = await import("node:path");
  const { fileURLToPath } = await import("node:url");
  const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
  const targetPath = resolve(repoRoot, "PLAN.md");
  if (!existsSync(targetPath)) {
    if (isPublicExportRun()) {
      // The public export excludes PLAN.md, so the export tree runs this
      // suite without the file; the guard itself reports not-applicable
      // there (see main()).
      t.skip("PLAN.md is not part of this tree");
      return;
    }
    // A normal checkout must always carry PLAN.md; deleting it is a
    // regression this test has to catch, not skip.
    assert.fail(
      "PLAN.md is missing from the checkout; the leanness contract has no target",
    );
  }
  const content = await readFile(targetPath, "utf8");
  assert.deepEqual(validatePlan(content), []);
});

test("export context is detected only through the export variable", () => {
  assert.equal(isPublicExportRun({}), false);
  assert.equal(isPublicExportRun({ LIT_LEDGER_PUBLIC_EXPORT: "1" }), true);
  assert.equal(isPublicExportRun({ LIT_LEDGER_PUBLIC_EXPORT: "0" }), false);
  assert.equal(isPublicExportRun({ LIT_LEDGER_PUBLIC_EXPORT: "yes" }), false);
});

test("the not-applicable message names the absent file", () => {
  assert.match(exportNotApplicableMessage("PLAN.md"), /^PLAN\.md /);
});
