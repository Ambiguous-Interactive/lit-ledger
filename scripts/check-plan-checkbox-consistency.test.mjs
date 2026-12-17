#!/usr/bin/env node
// Tests for scripts/check-plan-checkbox-consistency.mjs.
// Style mirrors scripts/api-client-required-headers.test.mjs (node:test +
// node:assert/strict + child_process.spawnSync against the linter script).
import { spawnSync } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import assert from "node:assert/strict";

const here = dirname(fileURLToPath(import.meta.url));
const linterPath = resolve(here, "check-plan-checkbox-consistency.mjs");

async function withFixture(content, fn) {
  const dir = await mkdtemp(join(tmpdir(), "plan-checkbox-"));
  const file = join(dir, "fixture.md");
  await writeFile(file, content, "utf8");
  try {
    return await fn({ dir, file });
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

function runLinter(file, extraArgs = [], extraEnv = {}) {
  const fileArg = file === null ? [] : [`--file=${file}`];
  const result = spawnSync("node", [linterPath, ...fileArg, ...extraArgs], {
    env: { ...process.env, ...extraEnv },
    encoding: "utf8",
  });
  return {
    status: result.status,
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
  };
}

test("Class A: parent[x] with unchecked child → warns; lenient exits 0; strict exits 1", async () => {
  const content = [
    "- [x] Parent task:",
    "  - [x] First child done.",
    "  - [ ] Second child still pending.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const lenient = runLinter(file);
    assert.equal(lenient.status, 0, `lenient stderr: ${lenient.stderr}`);
    assert.match(lenient.stderr, /\[A\] parent \[x\] "Parent task:"/);
    assert.match(lenient.stderr, /unfinished descendant \(unchecked\)/);

    const strict = runLinter(file, ["--strict"]);
    assert.equal(strict.status, 1);
    assert.match(strict.stderr, /Exiting 1 \(--strict\)/);
  });
});

test("Class A: parent[x] with no-checkbox child (within mixed sibling group) → warns", async () => {
  const content = [
    "- [x] Parent task:",
    "  - [x] First child done.",
    "  - Plain prose child without checkbox.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[A\] parent \[x\]/);
    assert.match(out.stderr, /no-checkbox/);
  });
});

test("Class A: parent[x] with deferred-text child → warns even when child is itself checked", async () => {
  const content = [
    "- [x] Parent task:",
    "  - [x] First child done.",
    "  - [x] Second child shipped, but the rest is deferred to Phase 6.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[A\] parent \[x\]/);
    assert.match(out.stderr, /deferred-body/);
  });
});

test("Class A: walks grandchildren — [x] → plain → [ ] grandchild reports one finding", async () => {
  const content = [
    "- [x] Parent task:",
    "  - Intermediate group:",
    "    - [ ] Deferred grandchild.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0, `stderr: ${out.stderr}`);
    const matches = out.stderr.match(/\[A\] parent \[x\]/g) ?? [];
    assert.equal(
      matches.length,
      1,
      `expected exactly 1 Class A finding, got ${matches.length}`,
    );
    assert.match(out.stderr, /Deferred grandchild/);
    assert.match(out.stderr, /unchecked/);
  });
});

test("Class A: nearest-ancestor attribution — nested [x] doesn't double-report", async () => {
  const content = [
    "- [x] Outer:",
    "  - [x] Inner:",
    "    - [ ] Pending leaf.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    // Only the inner [x] should be credited, not the outer one too.
    const matches = out.stderr.match(/\[A\] parent \[x\]/g) ?? [];
    assert.equal(matches.length, 1);
    assert.match(out.stderr, /"Inner:"/);
  });
});

test("Class B: [x] body with (Deferred ...) parenthetical → warns", async () => {
  const content = ["- [x] Foo (Deferred until later)", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[B\] checked item body says/);
  });
});

test("Class B: [x] body with TODO(LATER) marker → warns", async () => {
  const content = ["- [x] Foo. TODO(LATER) ship piece B.", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[B\] checked item body says/);
    assert.match(out.stderr, /TODO\(/);
  });
});

test("Class B: [x] body with 'remains Phase 7 work' → warns", async () => {
  const content = ["- [x] Foo. remains Phase 7 work.", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[B\]/);
    assert.match(out.stderr, /remains Phase 7/);
  });
});

