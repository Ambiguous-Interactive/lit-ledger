import { readFileSync } from "node:fs";
import { relative, resolve } from "node:path";
import { type ESTree, Visitor } from "rolldown/utils";
import { describe, expect, it } from "vitest";

import {
  listTypeScriptFiles,
  parseSource,
  sourceLocation,
  sourceRoot,
} from "@/test/source-contracts";

const REPO_ROOT = resolve(sourceRoot, "..", "..");

function isThemesModuleSpecifier(value: string): boolean {
  return (
    value === "@/lib/themes" ||
    value === "./themes" ||
    value.endsWith("/lib/themes")
  );
}

function colorOnlyApplyThemeCalls(source: string, repoRel: string): string[] {
  const program = parseSource(repoRel, source);
  const callNames = new Set<string>();
  const namespaceNames = new Set<string>();
  for (const statement of program.body) {
    if (
      statement.type !== "ImportDeclaration" ||
      !isThemesModuleSpecifier(statement.source.value)
    ) {
      continue;
    }
    for (const specifier of statement.specifiers) {
      if (specifier.type === "ImportNamespaceSpecifier") {
        namespaceNames.add(specifier.local.name);
      }
      if (specifier.type === "ImportSpecifier") {
        const imported = specifier.imported;
        const name =
          imported.type === "Identifier" ? imported.name : imported.value;
        if (name === "applyTheme") {
          callNames.add(specifier.local.name);
        }
      }
    }
  }
  if (callNames.size === 0 && namespaceNames.size === 0) {
    return [];
  }

  const violations: string[] = [];
  new Visitor({
    CallExpression(node) {
      const { callee } = node;
      const callsApplyTheme =
        (callee.type === "Identifier" && callNames.has(callee.name)) ||
        (callee.type === "MemberExpression" &&
          !callee.computed &&
          callee.property.type === "Identifier" &&
          callee.property.name === "applyTheme" &&
          callee.object.type === "Identifier" &&
          namespaceNames.has(callee.object.name));
      const appearance = node.arguments[1];
      if (callsApplyTheme && (!appearance || isExplicitUndefined(appearance))) {
        violations.push(sourceLocation(repoRel, source, node.start));
      }
    },
  }).visit(program);
  return violations;
}

function isExplicitUndefined(expression: ESTree.Argument): boolean {
  switch (expression.type) {
    case "Identifier":
      return expression.name === "undefined";
    case "UnaryExpression":
      return expression.operator === "void";
    case "ParenthesizedExpression":
    case "TSAsExpression":
    case "TSTypeAssertion":
    case "TSSatisfiesExpression":
    case "TSNonNullExpression":
      return isExplicitUndefined(expression.expression);
    default:
      return false;
  }
}

describe("theme application contract", () => {
  it("detects applyTheme calls that omit an explicit appearance", () => {
    const source = `
        import * as themes from "../lib/themes";
        import { applyTheme, applyTheme as setTheme } from "@/lib/themes";
        applyTheme(colors);
        setTheme(colors);
        themes.applyTheme(colors);
        applyTheme(colors, theme.appearance);
        setTheme(colors, undefined);
        applyTheme(colors, void 0);
        setTheme(colors, undefined as ThemeAppearance | undefined);
        themes.applyTheme(colors, (undefined));
        themes.applyTheme(colors, theme.appearance);
        themes?.applyTheme(colors, undefined!);
        setTheme(colors, undefined satisfies undefined);
        themes["applyTheme"](colors, undefined);
      `;

    expect(colorOnlyApplyThemeCalls(source, "sample.tsx")).toEqual([
      "sample.tsx:4:9",
      "sample.tsx:5:9",
      "sample.tsx:6:9",
      "sample.tsx:8:9",
      "sample.tsx:9:9",
      "sample.tsx:10:9",
      "sample.tsx:11:9",
      "sample.tsx:13:9",
      "sample.tsx:14:9",
    ]);
  });

  it("keeps application applyTheme calls explicit about appearance", () => {
    const violations: string[] = [];
    for (const abs of listTypeScriptFiles(sourceRoot)) {
      const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
      const source = readFileSync(abs, "utf8");
      if (!source.includes("applyTheme") || !source.includes("themes")) {
        continue;
      }
      violations.push(...colorOnlyApplyThemeCalls(source, repoRel));
    }

    expect(violations.sort()).toEqual([]);
  });
});
