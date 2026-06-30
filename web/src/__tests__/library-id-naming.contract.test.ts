import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const REPO_ROOT = resolve(__dirname, "..", "..", "..");
const SRC_ROOT = resolve(__dirname, "..");
const SKIP_DIRS = new Set([".cache", "build", "dist", "node_modules"]);
const sourceSweepTimeoutMs = 60_000;

function listTypeScriptFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir)) {
    const abs = join(dir, entry);
    const stat = statSync(abs);
    if (stat.isDirectory()) {
      if (SKIP_DIRS.has(entry)) {
        continue;
      }
      out.push(...listTypeScriptFiles(abs));
      continue;
    }
    if (!stat.isFile()) {
      continue;
    }
    if (entry.endsWith(".ts") || entry.endsWith(".tsx")) {
      out.push(abs);
    }
  }
  return out;
}

function libraryIdAcronymViolations(
  sourceFile: ts.SourceFile,
  repoRel: string,
): string[] {
  const violations: string[] = [];
  const appendViolation = (node: ts.Node, name: string) => {
    const { line, character } = sourceFile.getLineAndCharacterOfPosition(
      node.getStart(sourceFile),
    );
    violations.push(`${repoRel}:${line + 1}:${character + 1}: ${name}`);
  };
  const visit = (node: ts.Node) => {
    if (ts.isIdentifier(node) && /[Ll]ibraryIDs?$/.test(node.text)) {
      appendViolation(node, node.text);
    }
    if (
      ts.isPropertyAssignment(node) &&
      ts.isStringLiteral(node.name) &&
      /[Ll]ibraryIDs?$/.test(node.name.text)
    ) {
      appendViolation(node.name, node.name.text);
    }
    if (
      ts.isElementAccessExpression(node) &&
      ts.isStringLiteral(node.argumentExpression) &&
      /[Ll]ibraryIDs?$/.test(node.argumentExpression.text)
    ) {
      appendViolation(node.argumentExpression, node.argumentExpression.text);
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return violations;
}

describe("library id naming contract", () => {
  it("detects library identifier acronym casing", () => {
    const sourceFile = ts.createSourceFile(
      "sample.tsx",
      `
        const libraryID = 1;
        const selectedLibraryID = libraryID;
        const targetLibraryId = selectedLibraryID;
        const payload = { "libraryID": targetLibraryId };
        payload["libraryID"] = 2;
      `,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TSX,
    );

    const violations = libraryIdAcronymViolations(sourceFile, "sample.tsx");
    expect(violations).toHaveLength(6);
    expect(violations.join("\n")).toContain("libraryID");
    expect(violations.join("\n")).toContain("selectedLibraryID");
  });

  it(
    "uses lower-camel libraryId identifiers in frontend source",
    () => {
      const violations: string[] = [];
      for (const abs of listTypeScriptFiles(SRC_ROOT)) {
        const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
        const sourceFile = ts.createSourceFile(
          abs,
          readFileSync(abs, "utf8"),
          ts.ScriptTarget.Latest,
          true,
          abs.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
        );
        violations.push(...libraryIdAcronymViolations(sourceFile, repoRel));
      }

      expect(violations.sort()).toEqual([]);
    },
    sourceSweepTimeoutMs,
  );
});
