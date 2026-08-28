import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
// Babel 8 is ESM-native and no longer ships a CJS default export on
// @babel/parser; `parse` is a named export. @babel/traverse still exposes its
// visitor entrypoint as `default`, so it keeps the namespace-import shape.
import { parse as parseSource, parseExpression } from "@babel/parser";
import * as traverseModule from "@babel/traverse";

import { isMainModule } from "./lib/esm-entrypoint.mjs";

const traverse = traverseModule.default ?? traverseModule;
const repoRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const failures = [];
let designDir = path.join(repoRoot, "design-system");
const defaultDesignDocPath = path.join(repoRoot, ".llm", "design-system.md");
const defaultWebIndexCssPath = path.join(repoRoot, "web", "src", "index.css");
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
const designDocThemeColumns = [
  ["Warm", ":root"],
  ["Paper", '[data-theme="paper"]'],
  ["Dusk", '[data-theme="dusk"]'],
  ["Dispatch", '[data-theme="dispatch"]'],
];
const documentedColorTokenSources = new Map([
  ["--color-background", "--ll-bg-canvas"],
  ["--color-sidebar", "--ll-bg-sidebar"],
  ["--color-card", "--ll-bg-card"],
  ["--color-elev", "--ll-bg-elev"],
  ["--color-foreground", "--ll-fg-1"],
  ["--color-muted-foreground", "--ll-fg-3"],
  ["--color-border", "--ll-border"],
  ["--color-primary", "--ll-accent"],
  ["--color-accent", "--ll-accent-soft"],
]);
const requiredReaderPatternPhrases = [
  "Catalog browse/search",
  "Book detail",
  "Checkout/request/hold flows",
  "Shelf/progress",
  "Loans",
  "Notifications",
  "Settings/profile",
];

function rel(filePath) {
  return path.relative(repoRoot, filePath).replaceAll(path.sep, "/");
}

function fail(filePath, message) {
  failures.push(`${rel(filePath)}: ${message}`);
}

function read(filePath) {
  return fs.readFileSync(filePath, "utf8");
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function normalizeTokenValue(value) {
  return value.trim().replace(/\s+/g, " ").toLowerCase();
}

function stripMarkdownCell(value) {
  return value.trim().replace(/^`|`$/g, "").trim();
}

function stripCssComments(value) {
  return value.replace(/\/\*[\s\S]*?\*\//g, " ");
}

function parseDesignDocColorRows(filePath) {
  const rows = new Map();
  for (const line of read(filePath).split("\n")) {
    if (!line.trimStart().startsWith("| `--color-")) {
      continue;
    }
    const cells = line.split("|").slice(1, -1).map(stripMarkdownCell);
    const [token, ...values] = cells;
    if (token && values.length >= designDocThemeColumns.length) {
      rows.set(token, values.slice(0, designDocThemeColumns.length));
    }
  }
  return rows;
}

function cssSelectorBlocks(filePath, selector) {
  const source = stripCssComments(read(filePath));
  const blocks = [];
  for (const match of source.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const selectors = match[1]
      .split(",")
      .map((candidate) => candidate.trim().replace(/\s+/g, " "));
    if (selectors.includes(selector)) {
      blocks.push(match[2]);
    }
  }
  return blocks;
}

function cssCustomPropertiesForSelector(filePath, selector) {
  const blocks = cssSelectorBlocks(filePath, selector);
  if (blocks.length === 0) {
    fail(filePath, `missing CSS block for ${selector}`);
    return new Map();
  }
  if (blocks.length > 1) {
    fail(filePath, `duplicate CSS block for guarded selector ${selector}`);
  }

  const properties = new Map();
  for (const property of blocks[0].matchAll(
    /(--[A-Za-z0-9-]+)\s*:\s*([^;]+);/g,
  )) {
    properties.set(property[1], property[2].trim());
  }
  return properties;
}

export function isKebabCaseHtmlEntrypointName(fileName) {
  return /^[a-z0-9]+(?:-[a-z0-9]+)*\.html$/.test(fileName);
}

function parseJSX(filePath) {
  return parseSource(read(filePath), {
    sourceType: "script",
    plugins: ["jsx"],
    errorRecovery: false,
  });
}

function traverseComponent(filePath, componentName, visitors) {
  const ast = parseJSX(filePath);
  let found = false;
  traverse(ast, {
    FunctionDeclaration(functionPath) {
      if (functionPath.node.id?.name !== componentName) {
        return;
      }
      found = true;
      functionPath.traverse(visitors);
      functionPath.stop();
    },
  });
  return found;
}

function designSourceFiles() {
  if (!fs.existsSync(designDir)) {
    return [];
  }
  return fs
    .readdirSync(designDir)
    .filter((name) => name.endsWith(".jsx"))
    .map((name) => path.join(designDir, name));
}

function memberPropertyName(node) {
  if (!node) return null;
  if (node.type === "Identifier") return node.name;
  if (node.type === "StringLiteral") return node.value;
  return null;
}

function isStLoansExpression(node) {
  return (
    node?.type === "MemberExpression" &&
    node.object.type === "Identifier" &&
    node.object.name === "st" &&
    memberPropertyName(node.property) === "loans"
  );
}

function isStLoansFilterCall(node) {
  return (
    node?.type === "CallExpression" &&
    node.callee.type === "MemberExpression" &&
    memberPropertyName(node.callee.property) === "filter" &&
    isStLoansExpression(node.callee.object)
  );
}

function isParamStatusOverdueComparison(node, paramName, operator) {
  if (node?.type !== "BinaryExpression" || node.operator !== operator) {
    return false;
  }

  const isParamStatus = (candidate) =>
    candidate?.type === "MemberExpression" &&
    candidate.object.type === "Identifier" &&
    candidate.object.name === paramName &&
    memberPropertyName(candidate.property) === "status";
  const isOverdueLiteral = (candidate) =>
    candidate?.type === "StringLiteral" && candidate.value === "overdue";

  return (
    (isParamStatus(node.left) && isOverdueLiteral(node.right)) ||
    (isOverdueLiteral(node.left) && isParamStatus(node.right))
  );
}

function filterPredicateMatchesStatusOverdue(predicate, operator) {
  if (
    predicate?.type !== "ArrowFunctionExpression" &&
    predicate?.type !== "FunctionExpression"
  ) {
    return false;
  }
  const param = predicate.params[0];
  if (param?.type !== "Identifier") {
    return false;
  }

  const body = predicate.body;
  if (body.type !== "BlockStatement") {
    return isParamStatusOverdueComparison(body, param.name, operator);
  }

  if (body.body.length !== 1) {
    return false;
  }
  const [statement] = body.body;
  return (
    statement.type === "ReturnStatement" &&
    isParamStatusOverdueComparison(statement.argument, param.name, operator)
  );
}

function hasStoreLoanStatusFilter(
  filePath,
  componentName,
  variableName,
  operator,
) {
  let found = false;
  traverseComponent(filePath, componentName, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (
        node.id.type !== "Identifier" ||
        node.id.name !== variableName ||
        !isStLoansFilterCall(node.init)
      ) {
        return;
      }
      if (
        filterPredicateMatchesStatusOverdue(node.init.arguments[0], operator)
      ) {
        found = true;
        declPath.stop();
      }
    },
  });
  return found;
}

