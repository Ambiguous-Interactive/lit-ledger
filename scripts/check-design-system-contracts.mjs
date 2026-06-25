import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import parser from "@babel/parser";
import traverseModule from "@babel/traverse";

import { isMainModule } from "./lib/esm-entrypoint.mjs";

const traverse = traverseModule.default ?? traverseModule;
const repoRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const failures = [];
let designDir = path.join(repoRoot, "design-system");
const defaultProductionRoots = [
  path.join(repoRoot, "web", "src"),
  path.join(repoRoot, "apps"),
  path.join(repoRoot, "packages"),
];
const sourceExtensions = new Set([
  ".js",
  ".jsx",
  ".mjs",
  ".cjs",
  ".ts",
  ".tsx",
]);
const skippedSourceDirs = new Set([
  ".expo",
  ".next",
  "build",
  "coverage",
  "dist",
  "node_modules",
]);

function rel(filePath) {
  return path.relative(repoRoot, filePath).replaceAll(path.sep, "/");
}

function fail(filePath, message) {
  failures.push(`${rel(filePath)}: ${message}`);
}

function read(filePath) {
  return fs.readFileSync(filePath, "utf8");
}

export function isKebabCaseHtmlEntrypointName(fileName) {
  return /^[a-z0-9]+(?:-[a-z0-9]+)*\.html$/.test(fileName);
}

function parseJSX(filePath) {
  return parser.parse(read(filePath), {
    sourceType: "script",
    plugins: ["jsx"],
    errorRecovery: false,
  });
}

function parseProductionSource(filePath) {
  return parser.parse(read(filePath), {
    sourceType: "unambiguous",
    plugins: ["jsx", "typescript"],
    errorRecovery: false,
  });
}

function localName(name) {
  if (!name) return null;
  if (name.type === "JSXIdentifier") return name.name;
  return null;
}

function jsxAttr(openingElement, attrName) {
  return openingElement.attributes.find(
    (attr) =>
      attr.type === "JSXAttribute" &&
      attr.name?.type === "JSXIdentifier" &&
      attr.name.name === attrName,
  );
}

function isInsideTweaksPanel(memberPath) {
  return memberPath.findParent(
    (parent) =>
      parent.isJSXElement() &&
      localName(parent.node.openingElement.name) === "TweaksPanel",
  );
}

