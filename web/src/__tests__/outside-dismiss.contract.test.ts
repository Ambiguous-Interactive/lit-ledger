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
const POINTER_EVENTS = new Set(["mousedown", "pointerdown"]);
const sourceSweepTimeoutMs = 60_000;

type HandlerBody = ESTree.Expression | ESTree.FunctionBody;
interface HandlerDeclaration {
  start: number;
  body: HandlerBody | undefined;
}

function methodName({ callee }: ESTree.CallExpression): string | undefined {
  if (callee.type !== "MemberExpression" || callee.computed) {
    return undefined;
  }
  if (callee.property.type === "PrivateIdentifier") {
    return `#${callee.property.name}`;
  }
  return callee.property.name;
}

function inlineHandlerBody(
  node: ESTree.Argument | null | undefined,
): HandlerBody | undefined {
  if (
    node?.type === "ArrowFunctionExpression" ||
    node?.type === "FunctionExpression"
  ) {
    return node.body ?? undefined;
  }
  return undefined;
}

function documentPointerDismissViolations(
  source: string,
  repoRel: string,
): string[] {
  const calls: ESTree.CallExpression[] = [];
  const listeners: ESTree.CallExpression[] = [];
  const declarations = new Map<string, HandlerDeclaration[]>();
  function declare(name: string, start: number, body: HandlerBody | undefined) {
    const entries = declarations.get(name) ?? [];
    entries.push({ start, body });
    declarations.set(name, entries);
  }

  new Visitor({
    CallExpression(node) {
      calls.push(node);
      const { callee } = node;
      if (
        callee.type === "MemberExpression" &&
        callee.object.type === "Identifier" &&
        callee.object.name === "document" &&
        methodName(node) === "addEventListener"
      ) {
        listeners.push(node);
      }
    },
    FunctionDeclaration(node) {
      if (node.id) {
        declare(node.id.name, node.start, node.body ?? undefined);
      }
    },
    TSDeclareFunction(node) {
      if (node.id) {
        declare(node.id.name, node.start, undefined);
      }
    },
    VariableDeclarator(node) {
      if (node.id.type === "Identifier") {
        const initializer =
          node.init?.type === "ChainExpression"
            ? node.init.expression
            : node.init;
        const callback =
          initializer?.type === "CallExpression"
            ? initializer.arguments[0]
            : initializer;
        declare(node.id.name, node.start, inlineHandlerBody(callback));
      }
    },
    CatchClause(node) {
      if (node.param?.type === "Identifier") {
        declare(node.param.name, node.param.start, undefined);
      }
    },
  }).visit(parseSource(repoRel, source));
  for (const entries of declarations.values()) {
    entries.sort((a, b) => a.start - b.start);
  }

  const violations: string[] = [];
  for (const listener of listeners) {
    const [event, handler] = listener.arguments;
    if (
      event?.type !== "Literal" ||
      typeof event.value !== "string" ||
      !POINTER_EVENTS.has(event.value)
    ) {
      continue;
    }
    const body =
      handler?.type === "Identifier"
        ? declarations
            .get(handler.name)
            ?.findLast(({ start }) => start < handler.start)?.body
        : inlineHandlerBody(handler);
    if (!body) {
      continue;
    }

    const bodyCalls = calls.filter(
      (call) => call.start >= body.start && call.end <= body.end,
    );
    const methods = bodyCalls.map(methodName);
    const dismisses = bodyCalls.some((call) => {
      const { callee } = call;
      if (callee.type === "Identifier") {
        const name = callee.name.toLowerCase();
        return (
          name.includes("close") ||
          name.includes("dismiss") ||
          name === "setopen" ||
          name === "setisopen"
        );
      }
      const method = methodName(call)?.toLowerCase();
      return method?.includes("close") || method?.includes("dismiss");
    });
    if (
      methods.includes("contains") &&
      dismisses &&
      (methods.includes("preventDefault") || methods.includes("focus"))
    ) {
      violations.push(
        `${sourceLocation(repoRel, source, listener.start)}: document ${event.value} handler must not call preventDefault() or focus(); let the outside target receive the pointer interaction`,
      );
    }
  }
  return violations;
}

describe("outside pointer dismissal contract", () => {
  it("detects document pointer handlers that steal the outside interaction", () => {
    const source = `
        const bad = (event: MouseEvent) => {
          if (!contentRef.current?.contains(event.target as Node)) {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus();
          }
        };
        document.addEventListener("mousedown", bad);
        document.addEventListener("pointerdown", () => setOpen(false));
        const wrapped = useCallback(function (event: PointerEvent) {
          if (!surface.contains(event.target as Node)) {
            menu.close();
            triggerRef.current?.focus();
          }
        }, []);
        document.addEventListener("pointerdown", wrapped);
      `;

    const violations = documentPointerDismissViolations(source, "sample.tsx");
    expect(
      violations.map((violation) => violation.split(" handler")[0]),
    ).toEqual([
      "sample.tsx:9:9: document mousedown",
      "sample.tsx:17:9: document pointerdown",
    ]);
  });

  it("allows unrelated document pointer handlers", () => {
    const source = `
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
      `;

    expect(documentPointerDismissViolations(source, "sample.tsx")).toEqual([]);
  });

  it("resolves callbacks returned by optional initializer calls", () => {
    const source = `const first = useCallback?.(() => { surface.contains(target); menu.close(); trigger.focus(); }, []);
document.addEventListener("mousedown", first);
const second = util?.useCallback(() => { surface.contains(target); menu.close(); trigger.focus(); }, []);
document.addEventListener("pointerdown", second);
document.addEventListener("pointerdown", useCallback?.(() => { surface.contains(target); menu.close(); trigger.focus(); }, []));`;

    const violations = documentPointerDismissViolations(source, "sample.ts");
    expect(
      violations.map((violation) => violation.split(" handler")[0]),
    ).toEqual([
      "sample.ts:2:1: document mousedown",
      "sample.ts:4:1: document pointerdown",
    ]);
  });

  it("distinguishes private method names from plain containment and focus", () => {
    const source = `class Menu {
  #close() {}
  #contains() {}
  #focus() {}
  register() {
    document.addEventListener("mousedown", () => { surface.contains(target); this.#close(); trigger.focus(); });
    document.addEventListener("pointerdown", () => { this.#contains(); this.#close(); trigger.focus(); });
    document.addEventListener("pointerdown", () => { surface.contains(target); this.#close(); this.#focus(); });
  }
}`;

    const violations = documentPointerDismissViolations(source, "sample.ts");
    expect(
      violations.map((violation) => violation.split(" handler")[0]),
    ).toEqual(["sample.ts:6:5: document mousedown"]);
  });

  it(
    "keeps document pointer dismissal passive in frontend source",
    () => {
      const violations: string[] = [];
      for (const abs of listTypeScriptFiles(sourceRoot)) {
        const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
        violations.push(
          ...documentPointerDismissViolations(
            readFileSync(abs, "utf8"),
            repoRel,
          ),
        );
      }

      expect(violations.sort()).toEqual([]);
    },
    sourceSweepTimeoutMs,
  );
});