test("Class B false-positive guard: 'Deferred' inside backticks does NOT warn", async () => {
  const content = [
    "- [x] Foo. Quoting prior text: `Deferred` — handled in earlier PR.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[B\]/);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

// Parameterized: every DEFERRAL_PATTERNS entry must individually trigger Class B.
// Drive the table by re-importing the module so changes to the list stay in sync.
test("Class B: every DEFERRAL_PATTERNS entry triggers on its sample body", async (t) => {
  const mod = await import(linterPath);
  assert.ok(Array.isArray(mod.__DEFERRAL_PATTERNS__));
  assert.ok(mod.__DEFERRAL_PATTERNS__.length >= 10);
  for (const entry of mod.__DEFERRAL_PATTERNS__) {
    await t.test(`pattern ${entry.name}`, async () => {
      // Sanity: the regex's own sample must self-match (catches typos).
      assert.match(
        entry.sample,
        entry.re,
        `regex ${entry.name} must match its sample`,
      );
      const content = `- [x] ${entry.sample}\n`;
      await withFixture(content, async ({ file }) => {
        const out = runLinter(file);
        assert.equal(out.status, 0, `lenient stderr: ${out.stderr}`);
        assert.match(
          out.stderr,
          /\[B\]/,
          `pattern ${entry.name} did not fire on sample`,
        );
      });
    });
  }
});

test("Class C: plain parent with only-checked descendants → warns", async () => {
  const content = [
    "- Add rate limits:",
    "  - [x] Invite redemption + bootstrap rate limits.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[C\] plain bullet "Add rate limits:"/);
  });
});

test("Class C false-positive guard: plain parent with mixed [x]/[ ] descendants does NOT warn", async () => {
  const content = [
    "- Section heading with in-progress work:",
    "  - [x] First piece shipped.",
    "  - [ ] Second piece pending.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[C\]/);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

test("Class D: sibling-style mixing flags plain bullets", async () => {
  const content = [
    "- [x] First done.",
    "- Plain pending task without checkbox.",
    "- [x] Third done.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[D\] sibling at indent=0/);
    assert.match(out.stderr, /Plain pending task/);
  });
});

test("Class D: group-label exclusion — plain bullet ending with ':' and having children is NOT flagged", async () => {
  const content = [
    "- [x] First sibling done.",
    "- Group label with children:",
    "  - [x] Child one done.",
    "  - [ ] Child two pending.",
    "- [x] Third sibling done.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[D\]/);
  });
});

test("Class D: heading interrupts the run — siblings across the heading are NOT mixed", async () => {
  const content = [
    "- [x] First in group A.",
    "",
    "### Heading",
    "",
    "- Plain bullet in group B.",
    "- Another plain bullet in group B.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[D\]/);
  });
});

test("Class D: CRLF-encoded fixture still detects mixing (CRLF normalization works)", async () => {
  // Write with raw \r\n so the bullet regex would silently fail without
  // line-ending normalization.
  await withFixture("", async ({ file }) => {
    await writeFile(file, "- [x] Parent\r\n  - [ ] Pending child\r\n", "utf8");
    const out = runLinter(file);
    assert.equal(out.status, 0, `stderr: ${out.stderr}`);
    assert.match(out.stderr, /\[A\] parent \[x\]/);
  });
});

test("No-violation fixture (all consistent) → exits 0 with no warnings", async () => {
  const content = [
    "# Header",
    "",
    "- Prose bullet one.",
    "- Prose bullet two.",
    "",
    "## Subhead",
    "",
    "- [x] Task one done.",
    "  - [x] Sub-task one.",
    "  - [x] Sub-task two.",
    "- [ ] Task two pending.",
    "  - [ ] Sub-task A.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.equal(out.stderr.trim(), "");
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

test("Lenient mode always exits 0 even with multiple violations", async () => {
  const content = [
    "- [x] Parent A:",
    "  - [ ] Pending child.",
    "- [x] Parent B (Deferred reasons).",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /Found 2 warning\(s\)/);
    assert.match(out.stderr, /Exiting 0 \(lenient mode\)/);
  });
});

test("Strict mode exits 1 when there are findings and 0 when clean", async () => {
  const dirty = ["- [x] Parent (Deferred until later).", ""].join("\n");
  const clean = ["- [x] Parent fully done.", "  - [x] Child done.", ""].join(
    "\n",
  );
  await withFixture(dirty, async ({ file }) => {
    const out = runLinter(file, ["--strict"]);
    assert.equal(out.status, 1);
  });
  await withFixture(clean, async ({ file }) => {
    const out = runLinter(file, ["--strict"]);
    assert.equal(out.status, 0);
  });
});

test("Schema-fields false-positive: plain children under a checked 'Add X with fields:' parent do NOT warn", async () => {
  const content = [
    "- [x] Add users with profile fields:",
    "  - display name.",
    "  - email.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.equal(out.stderr.trim(), "", `unexpected stderr: ${out.stderr}`);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

test("GITHUB_STEP_SUMMARY env var: linter appends Markdown summary to that path", async () => {
  const content = ["- [x] Parent (Deferred until later).", ""].join("\n");
  await withFixture(content, async ({ dir, file }) => {
    const summaryPath = join(dir, "step-summary.md");
    await writeFile(summaryPath, "", "utf8");
    const out = runLinter(file, [], { GITHUB_STEP_SUMMARY: summaryPath });
    assert.equal(out.status, 0);
    const summaryBody = await readFile(summaryPath, "utf8");
    assert.match(summaryBody, /PLAN\.md checkbox-consistency linter/);
    assert.match(summaryBody, /Class B/);
    assert.match(summaryBody, /\| Line \| Message \|/);
  });
});

test("--report=<path> emits a structured JSON report with the expected schema fields", async () => {
  const content = ["- [x] Parent (Deferred until later).", ""].join("\n");
  await withFixture(content, async ({ dir, file }) => {
    const reportPath = join(dir, "report.json");
    const out = runLinter(file, [`--report=${reportPath}`]);
    assert.equal(out.status, 0);
    const parsed = JSON.parse(await readFile(reportPath, "utf8"));
    // Schema assertion.
    assert.ok(typeof parsed.file === "string");
    assert.ok(parsed.counts && typeof parsed.counts === "object");
    assert.equal(typeof parsed.counts.A, "number");
    assert.equal(typeof parsed.counts.B, "number");
    assert.equal(typeof parsed.counts.C, "number");
    assert.equal(typeof parsed.counts.D, "number");
    assert.equal(parsed.counts.B, 1);
    assert.equal(Array.isArray(parsed.findings), true);
    assert.equal(parsed.findings.length, 1);
    const finding = parsed.findings[0];
    assert.equal(finding.class, "B");
    assert.equal(typeof finding.line, "number");
    assert.match(finding.message, /\[B\]/);
    assert.ok(finding.context && typeof finding.context === "object");
  });
});

test("--help / -h prints the full docstring and exits 0", async () => {
  for (const flag of ["--help", "-h"]) {
    const out = runLinter(null, [flag]);
    assert.equal(out.status, 0);
    assert.match(out.stdout, /PLAN\.md checkbox-consistency linter/);
    assert.match(out.stdout, /Class B/);
    assert.match(out.stdout, /Exit codes/);
  }
});

test("Unknown argument exits 2 with a clear stderr message", async () => {
  const out = runLinter(null, ["--unknown-arg"]);
  assert.equal(out.status, 2);
  assert.match(out.stderr, /unknown argument/);
  assert.match(out.stderr, /try --help/);
});

test("Missing input file exits 2 with a clear error", async () => {
  // A missing temp path named PLAN.md pins the guard itself: without the
  // export signal even the guarded file must error, so removing
  // isPublicExportRun() from the exemption cannot pass silently.
  const missingPlan = join(
    tmpdir(),
    "plan-checkbox-source-context",
    "PLAN.md",
  );
  const out = runLinter(missingPlan, [], {
    // The export signal (set in the public repo's CI lanes) turns a
    // missing guarded file into not-applicable; the strict exit is the
    // source-context behavior, so pin it without the signal.
    LIT_LEDGER_PUBLIC_EXPORT: "",
  });
  assert.equal(out.status, 2);
  assert.match(out.stderr, /cannot read input file/);
  assert.match(out.stderr, /ENOENT/);
});

test("Missing PLAN.md under the export signal is not applicable", async () => {
  // The guarded file itself: the default target is the repo-root
  // PLAN.md the export manifest excludes, so its absence in the export
  // tree is the expected shape (exit 0).
  const out = runLinter(null, [], {
    LIT_LEDGER_PUBLIC_EXPORT: "1",
  });
  assert.equal(out.status, 0);
  assert.match(out.stderr, /PLAN\.md is not part of a public export tree/);
});

test("Missing custom --file input under the export signal stays an error", async () => {
  // The exemption concerns the excluded repo-root PLAN.md only: a
  // misspelled input and a different file that merely shares the name
  // must keep failing, exported tree or not.
  for (const custom of [
    "/nonexistent-plan-checkbox-fixture-path",
    join(tmpdir(), "plan-checkbox-custom-plan", "PLAN.md"),
  ]) {
    const out = runLinter(custom, [], {
      LIT_LEDGER_PUBLIC_EXPORT: "1",
    });
    assert.equal(out.status, 2, `custom input ${custom} must stay an error`);
    assert.match(out.stderr, /cannot read input file/);
    assert.match(out.stderr, /ENOENT/);
  }
});

test("Missing PLAN.md under the export signal writes the requested zero-finding report", async () => {
  const dir = await mkdtemp(join(tmpdir(), "plan-checkbox-export-report-"));
  const report = join(dir, "report.json");
  try {
    // Default target = the repo-root PLAN.md, absent in the export tree.
    const out = runLinter(null, [`--report=${report}`], {
      LIT_LEDGER_PUBLIC_EXPORT: "1",
    });
    assert.equal(out.status, 0);
    const parsed = JSON.parse(await readFile(report, "utf8"));
    assert.deepEqual(parsed.counts, { A: 0, B: 0, C: 0, D: 0 });
    assert.deepEqual(parsed.findings, []);
    assert.equal(parsed.exitCode, 0);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("Unwritable report directory exits 2", async () => {
  const content = ["- [x] Parent (Deferred until later).", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const badReport = "/nonexistent-dir-plan-checkbox/report.json";
    const out = runLinter(file, [`--report=${badReport}`]);
    assert.equal(out.status, 2);
    assert.match(out.stderr, /cannot write report file/);
  });
});

test("Empty input file exits 0 with a stderr note", async () => {
  await withFixture("", async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /input file is empty/);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

test("Tab-indented children parse correctly (continuation + child detection)", async () => {
  const content = [
    "- [x] Parent task:",
    "\t- [ ] Tab-indented pending child.",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[A\] parent \[x\]/);
    assert.match(out.stderr, /unchecked/);
  });
});

test("Asterisk-marker bullets ('* ') are recognized and Class A still fires", async () => {
  const content = ["* [x] Parent task:", "  * [ ] Pending child.", ""].join(
    "\n",
  );
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[A\] parent \[x\]/);
  });
});

test("Empty input + --report=PATH writes the stub report AND notes empty AND exits 0", async () => {
  await withFixture("", async ({ dir, file }) => {
    const reportPath = join(dir, "empty-report.json");
    const out = runLinter(file, [`--report=${reportPath}`]);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /input file is empty/);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
    const parsed = JSON.parse(await readFile(reportPath, "utf8"));
    assert.ok(typeof parsed.file === "string");
    assert.equal(parsed.exitCode, 0);
    assert.deepEqual(parsed.counts, { A: 0, B: 0, C: 0, D: 0 });
    assert.deepEqual(parsed.findings, []);
  });
});

test("Class B: 'not yet fully implemented' (adverb between yet and verb) → warns", async () => {
  const content = ["- [x] OIDC not yet fully implemented.", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[B\] checked item body says/);
    assert.match(out.stderr, /not yet fully implemented/);
  });
});

test("Class B false-positive guard: 'partial unique index' does NOT warn", async () => {
  const content = [
    "- [x] Migration adds a partial unique index on (email, tenant).",
    "",
  ].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[B\]/);
    assert.match(out.stdout, /ok \(0 checkbox-consistency warnings\)/);
  });
});