function expressionIsRawStoreLoans(node, rawAliases) {
  if (node?.type === "ArrayExpression") {
    return node.elements.some(
      (element) =>
        element?.type === "SpreadElement" &&
        expressionIsRawStoreLoans(element.argument, rawAliases),
    );
  }
  if (
    node?.type === "CallExpression" &&
    node.callee.type === "MemberExpression" &&
    memberPropertyName(node.callee.property) === "slice" &&
    expressionIsRawStoreLoans(node.callee.object, rawAliases)
  ) {
    return true;
  }
  if (
    node?.type === "CallExpression" &&
    node.callee.type === "MemberExpression" &&
    node.callee.object.type === "Identifier" &&
    node.callee.object.name === "Array" &&
    memberPropertyName(node.callee.property) === "from" &&
    expressionIsRawStoreLoans(node.arguments[0], rawAliases)
  ) {
    return true;
  }
  if (node?.type === "ConditionalExpression") {
    return (
      expressionIsRawStoreLoans(node.consequent, rawAliases) ||
      expressionIsRawStoreLoans(node.alternate, rawAliases)
    );
  }
  return (
    isStLoansExpression(node) ||
    (node?.type === "Identifier" && rawAliases.has(node.name))
  );
}

function adminLoansRendersRawStoreLoans(filePath) {
  const declarations = [];
  let mapsShown = false;
  traverseComponent(filePath, "AdminLoans", {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (node.id.type === "Identifier") {
        declarations.push([node.id.name, node.init]);
      }
    },
    CallExpression(callPath) {
      const { node } = callPath;
      if (
        node.callee.type === "MemberExpression" &&
        memberPropertyName(node.callee.property) === "map" &&
        node.callee.object.type === "Identifier" &&
        node.callee.object.name === "shown"
      ) {
        mapsShown = true;
      }
    },
  });

  const rawAliases = new Set();
  let changed = true;
  while (changed) {
    changed = false;
    for (const [name, init] of declarations) {
      if (
        !rawAliases.has(name) &&
        expressionIsRawStoreLoans(init, rawAliases)
      ) {
        rawAliases.add(name);
        changed = true;
      }
    }
  }

  let rendersRaw = false;
  traverseComponent(filePath, "AdminLoans", {
    CallExpression(callPath) {
      const { node } = callPath;
      if (
        node.callee.type === "MemberExpression" &&
        memberPropertyName(node.callee.property) === "map" &&
        expressionIsRawStoreLoans(node.callee.object, rawAliases)
      ) {
        rendersRaw = true;
        callPath.stop();
      }
    },
  });
  return rendersRaw || !mapsShown || !adminLoansShownIsDerived(declarations);
}

