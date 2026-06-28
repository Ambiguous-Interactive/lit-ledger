import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const REPO_ROOT = resolve(__dirname, "..", "..", "..");
const SRC_ROOT = resolve(__dirname, "..");
const SKIP_DIRS = new Set([".cache", "build", "dist", "node_modules"]);

function listApplicationTypeScriptFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir)) {
    const abs = join(dir, entry);
    const stat = statSync(abs);
    if (stat.isDirectory()) {
      if (SKIP_DIRS.has(entry) || entry === "__tests__") {
        continue;
      }
      out.push(...listApplicationTypeScriptFiles(abs));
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

interface ThemeImports {
  callNames: Set<string>;
  namespaceNames: Set<string>;
}

function isThemesModuleSpecifier(value: string): boolean {
  return (
    value === "@/lib/themes" ||
    value === "./themes" ||
    value.endsWith("/lib/themes")
  );
}

function applyThemeImports(sourceFile: ts.SourceFile): ThemeImports {
  const callNames = new Set<string>();
  const namespaceNames = new Set<string>();
  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement)) {
      continue;
    }
    if (
      !ts.isStringLiteral(statement.moduleSpecifier) ||
      !isThemesModuleSpecifier(statement.moduleSpecifier.text)
    ) {
      continue;
    }
    const namedBindings = statement.importClause?.namedBindings;
    if (!namedBindings) {
      continue;
    }
    if (ts.isNamespaceImport(namedBindings)) {
      namespaceNames.add(namedBindings.name.text);
      continue;
    }
    if (!ts.isNamedImports(namedBindings)) {
      continue;
    }
    for (const element of namedBindings.elements) {
      const importedName = element.propertyName?.text ?? element.name.text;
      if (importedName === "applyTheme") {
        callNames.add(element.name.text);
      }
    }
  }
  return { callNames, namespaceNames };
}

function colorOnlyApplyThemeCalls(
  sourceFile: ts.SourceFile,
  repoRel: string,
): string[] {
  const { callNames, namespaceNames } = applyThemeImports(sourceFile);
  if (callNames.size === 0 && namespaceNames.size === 0) {
    return [];
  }

  const violations: string[] = [];
  const visit = (node: ts.Node) => {
    if (!ts.isCallExpression(node)) {
      ts.forEachChild(node, visit);
      return;
    }

    const omitsAppearance =
      node.arguments.length < 2 ||
      isExplicitUndefinedExpression(node.arguments[1]);
    if (!omitsAppearance) {
      ts.forEachChild(node, visit);
      return;
    }

    const expression = node.expression;
    const callsApplyTheme =
      (ts.isIdentifier(expression) && callNames.has(expression.text)) ||
      (ts.isPropertyAccessExpression(expression) &&
        expression.name.text === "applyTheme" &&
        ts.isIdentifier(expression.expression) &&
        namespaceNames.has(expression.expression.text));

    if (callsApplyTheme) {
      const { line, character } = sourceFile.getLineAndCharacterOfPosition(
        node.getStart(sourceFile),
      );
      violations.push(`${repoRel}:${line + 1}:${character + 1}`);
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return violations;
}

function isExplicitUndefinedExpression(expression: ts.Expression): boolean {
  if (ts.isIdentifier(expression)) {
    return expression.text === "undefined";
  }
  if (ts.isVoidExpression(expression)) {
    return true;
  }
  if (ts.isParenthesizedExpression(expression)) {
    return isExplicitUndefinedExpression(expression.expression);
  }
  if (
    ts.isAsExpression(expression) ||
    ts.isTypeAssertionExpression(expression) ||
    ts.isSatisfiesExpression(expression) ||
    ts.isNonNullExpression(expression)
  ) {
    return isExplicitUndefinedExpression(expression.expression);
  }
  return false;
}

describe("theme application contract", () => {
  it("detects applyTheme calls that omit an explicit appearance", () => {
    const sourceFile = ts.createSourceFile(
      "sample.tsx",
      `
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
      `,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TSX,
    );

    expect(colorOnlyApplyThemeCalls(sourceFile, "sample.tsx")).toEqual([
      "sample.tsx:4:9",
      "sample.tsx:5:9",
      "sample.tsx:6:9",
      "sample.tsx:8:9",
      "sample.tsx:9:9",
      "sample.tsx:10:9",
      "sample.tsx:11:9",
    ]);
  });

  it("keeps application applyTheme calls explicit about appearance", () => {
    const violations: string[] = [];
    for (const abs of listApplicationTypeScriptFiles(SRC_ROOT)) {
      const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
      const source = readFileSync(abs, "utf8");
      if (!source.includes("applyTheme") || !source.includes("themes")) {
        continue;
      }
      const sourceFile = ts.createSourceFile(
        abs,
        source,
        ts.ScriptTarget.Latest,
        true,
        abs.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
      );
      violations.push(...colorOnlyApplyThemeCalls(sourceFile, repoRel));
    }

    expect(violations.sort()).toEqual([]);
  });
});