test("Class B: mid-line 'TODO:' inside a [x] body → warns (no line-start anchor)", async () => {
  const content = ["- [x] Foo shipped. TODO: revisit follow-up.", ""].join(
    "\n",
  );
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.match(out.stderr, /\[B\] checked item body says/);
    assert.match(out.stderr, /TODO:/);
  });
});

test("Class B: bare 'TODO' word with no colon/paren in [x] body → does NOT warn", async () => {
  // Regression guard: the todo-comment regex requires the colon so casual
  // word-usage of "TODO" in prose does not trigger a false positive.
  // TODO(LATER)-style callouts are covered by the sibling `todo-paren` entry.
  const content = ["- [x] this TODO statement is fine prose.", ""].join("\n");
  await withFixture(content, async ({ file }) => {
    const out = runLinter(file);
    assert.equal(out.status, 0);
    assert.doesNotMatch(out.stderr, /\[B\] checked item body says/);
  });
});

test("--help output contains an Examples section with at least two invocations", async () => {
  const out = spawnSync("node", [linterPath, "--help"], { encoding: "utf8" });
  assert.equal(out.status, 0);
  assert.match(out.stdout, /Examples:/);
  // Default invocation + an explicit --strict --report variant.
  assert.match(out.stdout, /check-plan-checkbox-consistency\.mjs\n/);
  assert.match(out.stdout, /--strict --report=/);
  assert.match(out.stdout, /make lint-plan-checkboxes/);
});