function expressionIsDerivedLoanSubset(node, derivedAliases) {
  if (node?.type === "Identifier") {
    return derivedAliases.has(node.name);
  }
  if (node?.type === "ConditionalExpression") {
    return (
      expressionIsDerivedLoanSubset(node.consequent, derivedAliases) &&
      expressionIsDerivedLoanSubset(node.alternate, derivedAliases)
    );
  }
  if (
    node?.type === "CallExpression" &&
    node.callee.type === "MemberExpression" &&
    memberPropertyName(node.callee.property) === "concat" &&
    expressionIsDerivedLoanSubset(node.callee.object, derivedAliases)
  ) {
    return node.arguments.every((argument) =>
      expressionIsDerivedLoanSubset(argument, derivedAliases),
    );
  }
  return false;
}

function adminLoansShownIsDerived(declarations) {
  const derivedAliases = new Set(["active", "overdue"]);
  let changed = true;
  while (changed) {
    changed = false;
    for (const [name, init] of declarations) {
      if (
        !derivedAliases.has(name) &&
        expressionIsDerivedLoanSubset(init, derivedAliases)
      ) {
        derivedAliases.add(name);
        changed = true;
      }
    }
  }
  return derivedAliases.has("shown");
}

function objectPropertyValue(objectExpression, propertyName) {
  if (objectExpression?.type !== "ObjectExpression") {
    return null;
  }
  let value = null;
  for (const property of objectExpression.properties) {
    if (property.type !== "ObjectProperty") {
      continue;
    }
    const keyName = memberPropertyName(property.key);
    if (keyName === propertyName) {
      value = property.value;
    }
  }
  return value;
}

function objectExpressionHasSpread(objectExpression) {
  return (
    objectExpression?.type === "ObjectExpression" &&
    objectExpression.properties.some(
      (property) => property.type === "SpreadElement",
    )
  );
}

function isStringLiteralValue(node, value) {
  return node?.type === "StringLiteral" && node.value === value;
}

function isStringCallOnActiveLoansLength(node) {
  return (
    node?.type === "CallExpression" &&
    node.callee.type === "Identifier" &&
    node.callee.name === "String" &&
    node.arguments.length === 1 &&
    node.arguments[0].type === "MemberExpression" &&
    node.arguments[0].object.type === "Identifier" &&
    node.arguments[0].object.name === "activeLoans" &&
    memberPropertyName(node.arguments[0].property) === "length"
  );
}

function adminDashboardActiveStatUsesActiveLoansLength(filePath) {
  let foundActiveStat = false;
  let activeStatIsCorrect = false;
  let activeStatHasSpread = false;

  traverseComponent(filePath, "AdminDashboard", {
    JSXOpeningElement(openPath) {
      if (localName(openPath.node.name) !== "StatRail") {
        return;
      }
      const statsAttr = jsxAttr(openPath.node, "stats");
      const expression = statsAttr?.value;
      if (
        expression?.type !== "JSXExpressionContainer" ||
        expression.expression.type !== "ArrayExpression"
      ) {
        return;
      }

      for (const element of expression.expression.elements) {
        if (element?.type !== "ObjectExpression") {
          continue;
        }
        const label = objectPropertyValue(element, "label");
        if (!isStringLiteralValue(label, "active loans")) {
          continue;
        }
        foundActiveStat = true;
        activeStatHasSpread ||= objectExpressionHasSpread(element);
        if (
          isStringCallOnActiveLoansLength(objectPropertyValue(element, "value"))
        ) {
          activeStatIsCorrect = true;
        }
      }
    },
  });

  return { foundActiveStat, activeStatIsCorrect, activeStatHasSpread };
}

function parseProductionSource(filePath) {
  return parseSource(read(filePath), {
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

// The harness destructures the active tweak state from `useTweaks(...)`, e.g.
// `const [tw, setTweak] = useTweaks(TWEAK_DEFAULTS)`. The bound name is read off
// the AST so the contract is not pinned to a single identifier spelling.
function findTweakStateName(ast) {
  let name = null;
  traverse(ast, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (
        node.init?.type === "CallExpression" &&
        node.init.callee.type === "Identifier" &&
        node.init.callee.name === "useTweaks" &&
        node.id.type === "ArrayPattern" &&
        node.id.elements[0]?.type === "Identifier"
      ) {
        name = node.id.elements[0].name;
        declPath.stop();
      }
    },
  });
  return name;
}

function useStateSetterNames(ast) {
  const setterNames = new Set();
  traverse(ast, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (
        node.id.type !== "ArrayPattern" ||
        node.id.elements[1]?.type !== "Identifier" ||
        node.init?.type !== "CallExpression"
      ) {
        return;
      }
      const callee = node.init.callee;
      const isUseState =
        (callee.type === "Identifier" && callee.name === "useState") ||
        (callee.type === "MemberExpression" &&
          memberPropertyName(callee.property) === "useState");
      if (isUseState) {
        setterNames.add(node.id.elements[1].name);
      }
    },
  });
  return setterNames;
}

