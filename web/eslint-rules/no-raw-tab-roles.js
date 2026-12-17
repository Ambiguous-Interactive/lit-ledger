/**
 * @fileoverview Keep tab semantics centralized in components/ui/tabs.tsx.
 *
 * Raw `role="tab"`, `role="tablist"`, and `role="tabpanel"` markup easily
 * drifts out of sync: triggers can reference panels that are conditionally
 * unmounted, keyboard behavior diverges, and roving tabindex implementations
 * get duplicated. Use the shared Tabs primitive instead.
 */

const TAB_ROLES = new Set(["tab", "tablist", "tabpanel"]);

function isTabsPrimitive(filename) {
  const normalized = filename.replace(/\\/g, "/");
  return (
    normalized.endsWith("web/src/components/ui/tabs.tsx") ||
    normalized.endsWith("/components/ui/tabs.tsx")
  );
}

function getAttributeName(attr) {
  return attr.name?.type === "JSXIdentifier" ? attr.name.name : null;
}

function unwrapExpression(expr) {
  let current = expr;
  while (
    current &&
    (current.type === "ChainExpression" ||
      current.type === "TSAsExpression" ||
      current.type === "TSTypeAssertion" ||
      current.type === "TSNonNullExpression")
  ) {
    current = current.expression;
  }
  return current;
}

function getTypeStringValues(expr, context) {
  const services = context.sourceCode?.parserServices ?? context.parserServices;
  if (!services?.program || !services?.esTreeNodeToTSNodeMap) return null;

  const tsNode = services.esTreeNodeToTSNodeMap.get(expr);
  if (!tsNode) return null;

  const checker = services.program.getTypeChecker();
  const type = checker.getTypeAtLocation(tsNode);
  const types =
    typeof type.isUnion === "function" && type.isUnion()
      ? type.types
      : [type];
  const values = [];

  for (const part of types) {
    if (typeof part.isStringLiteral === "function" && part.isStringLiteral()) {
      values.push(part.value);
    }
  }

  return values.length > 0 ? values : null;
}

function findVariable(context, name, node) {
  const sourceCode = context.sourceCode;
  let scope = sourceCode?.getScope
    ? sourceCode.getScope(node)
    : context.getScope?.();

  while (scope) {
    const variable = scope.variables.find((candidate) => candidate.name === name);
    if (variable) return variable;
    scope = scope.upper;
  }

  return null;
}

function getStaticPropertyName(property, computed) {
  if (property.type === "Identifier" && !computed) return property.name;
  if (property.type === "Literal" && typeof property.value === "string") {
    return property.value;
  }
  return null;
}

function getStaticValue(expr, context, seen = new Set()) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped || seen.has(unwrapped)) return null;
  seen.add(unwrapped);

  if (unwrapped.type === "Literal" && typeof unwrapped.value === "string") {
    return unwrapped.value;
  }

  if (
    unwrapped.type === "TemplateLiteral" &&
    unwrapped.expressions.length === 0 &&
    unwrapped.quasis.length === 1
  ) {
    return unwrapped.quasis[0].value.cooked ?? unwrapped.quasis[0].value.raw;
  }

  if (unwrapped.type === "Identifier") {
    const variable = findVariable(context, unwrapped.name, unwrapped);
    const declaration = variable?.defs.find(
      (definition) =>
        definition.type === "Variable" &&
        definition.node?.type === "VariableDeclarator" &&
        definition.node.id.type === "Identifier",
    )?.node;
    if (declaration?.init) {
      return getStaticValue(declaration.init, context, seen);
    }

    const typeValues = getTypeStringValues(unwrapped, context);
    return typeValues?.length === 1 ? typeValues[0] : null;
  }

  if (unwrapped.type === "ObjectExpression") {
    const values = new Map();
    for (const property of unwrapped.properties) {
      if (property.type !== "Property") continue;
      const name = getStaticPropertyName(property.key, property.computed);
      if (!name) continue;
      const value = getStaticValue(property.value, context, seen);
      if (value) values.set(name, value);
    }
    return values;
  }

  if (unwrapped.type === "MemberExpression") {
    const object = getStaticValue(unwrapped.object, context, seen);
    const property = getStaticPropertyName(unwrapped.property, unwrapped.computed);
    if (object instanceof Map && property) {
      return object.get(property) ?? null;
    }

    const typeValues = getTypeStringValues(unwrapped, context);
    return typeValues?.length === 1 ? typeValues[0] : null;
  }

  const typeValues = getTypeStringValues(unwrapped, context);
  return typeValues?.length === 1 ? typeValues[0] : null;
}

function getStaticStringValue(value, context) {
  if (!value) return null;
  if (value.type === "Literal" && typeof value.value === "string") {
    return value.value;
  }
  if (value.type === "JSXExpressionContainer") {
    return getStaticValue(value.expression, context);
  }
  return null;
}

function roleTokensIncludeTabRole(role) {
  return role
    .trim()
    .split(/\s+/)
    .some((token) => TAB_ROLES.has(token));
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Disallow raw tab ARIA roles outside the shared Tabs primitive.",
      recommended: true,
    },
    schema: [],
    messages: {
      rawTabRole:
        'Use components/ui/tabs instead of raw role="{{role}}" markup so aria-controls, keyboard navigation, and mounted tabpanels stay consistent.',
    },
  },
  create(context) {
    const filename = context.filename || context.getFilename?.() || "";
    if (isTabsPrimitive(filename)) return {};

    return {
      JSXAttribute(node) {
        if (getAttributeName(node) !== "role") return;
        const role = getStaticStringValue(node.value, context);
        if (!role || !roleTokensIncludeTabRole(role)) return;
        context.report({
          node,
          messageId: "rawTabRole",
          data: { role },
        });
      },
    };
  },
};

export default rule;