function checkHtmlEntrypoints() {
  const htmlFiles = fs
    .readdirSync(designDir)
    .filter((name) => name.toLowerCase().endsWith(".html"));

  if (htmlFiles.length === 0) {
    fail(designDir, "design-system must contain an HTML entrypoint");
    return;
  }

  for (const fileName of htmlFiles) {
    const filePath = path.join(designDir, fileName);
    if (!isKebabCaseHtmlEntrypointName(fileName)) {
      fail(
        filePath,
        "HTML entrypoint filenames must be lowercase kebab-case ending in .html",
      );
    }

    const html = read(filePath);
    const refRe = /\b(?:src|href)=["']([^"']+)["']/g;
    for (const match of html.matchAll(refRe)) {
      const ref = match[1];
      if (
        /^(?:https?:)?\/\//i.test(ref) ||
        ref.startsWith("data:") ||
        ref.startsWith("#")
      ) {
        continue;
      }
      const target = path.join(path.dirname(filePath), ref.split(/[?#]/, 1)[0]);
      if (!fs.existsSync(target)) {
        fail(filePath, `local asset reference does not exist: ${ref}`);
      }
    }
  }
}

function checkTweaksAffectCanvas() {
  const filePath = path.join(designDir, "main.jsx");
  const source = read(filePath);
  const match = source.match(
    /const TWEAK_DEFAULTS = \/\*EDITMODE-BEGIN\*\/([\s\S]*?)\/\*EDITMODE-END\*\//,
  );
  if (!match) {
    fail(filePath, "TWEAK_DEFAULTS must stay wrapped in EDITMODE markers");
    return;
  }

  let defaultsExpression;
  try {
    defaultsExpression = parser.parseExpression(
      match[1].trim().replace(/;$/, ""),
      { plugins: ["jsx"] },
    );
  } catch (err) {
    fail(
      filePath,
      `TWEAK_DEFAULTS must be a parseable object literal: ${err.message}`,
    );
    return;
  }
  if (defaultsExpression.type !== "ObjectExpression") {
    fail(filePath, "TWEAK_DEFAULTS must be an object literal");
    return;
  }

  const tweakKeys = new Set(
    defaultsExpression.properties
      .map((property) => {
        if (property.type !== "ObjectProperty") return null;
        if (property.key.type === "Identifier") return property.key.name;
        if (property.key.type === "StringLiteral") return property.key.value;
        return null;
      })
      .filter(Boolean),
  );
  const outsidePanelUses = new Map([...tweakKeys].map((key) => [key, 0]));
  const ast = parseJSX(filePath);
  traverse(ast, {
    MemberExpression(memberPath) {
      const { node } = memberPath;
      if (
        node.object.type !== "Identifier" ||
        node.object.name !== "t" ||
        node.property.type !== "Identifier" ||
        !tweakKeys.has(node.property.name)
      ) {
        return;
      }
      if (!isInsideTweaksPanel(memberPath)) {
        outsidePanelUses.set(
          node.property.name,
          outsidePanelUses.get(node.property.name) + 1,
        );
      }
    },
  });

  for (const [key, count] of outsidePanelUses) {
    if (count === 0) {
      fail(
        filePath,
        `tweak "${key}" is only read by the TweaksPanel and has no canvas effect`,
      );
    }
  }
}

function checkControlledInputsHaveOnChange() {
  const jsxFiles = fs
    .readdirSync(designDir)
    .filter((name) => name.endsWith(".jsx"));
  for (const fileName of jsxFiles) {
    const filePath = path.join(designDir, fileName);
    const ast = parseJSX(filePath);
    traverse(ast, {
      JSXOpeningElement(openPath) {
        const name = localName(openPath.node.name);
        if (name !== "Input") return;
        const hasValue = Boolean(jsxAttr(openPath.node, "value"));
        const hasOnChange = Boolean(jsxAttr(openPath.node, "onChange"));
        const hasReadOnly = Boolean(jsxAttr(openPath.node, "readOnly"));
        if (hasValue && !hasOnChange && !hasReadOnly) {
          fail(
            filePath,
            "<Input value=...> must provide onChange or be explicitly readOnly",
          );
        }
      },
    });
  }
}

function checkLoansUseFilteredRows() {
  const filePath = path.join(designDir, "screens-admin-2.jsx");
  const source = read(filePath);
  if (
    !source.includes("visibleLoans") ||
    !source.includes("visibleLoans.map")
  ) {
    fail(
      filePath,
      "AdminLoans must render a filtered visibleLoans collection, not LOANS.map directly",
    );
  }
  if (!source.includes("LOANS.filter")) {
    fail(
      filePath,
      "AdminLoans tab counts/rows must be derived from LOANS.filter",
    );
  }
}

function checkCanvasHydrationContract() {
  const filePath = path.join(designDir, "design-canvas.jsx");
  const source = read(filePath);
  if (/setTimeout\([^)]*setReady\(true\)[^)]*,\s*150\s*\)/s.test(source)) {
    fail(
      filePath,
      "DesignCanvas must not become ready on a fixed 150ms hydration timer",
    );
  }
  for (const needle of [
    "settled",
    "pagehide",
    "flushPendingWrite",
    "latestSections",
    "dirtySections",
    "!dirtySections.current",
  ]) {
    if (!source.includes(needle)) {
      fail(
        filePath,
        `DesignCanvas hydration/write contract must include ${needle}`,
      );
    }
  }
}

function* walkSourceFiles(root) {
  if (!fs.existsSync(root)) {
    return;
  }
  for (const entry of fs.readdirSync(root, { withFileTypes: true })) {
    if (entry.name.startsWith(".") && entry.name !== ".storybook") {
      continue;
    }
    if (entry.isDirectory() && skippedSourceDirs.has(entry.name)) {
      continue;
    }
    const entryPath = path.join(root, entry.name);
    if (entry.isDirectory()) {
      yield* walkSourceFiles(entryPath);
      continue;
    }
    if (entry.isFile() && sourceExtensions.has(path.extname(entry.name))) {
      yield entryPath;
    }
  }
}

function isDesignSystemImportSpecifier(value) {
  const normalized = value.replaceAll("\\", "/");
  return (
    normalized === "design-system" ||
    normalized.startsWith("design-system/") ||
    normalized.endsWith("/design-system") ||
    normalized.includes("/design-system/")
  );
}

function checkProductionDoesNotImportPrototypeGlobals(productionRoots) {
  for (const root of productionRoots) {
    for (const filePath of walkSourceFiles(root)) {
      let ast;
      try {
        ast = parseProductionSource(filePath);
      } catch (err) {
        fail(filePath, `unable to parse production source: ${err.message}`);
        continue;
      }

      const checkSpecifier = (source) => {
        if (source?.type !== "StringLiteral") {
          return;
        }
        if (isDesignSystemImportSpecifier(source.value)) {
          fail(
            filePath,
            "production code must not import from design-system/; promote tokens/components through production primitives instead",
          );
        }
      };

      traverse(ast, {
        ImportDeclaration(importPath) {
          checkSpecifier(importPath.node.source);
        },
        ExportNamedDeclaration(exportPath) {
          checkSpecifier(exportPath.node.source);
        },
        ExportAllDeclaration(exportPath) {
          checkSpecifier(exportPath.node.source);
        },
        CallExpression(callPath) {
          const { callee, arguments: args } = callPath.node;
          if (
            callee.type === "Import" ||
            (callee.type === "Identifier" && callee.name === "require")
          ) {
            checkSpecifier(args[0]);
          }
        },
        ImportExpression(importPath) {
          checkSpecifier(importPath.node.source);
        },
        TSImportEqualsDeclaration(importPath) {
          const moduleReference = importPath.node.moduleReference;
          if (moduleReference?.type === "TSExternalModuleReference") {
            checkSpecifier(moduleReference.expression);
          }
        },
      });
    }
  }
}

export function runDesignSystemContracts({
  targetDesignDir = designDir,
  targetProductionRoots = defaultProductionRoots,
} = {}) {
  const previousDesignDir = designDir;
  designDir = targetDesignDir;
  failures.length = 0;

  try {
    checkHtmlEntrypoints();
    checkTweaksAffectCanvas();
    checkControlledInputsHaveOnChange();
    checkLoansUseFilteredRows();
    checkCanvasHydrationContract();
    checkProductionDoesNotImportPrototypeGlobals(targetProductionRoots);
  } finally {
    designDir = previousDesignDir;
  }

  if (failures.length > 0) {
    console.error("Design-system contract failures:");
    for (const failure of failures) {
      console.error(`- ${failure}`);
    }
    return 1;
  }

  console.log("Design-system contracts passed");
  return 0;
}

export function collectDesignSystemContractFailures({
  targetDesignDir,
  targetProductionRoots = defaultProductionRoots,
}) {
  const previousDesignDir = designDir;
  designDir = targetDesignDir;
  failures.length = 0;

  try {
    checkHtmlEntrypoints();
    checkTweaksAffectCanvas();
    checkControlledInputsHaveOnChange();
    checkLoansUseFilteredRows();
    checkCanvasHydrationContract();
    checkProductionDoesNotImportPrototypeGlobals(targetProductionRoots);
    return [...failures];
  } finally {
    designDir = previousDesignDir;
    failures.length = 0;
  }
}

if (isMainModule(import.meta.url)) {
  process.exitCode = runDesignSystemContracts();
}