function useStateStateBindings(ast) {
  const stateBindings = new Set();
  traverse(ast, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (
        node.id.type !== "ArrayPattern" ||
        node.id.elements[0]?.type !== "Identifier" ||
        node.init?.type !== "CallExpression"
      ) {
        return;
      }
      const callee = node.init.callee;
      const isUseState =
        (callee.type === "Identifier" && callee.name === "useState") ||
        (callee.type === "MemberExpression" &&
          memberPropertyName(callee.property) === "useState");
      if (isUseState) {
        const binding = declPath.scope.getBinding(node.id.elements[0].name);
        if (binding) {
          stateBindings.add(binding);
        }
      }
    },
  });
  return stateBindings;
}

function calleeName(node) {
  if (node?.type === "Identifier") {
    return node.name;
  }
  if (node?.type === "MemberExpression") {
    return memberPropertyName(node.property);
  }
  return null;
}

function scopeContainsScope(ancestorScope, scope) {
  for (let current = scope; current; current = current.parent) {
    if (current === ancestorScope) {
      return true;
    }
  }
  return false;
}

function rootMutationIdentifier(node) {
  if (!node) {
    return null;
  }
  if (node.type === "Identifier") {
    return node;
  }
  if (
    node.type === "MemberExpression" ||
    node.type === "OptionalMemberExpression"
  ) {
    return rootMutationIdentifier(node.object);
  }
  return null;
}

function bindingForRootIdentifier(scope, node) {
  const root = rootMutationIdentifier(node);
  if (!root) {
    return null;
  }
  return scope.getBinding(root.name) || null;
}

function assignmentTargetIdentifiers(node) {
  if (!node) {
    return [];
  }
  if (node.type === "Identifier") {
    return [node];
  }
  if (node.type === "MemberExpression") {
    return [rootMutationIdentifier(node)].filter(Boolean);
  }
  if (node.type === "ObjectPattern") {
    return node.properties.flatMap((property) => {
      if (property.type === "RestElement") {
        return assignmentTargetIdentifiers(property.argument);
      }
      return assignmentTargetIdentifiers(property.value);
    });
  }
  if (node.type === "ArrayPattern") {
    return node.elements.flatMap((element) =>
      assignmentTargetIdentifiers(element),
    );
  }
  if (node.type === "AssignmentPattern") {
    return assignmentTargetIdentifiers(node.left);
  }
  if (node.type === "RestElement") {
    return assignmentTargetIdentifiers(node.argument);
  }
  return [];
}

function isUpdaterParameterBinding(binding, updater) {
  return updater.params.some(
    (param) =>
      param.type === "Identifier" &&
      binding?.identifier?.name === param.name &&
      binding.scope.path?.node === updater,
  );
}

function bindingIsUpdaterParameter(scope, name, updater) {
  return isUpdaterParameterBinding(scope.getBinding(name), updater);
}

const updaterParameterMutatingMethods = new Set([
  "add",
  "clear",
  "copyWithin",
  "delete",
  "deleteProperty",
  "defineProperties",
  "defineProperty",
  "fill",
  "pop",
  "push",
  "reverse",
  "set",
  "shift",
  "sort",
  "splice",
  "unshift",
]);

function namedMemberCall(callee, objectName, propertyName) {
  return (
    callee?.type === "MemberExpression" &&
    callee.object.type === "Identifier" &&
    callee.object.name === objectName &&
    memberPropertyName(callee.property) === propertyName
  );
}

function identifierPatternBindings(patternPath) {
  const bindings = [];
  if (patternPath.node?.type === "Identifier") {
    const binding = patternPath.scope.getBinding(patternPath.node.name);
    if (binding) {
      bindings.push(binding);
    }
    return bindings;
  }
  patternPath.traverse({
    Identifier(identifierPath) {
      if (!identifierPath.isBindingIdentifier()) {
        return;
      }
      const binding = identifierPath.scope.getBinding(identifierPath.node.name);
      if (binding) {
        bindings.push(binding);
      }
    },
  });
  return bindings;
}

function addUpdaterOwnedAliasBindings(declPath, updaterOwnedBindings) {
  const binding = bindingForRootIdentifier(declPath.scope, declPath.node.init);
  if (!binding || !updaterOwnedBindings.has(binding)) {
    return;
  }

  if (declPath.node.id.type === "Identifier") {
    const aliasBinding = declPath.scope.getBinding(declPath.node.id.name);
    if (aliasBinding) {
      updaterOwnedBindings.add(aliasBinding);
    }
    return;
  }

  for (const aliasBinding of identifierPatternBindings(declPath.get("id"))) {
    updaterOwnedBindings.add(aliasBinding);
  }
}

function updaterOwnedRootName(path, node, updaterOwnedBindings) {
  const root = rootMutationIdentifier(node);
  if (!root) {
    return null;
  }
  const binding = path.scope.getBinding(root.name);
  if (!binding || !updaterOwnedBindings.has(binding)) {
    return null;
  }
  return root.name;
}

function updaterOwnedMutationLabel(rootName, path, updater) {
  const binding = path.scope.getBinding(rootName);
  if (isUpdaterParameterBinding(binding, updater)) {
    return `updater argument "${rootName}"`;
  }
  return `updater-derived binding "${rootName}"`;
}

