import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const REPO_ROOT = resolve(__dirname, "..", "..", "..");
const SRC_ROOT = resolve(__dirname, "..");
const POINTER_EVENTS = new Set(["mousedown", "pointerdown"]);
const SKIP_DIRS = new Set([".cache", "build", "dist", "node_modules"]);
const sourceSweepTimeoutMs = 60_000;

function listTypeScriptFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir)) {
    const abs = join(dir, entry);
    const stat = statSync(abs);
    if (stat.isDirectory()) {
      if (SKIP_DIRS.has(entry) || entry === "__tests__") {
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

function callMethodName(call: ts.CallExpression): string | undefined {
  const expression = call.expression;
  return ts.isPropertyAccessExpression(expression)
    ? expression.name.text
    : undefined;
}

function functionBodyOf(node: ts.Node): ts.Node | undefined {
  if (ts.isFunctionDeclaration(node)) {
    return node.body;
  }
  if (ts.isVariableDeclaration(node) && node.initializer) {
    if (
      ts.isArrowFunction(node.initializer) ||
      ts.isFunctionExpression(node.initializer)
    ) {
      return node.initializer.body;
    }
    if (
      ts.isCallExpression(node.initializer) &&
      node.initializer.arguments.length > 0
    ) {
      return functionBodyOf(node.initializer.arguments[0]);
    }
  }
  if (ts.isArrowFunction(node) || ts.isFunctionExpression(node)) {
    return node.body;
  }
  return undefined;
}

function containsContainmentCheck(node: ts.Node): boolean {
  let found = false;
  const visit = (child: ts.Node) => {
    if (found) {
      return;
    }
    if (ts.isCallExpression(child) && callMethodName(child) === "contains") {
      found = true;
      return;
    }
    ts.forEachChild(child, visit);
  };
  visit(node);
  return found;
}

function containsDismissCall(node: ts.Node): boolean {
  let found = false;
  const visit = (child: ts.Node) => {
    if (found) {
      return;
    }
    if (ts.isCallExpression(child)) {
      const expression = child.expression;
      const method = callMethodName(child);
      if (ts.isIdentifier(expression)) {
        const name = expression.text.toLowerCase();
        if (
          name.includes("close") ||
          name.includes("dismiss") ||
          name === "setopen" ||
          name === "setisopen"
        ) {
          found = true;
          return;
        }
      }
      if (method) {
        const name = method.toLowerCase();
        if (name.includes("close") || name.includes("dismiss")) {
          found = true;
          return;
        }
      }
    }
    ts.forEachChild(child, visit);
  };
  visit(node);
  return found;
}

function containsForbiddenPointerDismissSideEffect(node: ts.Node): boolean {
  let forbidden = false;
  const visit = (child: ts.Node) => {
    if (forbidden) {
      return;
    }
    if (ts.isCallExpression(child)) {
      const method = callMethodName(child);
      if (method === "preventDefault" || method === "focus") {
        forbidden = true;
        return;
      }
    }
    ts.forEachChild(child, visit);
  };
  visit(node);
  return forbidden;
}

function collectFunctionLikeDeclarations(
  sourceFile: ts.SourceFile,
): Map<string, ts.Node[]> {
  const declarations = new Map<string, ts.Node[]>();
  const append = (name: string, node: ts.Node) => {
    const nodes = declarations.get(name) ?? [];
    nodes.push(node);
    declarations.set(name, nodes);
  };
  const visit = (node: ts.Node) => {
    if (ts.isFunctionDeclaration(node) && node.name) {
      append(node.name.text, node);
    }
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name)) {
      append(node.name.text, node);
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  for (const nodes of declarations.values()) {
    nodes.sort((a, b) => a.getStart(sourceFile) - b.getStart(sourceFile));
  }
  return declarations;
}

function resolveHandlerBody(
  sourceFile: ts.SourceFile,
  handler: ts.Expression,
  declarations: Map<string, ts.Node[]>,
): ts.Node | undefined {
  const inlineBody = functionBodyOf(handler);
  if (inlineBody) {
    return inlineBody;
  }
  if (!ts.isIdentifier(handler)) {
    return undefined;
  }
  const candidates = declarations.get(handler.text) ?? [];
  const callStart = handler.getStart(sourceFile);
  const nearest = candidates
    .filter((node) => node.getStart(sourceFile) < callStart)
    .at(-1);
  return nearest ? functionBodyOf(nearest) : undefined;
}

function documentPointerDismissViolations(
  sourceFile: ts.SourceFile,
  repoRel: string,
): string[] {
  const violations: string[] = [];
  const declarations = collectFunctionLikeDeclarations(sourceFile);
  const appendViolation = (node: ts.Node, eventName: string) => {
    const { line, character } = sourceFile.getLineAndCharacterOfPosition(
      node.getStart(sourceFile),
    );
    violations.push(
      `${repoRel}:${line + 1}:${character + 1}: document ${eventName} handler must not call preventDefault() or focus(); let the outside target receive the pointer interaction`,
    );
  };

  const visit = (node: ts.Node) => {
    if (
      ts.isCallExpression(node) &&
      ts.isPropertyAccessExpression(node.expression) &&
      ts.isIdentifier(node.expression.expression) &&
      node.expression.expression.text === "document" &&
      node.expression.name.text === "addEventListener"
    ) {
      const [eventArg, handlerArg] = node.arguments;
      if (
        eventArg &&
        ts.isStringLiteral(eventArg) &&
        POINTER_EVENTS.has(eventArg.text) &&
        handlerArg
      ) {
        const body = resolveHandlerBody(sourceFile, handlerArg, declarations);
        if (
          body &&
          containsContainmentCheck(body) &&
          containsDismissCall(body) &&
          containsForbiddenPointerDismissSideEffect(body)
        ) {
          appendViolation(node, eventArg.text);
        }
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return violations;
}

describe("outside pointer dismissal contract", () => {
  it("detects document pointer handlers that steal the outside interaction", () => {
    const sourceFile = ts.createSourceFile(
      "sample.tsx",
      `
        const bad = (event: MouseEvent) => {
          if (!contentRef.current?.contains(event.target as Node)) {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus();
          }
        };
        document.addEventListener("mousedown", bad);
        document.addEventListener("pointerdown", () => setOpen(false));
      `,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TSX,
    );

    const violations = documentPointerDismissViolations(
      sourceFile,
      "sample.tsx",
    );
    expect(violations).toHaveLength(1);
    expect(violations[0]).toContain("mousedown");
  });

  it("allows unrelated document pointer handlers", () => {
    const sourceFile = ts.createSourceFile(
      "sample.tsx",
      `
        document.addEventListener("click", (event) => {
          event.preventDefault();
        });
        const onDragPointerDown = (event: PointerEvent) => {
          event.preventDefault();
        };
        document.addEventListener("pointerdown", onDragPointerDown);
        document.addEventListener("mousedown", (event) => {
          if (!surface.contains(event.target as Node)) {
            event.preventDefault();
            inputRef.current?.focus();
          }
        });
      `,
      ts.ScriptTarget.Latest,
      true,
      ts.ScriptKind.TSX,
    );

    expect(documentPointerDismissViolations(sourceFile, "sample.tsx")).toEqual(
      [],
    );
  });

  it(
    "keeps document pointer dismissal passive in frontend source",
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
        violations.push(
          ...documentPointerDismissViolations(sourceFile, repoRel),
        );
      }

      expect(violations.sort()).toEqual([]);
    },
    sourceSweepTimeoutMs,
  );
});