function updaterOwnedMutationCallRoot(callPath, updaterOwnedBindings) {
  const { node } = callPath;
  const { callee } = node;
  if (callee?.type === "MemberExpression") {
    const methodName = memberPropertyName(callee.property);
    const rootName = updaterOwnedRootName(
      callPath,
      callee.object,
      updaterOwnedBindings,
    );
    if (rootName && updaterParameterMutatingMethods.has(methodName)) {
      return rootName;
    }
  }

  if (
    namedMemberCall(callee, "Object", "assign") ||
    namedMemberCall(callee, "Object", "defineProperty") ||
    namedMemberCall(callee, "Object", "defineProperties") ||
    namedMemberCall(callee, "Reflect", "set") ||
    namedMemberCall(callee, "Reflect", "deleteProperty")
  ) {
    const rootName = updaterOwnedRootName(
      callPath,
      node.arguments[0],
      updaterOwnedBindings,
    );
    if (rootName) {
      return rootName;
    }
  }

  return null;
}

function calleeMemberObjectName(callee) {
  if (callee?.type !== "MemberExpression") {
    return null;
  }
  if (callee.object.type === "Identifier") {
    return callee.object.name;
  }
  if (
    callee.object.type === "MemberExpression" &&
    callee.object.object.type === "Identifier" &&
    callee.object.property.type === "Identifier"
  ) {
    return `${callee.object.object.name}.${callee.object.property.name}`;
  }
  return null;
}

function nondeterministicCallLabel(node) {
  const { callee } = node;
  const objectName = calleeMemberObjectName(callee);
  const propertyName =
    callee?.type === "MemberExpression"
      ? memberPropertyName(callee.property)
      : null;
  if (objectName === "Date" && propertyName === "now") {
    return "Date.now()";
  }
  if (objectName === "Math" && propertyName === "random") {
    return "Math.random()";
  }
  if (
    (objectName === "crypto" || objectName === "globalThis.crypto") &&
    (propertyName === "randomUUID" || propertyName === "getRandomValues")
  ) {
    return `${objectName}.${propertyName}()`;
  }
  if (objectName === "performance" && propertyName === "now") {
    return "performance.now()";
  }
  return null;
}

function isStorageMutationCall(node) {
  if (node?.type !== "MemberExpression" || node.object.type !== "Identifier") {
    return false;
  }
  if (
    node.object.name !== "localStorage" &&
    node.object.name !== "sessionStorage"
  ) {
    return false;
  }
  return new Set(["clear", "removeItem", "setItem"]).has(
    memberPropertyName(node.property),
  );
}

function checkFunctionalStateUpdatersArePure() {
  const sideEffectNames = new Set([
    "alert",
    "clearInterval",
    "clearTimeout",
    "nowStamp",
    "pushActivity",
    "setInterval",
    "setTimeout",
    "toast",
    "uid",
  ]);

  for (const filePath of designSourceFiles()) {
    const ast = parseJSX(filePath);
    const setterNames = useStateSetterNames(ast);
    if (setterNames.size === 0) {
      continue;
    }

    traverse(ast, {
      CallExpression(callPath) {
        const setterName = calleeName(callPath.node.callee);
        const updater = callPath.node.arguments[0];
        if (
          !setterNames.has(setterName) ||
          (updater?.type !== "ArrowFunctionExpression" &&
            updater?.type !== "FunctionExpression")
        ) {
          return;
        }

        const updaterPath = callPath.get("arguments.0");
        const updaterScope = updaterPath.scope;
        const updaterOwnedBindings = new Set();
        for (const paramPath of updaterPath.get("params")) {
          for (const binding of identifierPatternBindings(paramPath)) {
            updaterOwnedBindings.add(binding);
          }
        }

        updaterPath.traverse({
          Function(innerPath) {
            if (innerPath.node !== updater) {
              innerPath.skip();
            }
          },
          VariableDeclarator(declPath) {
            addUpdaterOwnedAliasBindings(declPath, updaterOwnedBindings);
          },
          CallExpression(innerCallPath) {
            const innerName = calleeName(innerCallPath.node.callee);
            const nondeterministicLabel = nondeterministicCallLabel(
              innerCallPath.node,
            );
            const mutatedUpdaterRoot = updaterOwnedMutationCallRoot(
              innerCallPath,
              updaterOwnedBindings,
            );
            if (
              setterNames.has(innerName) ||
              sideEffectNames.has(innerName) ||
              isStorageMutationCall(innerCallPath.node.callee)
            ) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; move ${innerName}() after the updater completes`,
              );
            }
            if (nondeterministicLabel) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; move ${nondeterministicLabel} after the updater completes`,
              );
            }
            if (mutatedUpdaterRoot) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; do not mutate ${updaterOwnedMutationLabel(mutatedUpdaterRoot, innerCallPath, updater)}`,
              );
            }
          },
          NewExpression(newPath) {
            if (
              newPath.node.callee.type === "Identifier" &&
              newPath.node.callee.name === "Date"
            ) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; move new Date() after the updater completes`,
              );
            }
          },
          AssignmentExpression(assignmentPath) {
            const rootIdentifier = rootMutationIdentifier(
              assignmentPath.node.left,
            );
            for (const identifier of assignmentTargetIdentifiers(
              assignmentPath.node.left,
            )) {
              const binding = assignmentPath.scope.getBinding(identifier.name);
              if (binding && !scopeContainsScope(updaterScope, binding.scope)) {
                fail(
                  filePath,
                  `functional state updater for ${setterName} must be pure; move assignment to outer binding "${identifier.name}" outside the updater`,
                );
              }
              if (
                rootIdentifier?.name === identifier.name &&
                binding &&
                isUpdaterParameterBinding(binding, updater)
              ) {
                fail(
                  filePath,
                  `functional state updater for ${setterName} must be pure; do not mutate updater argument "${identifier.name}"`,
                );
              }
              if (
                assignmentPath.node.left.type === "MemberExpression" &&
                rootIdentifier?.name === identifier.name &&
                binding &&
                updaterOwnedBindings.has(binding) &&
                !isUpdaterParameterBinding(binding, updater)
              ) {
                fail(
                  filePath,
                  `functional state updater for ${setterName} must be pure; do not mutate updater-derived binding "${identifier.name}"`,
                );
              }
            }
          },
          UpdateExpression(updatePath) {
            const identifier = rootMutationIdentifier(updatePath.node.argument);
            if (!identifier) {
              return;
            }
            const binding = updatePath.scope.getBinding(identifier.name);
            if (binding && !scopeContainsScope(updaterScope, binding.scope)) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; move update to outer binding "${identifier.name}" outside the updater`,
              );
            }
            if (binding && isUpdaterParameterBinding(binding, updater)) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; do not mutate updater argument "${identifier.name}"`,
              );
            }
            if (
              updatePath.node.argument.type === "MemberExpression" &&
              binding &&
              updaterOwnedBindings.has(binding) &&
              !isUpdaterParameterBinding(binding, updater)
            ) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; do not mutate updater-derived binding "${identifier.name}"`,
              );
            }
          },
          UnaryExpression(unaryPath) {
            if (unaryPath.node.operator !== "delete") {
              return;
            }
            const identifier = rootMutationIdentifier(unaryPath.node.argument);
            if (!identifier) {
              return;
            }
            const binding = unaryPath.scope.getBinding(identifier.name);
            if (binding && !scopeContainsScope(updaterScope, binding.scope)) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; move delete of outer binding "${identifier.name}" outside the updater`,
              );
            }
            if (binding && isUpdaterParameterBinding(binding, updater)) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; do not mutate updater argument "${identifier.name}"`,
              );
            }
            if (
              binding &&
              updaterOwnedBindings.has(binding) &&
              !isUpdaterParameterBinding(binding, updater)
            ) {
              fail(
                filePath,
                `functional state updater for ${setterName} must be pure; do not mutate updater-derived binding "${identifier.name}"`,
              );
            }
          },
        });
      },
    });
  }
}

function apiPropertyName(node) {
  const key = node?.key;
  if (key?.type === "Identifier") {
    return key.name;
  }
  if (key?.type === "StringLiteral") {
    return key.value;
  }
  return "<computed>";
}

function checkStoreApiActionsAvoidRenderStateReads() {
  const filePath = path.join(designDir, "store.jsx");
  if (!fs.existsSync(filePath)) {
    return;
  }

  const ast = parseJSX(filePath);
  const stateBindings = useStateStateBindings(ast);
  const stateMutators = new Set([
    "applyStateTransition",
    "setState",
    "updateState",
  ]);

  traverse(ast, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (
        node.id.type !== "Identifier" ||
        node.id.name !== "api" ||
        node.init?.type !== "ObjectExpression"
      ) {
        return;
      }

      for (const propertyPath of declPath.get("init.properties")) {
        const property = propertyPath.node;
        if (property.type === "SpreadElement") {
          continue;
        }

        const actionName = apiPropertyName(property);
        const functionPath =
          property.type === "ObjectMethod"
            ? propertyPath
            : propertyPath.get("value");
        const functionNode = functionPath.node;
        if (
          functionNode?.type !== "ArrowFunctionExpression" &&
          functionNode?.type !== "FunctionExpression" &&
          functionNode?.type !== "ObjectMethod"
        ) {
          continue;
        }

        let readsRenderState = false;
        let mutatesState = false;
        functionPath.traverse({
          Function(innerPath) {
            if (innerPath.node !== functionNode) {
              innerPath.skip();
            }
          },
          CallExpression(callPath) {
            const name = calleeName(callPath.node.callee);
            if (stateMutators.has(name)) {
              mutatesState = true;
            }
          },
          Identifier(identifierPath) {
            if (!identifierPath.isReferencedIdentifier()) {
              return;
            }
            const binding = identifierPath.scope.getBinding(
              identifierPath.node.name,
            );
            if (binding && stateBindings.has(binding)) {
              readsRenderState = true;
            }
          },
        });

        if (readsRenderState && mutatesState) {
          fail(
            filePath,
            `store api action "${actionName}" must not read render state while mutating state; use stateRef/applyStateTransition so commit decisions use the latest state`,
          );
        }
      }
    },
  });
}

function checkStoreHasNoUnusedLocalBindings() {
  const filePath = path.join(designDir, "store.jsx");
  if (!fs.existsSync(filePath)) {
    return;
  }

  const ast = parseJSX(filePath);
  traverse(ast, {
    VariableDeclarator(declPath) {
      const { node } = declPath;
      if (node.id.type !== "Identifier" || node.id.name.startsWith("_")) {
        return;
      }
      const binding = declPath.scope.getBinding(node.id.name);
      if (binding && binding.references === 0) {
        fail(
          filePath,
          `local variable "${node.id.name}" is unused; remove stale state snapshots instead of leaving dead reads`,
        );
      }
    },
  });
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
    defaultsExpression = parseExpression(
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
  const tweakStateName = findTweakStateName(ast);
  if (!tweakStateName) {
    fail(
      filePath,
      "harness must read active tweaks via `useTweaks(TWEAK_DEFAULTS)`",
    );
    return;
  }
  traverse(ast, {
    MemberExpression(memberPath) {
      const { node } = memberPath;
      if (
        node.object.type !== "Identifier" ||
        node.object.name !== tweakStateName ||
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

function checkLoansRenderFilteredRows() {
  const filePath = path.join(designDir, "admin-loans.jsx");
  const source = read(filePath);
  // Tab counts and rows must derive from filtered subsets of the store loans…
  if (!/\.loans\.filter\(/.test(source)) {
    fail(
      filePath,
      "AdminLoans must derive loan subsets via store `.loans.filter(...)`",
    );
  }
  if (!hasStoreLoanStatusFilter(filePath, "AdminLoans", "overdue", "===")) {
    fail(
      filePath,
      'AdminLoans overdue count must derive from `st.loans.filter((loan) => loan.status === "overdue")`',
    );
  }
  if (!hasStoreLoanStatusFilter(filePath, "AdminLoans", "active", "!==")) {
    fail(
      filePath,
      'AdminLoans active count must derive from `st.loans.filter((loan) => loan.status !== "overdue")`',
    );
  }
  // …and the table body must render a derived collection, never the raw list.
  if (adminLoansRendersRawStoreLoans(filePath)) {
    fail(
      filePath,
      "AdminLoans must render a derived/filtered collection, not the unfiltered loan list directly",
    );
  }
  if (/\$\{st\.loans\.length\}\s+active/.test(source)) {
    fail(
      filePath,
      "AdminLoans active summary must use the derived active count, not the raw loan list length",
    );
  }
  if (!/subtitle=\{`[^`]*\$\{active\.length\}\s+active/.test(source)) {
    fail(
      filePath,
      "AdminLoans active summary must render `${active.length} active` in the loans header subtitle",
    );
  }
}

function checkAdminDashboardLoanCounts() {
  const filePath = path.join(designDir, "admin-core.jsx");
  const source = read(filePath);
  const activeStat = adminDashboardActiveStatUsesActiveLoansLength(filePath);
  if (!hasStoreLoanStatusFilter(filePath, "AdminDashboard", "overdue", "===")) {
    fail(
      filePath,
      'AdminDashboard overdue count must derive from `st.loans.filter((loan) => loan.status === "overdue")`',
    );
  }
  if (
    !hasStoreLoanStatusFilter(filePath, "AdminDashboard", "activeLoans", "!==")
  ) {
    fail(
      filePath,
      'AdminDashboard activeLoans must derive from `st.loans.filter((loan) => loan.status !== "overdue")`',
    );
  }
  if (
    /label:\s*["']active loans["'][\s\S]*?value:\s*String\(st\.loans\.length\)/.test(
      source,
    )
  ) {
    fail(
      filePath,
      "AdminDashboard active loans stat must render activeLoans.length, not st.loans.length",
    );
  }
  if (!activeStat.foundActiveStat) {
    fail(
      filePath,
      'AdminDashboard must render a StatRail stat labeled "active loans"',
    );
  } else if (activeStat.activeStatHasSpread) {
    fail(
      filePath,
      "AdminDashboard active loans StatRail object must not use spread properties",
    );
  } else if (!activeStat.activeStatIsCorrect) {
    fail(
      filePath,
      "AdminDashboard active loans StatRail value must be String(activeLoans.length)",
    );
  }
  if (/two books are over a week late/i.test(source)) {
    fail(
      filePath,
      "AdminDashboard overdue action copy must use the live overdue count instead of hardcoded book copy",
    );
  }
  if (!/formatOverdueLoanMessage\(overdue\.length\)/.test(source)) {
    fail(
      filePath,
      "AdminDashboard overdue action copy must be rendered through the shared overdue-count formatter",
    );
  }
}

function checkDesignSystemDocColorTokensMatchWebBridge(
  designDocPath,
  webIndexCssPath,
) {
  const documentedRows = parseDesignDocColorRows(designDocPath);
  for (const [docToken, cssToken] of documentedColorTokenSources) {
    const documentedValues = documentedRows.get(docToken);
    if (!documentedValues) {
      fail(designDocPath, `Color Palette table must document ${docToken}`);
      continue;
    }

    for (const [
      index,
      [themeName, selector],
    ] of designDocThemeColumns.entries()) {
      const cssProperties = cssCustomPropertiesForSelector(
        webIndexCssPath,
        selector,
      );
      const cssValue = cssProperties.get(cssToken);
      if (!cssValue) {
        fail(
          webIndexCssPath,
          `${selector} must define ${cssToken} for documented ${docToken}`,
        );
        continue;
      }

      const documentedValue = documentedValues[index];
      if (
        normalizeTokenValue(documentedValue) !== normalizeTokenValue(cssValue)
      ) {
        fail(
          designDocPath,
          `${docToken} ${themeName} value ${documentedValue} must match ${webIndexCssPath} ${selector} ${cssToken}: ${cssValue}`,
        );
      }
    }
  }
}

function markdownSectionBody(source, heading) {
  const lines = source.split("\n");
  const wantedHeading = `## ${heading}`;
  let inFence = false;
  let sectionStart = -1;
  for (const [index, line] of lines.entries()) {
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence;
      continue;
    }
    if (inFence) {
      continue;
    }
    const trimmed = line.trim();
    if (trimmed === wantedHeading) {
      sectionStart = index + 1;
      break;
    }
  }
  if (sectionStart === -1) {
    return null;
  }

  const body = [];
  inFence = false;
  for (let index = sectionStart; index < lines.length; index += 1) {
    const line = lines[index];
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence;
      body.push(line);
      continue;
    }
    if (!inFence && /^##\s+\S/.test(line.trim())) {
      break;
    }
    body.push(line);
  }
  return body.join("\n");
}

function markdownBulletsByLabel(section) {
  const bullets = new Map();
  let current = null;
  let inFence = false;
  for (const line of section.split("\n")) {
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence;
      current = null;
      continue;
    }
    if (inFence) {
      continue;
    }
    const bullet = line.match(/^\s*-\s+([^:]+):\s*(.*)$/);
    if (bullet) {
      current = {
        label: bullet[1].trim(),
        body: [bullet[2].trim()],
      };
      bullets.set(current.label, current.body);
      continue;
    }
    if (current && /^\s+\S/.test(line)) {
      current.body.push(line.trim());
      continue;
    }
    if (line.trim() === "") {
      continue;
    }
    current = null;
  }
  return bullets;
}

function hasSubstantiveGuidance(bodyParts) {
  const body = bodyParts.join(" ").trim();
  const words = body.match(/[A-Za-z0-9][A-Za-z0-9/-]*/g) ?? [];
  return words.length >= 8 && /[.;]/.test(body);
}

function checkDesignSystemDocReaderPatterns(designDocPath) {
  const source = read(designDocPath);
  const section = markdownSectionBody(source, "Reader-Facing Screen Patterns");
  if (section === null) {
    fail(
      designDocPath,
      'Design system docs must include "## Reader-Facing Screen Patterns"',
    );
    return;
  }
  const bullets = markdownBulletsByLabel(section);
  for (const phrase of requiredReaderPatternPhrases) {
    const bodyParts = bullets.get(phrase);
    if (!bodyParts) {
      fail(
        designDocPath,
        `Reader-Facing Screen Patterns section must include a "${phrase}:" bullet`,
      );
      continue;
    }
    if (!hasSubstantiveGuidance(bodyParts)) {
      fail(
        designDocPath,
        `Reader-Facing Screen Patterns "${phrase}" bullet must include substantive guidance`,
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
  targetDesignDocPath = defaultDesignDocPath,
  targetWebIndexCssPath = defaultWebIndexCssPath,
  targetProductionRoots = defaultProductionRoots,
} = {}) {
  const previousDesignDir = designDir;
  designDir = targetDesignDir;
  failures.length = 0;

  try {
    checkHtmlEntrypoints();
    checkTweaksAffectCanvas();
    checkControlledInputsHaveOnChange();
    checkFunctionalStateUpdatersArePure();
    checkStoreApiActionsAvoidRenderStateReads();
    checkStoreHasNoUnusedLocalBindings();
    checkAdminDashboardLoanCounts();
    checkLoansRenderFilteredRows();
    checkDesignSystemDocColorTokensMatchWebBridge(
      targetDesignDocPath,
      targetWebIndexCssPath,
    );
    checkDesignSystemDocReaderPatterns(targetDesignDocPath);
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
  targetDesignDocPath = defaultDesignDocPath,
  targetWebIndexCssPath = defaultWebIndexCssPath,
  targetProductionRoots = defaultProductionRoots,
}) {
  const previousDesignDir = designDir;
  designDir = targetDesignDir;
  failures.length = 0;

  try {
    checkHtmlEntrypoints();
    checkTweaksAffectCanvas();
    checkControlledInputsHaveOnChange();
    checkFunctionalStateUpdatersArePure();
    checkStoreApiActionsAvoidRenderStateReads();
    checkStoreHasNoUnusedLocalBindings();
    checkAdminDashboardLoanCounts();
    checkLoansRenderFilteredRows();
    checkDesignSystemDocColorTokensMatchWebBridge(
      targetDesignDocPath,
      targetWebIndexCssPath,
    );
    checkDesignSystemDocReaderPatterns(targetDesignDocPath);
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
