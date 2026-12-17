/**
 * @fileoverview In tests, a DOM query result must be asserted before reading
 * attributes, classes, or text from it. `expect(node?.getAttribute(...))`
 * turns a missing element into `undefined`/fallback noise instead of the clear
 * failure we need when markup changes.
 */

const TEST_FILE_RE =
  /(?:^|[/\\])(?:__tests__[/\\].*|.*\.(?:test|spec)\.[cm]?[jt]sx?)$/;
const DOM_QUERY_METHODS = new Set([
  "querySelector",
  "closest",
  "getElementById",
  "getByTestId",
  "queryByTestId",
]);
const TESTING_LIBRARY_QUERY_RE = /^(?:find|get|query)(?:All)?By[A-Z]/;

function methodNameFromCall(call) {
  const callee = call?.callee;
  if (!callee || callee.type !== "MemberExpression") return null;
  const property = callee.property;
  if (!property) return null;
  if (property.type === "Identifier") return property.name;
  if (property.type === "Literal" && typeof property.value === "string") {
    return property.value;
  }
  return null;
}

function unwrapExpression(expr) {
  let current = expr;
  while (
    current &&
    (current.type === "ChainExpression" ||
      current.type === "AwaitExpression" ||
      current.type === "TSAsExpression" ||
      current.type === "TSTypeAssertion" ||
      current.type === "TSNonNullExpression")
  ) {
    current =
      current.type === "AwaitExpression" ? current.argument : current.expression;
  }
  return current;
}

function isDomQueryCall(expr) {
  const unwrapped = unwrapExpression(expr);
  const methodName = methodNameFromCall(unwrapped);
  return (
    unwrapped?.type === "CallExpression" &&
    (DOM_QUERY_METHODS.has(methodName) ||
      TESTING_LIBRARY_QUERY_RE.test(methodName ?? ""))
  );
}

function isDomQueryReadBase(expr, domVars) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return false;
  if (unwrapped.type === "Identifier") return domVars.has(unwrapped.name);
  if (isDomQueryCall(unwrapped)) return true;
  if (unwrapped.type === "MemberExpression") {
    return isDomQueryReadBase(unwrapped.object, domVars);
  }
  if (unwrapped.type === "CallExpression") {
    const callee = unwrapExpression(unwrapped.callee);
    if (callee?.type === "MemberExpression") {
      return isDomQueryReadBase(callee.object, domVars);
    }
  }
  return false;
}

function containsOptionalDomRead(expr, domVars) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return false;

  if (
    (unwrapped.type === "MemberExpression" ||
      unwrapped.type === "CallExpression") &&
    unwrapped.optional
  ) {
    const base =
      unwrapped.type === "MemberExpression"
        ? unwrapped.object
        : unwrapExpression(unwrapped.callee)?.object;
    if (isDomQueryReadBase(base, domVars)) return true;
  }

  switch (unwrapped.type) {
    case "CallExpression":
      return (
        containsOptionalDomRead(unwrapped.callee, domVars) ||
        unwrapped.arguments.some((arg) => containsOptionalDomRead(arg, domVars))
      );
    case "MemberExpression":
      return containsOptionalDomRead(unwrapped.object, domVars);
    case "LogicalExpression":
    case "BinaryExpression":
      return (
        containsOptionalDomRead(unwrapped.left, domVars) ||
        containsOptionalDomRead(unwrapped.right, domVars)
      );
    case "ConditionalExpression":
      return (
        containsOptionalDomRead(unwrapped.test, domVars) ||
        containsOptionalDomRead(unwrapped.consequent, domVars) ||
        containsOptionalDomRead(unwrapped.alternate, domVars)
      );
    case "TemplateLiteral":
      return unwrapped.expressions.some((part) =>
        containsOptionalDomRead(part, domVars),
      );
    case "ArrayExpression":
      return unwrapped.elements.some((part) =>
        containsOptionalDomRead(part, domVars),
      );
    default:
      return false;
  }
}

function isExpectCall(node) {
  return node?.callee?.type === "Identifier" && node.callee.name === "expect";
}

function addPatternIdentifiers(pattern, names) {
  if (!pattern) return;
  switch (pattern.type) {
    case "Identifier":
      names.add(pattern.name);
      break;
    case "ArrayPattern":
      for (const element of pattern.elements) addPatternIdentifiers(element, names);
      break;
    case "ObjectPattern":
      for (const property of pattern.properties) {
        if (property.type === "RestElement") {
          addPatternIdentifiers(property.argument, names);
        } else {
          addPatternIdentifiers(property.value, names);
        }
      }
      break;
    case "AssignmentPattern":
      addPatternIdentifiers(pattern.left, names);
      break;
    case "RestElement":
      addPatternIdentifiers(pattern.argument, names);
      break;
    default:
      break;
  }
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Require explicit DOM query existence assertions before attribute/class/text reads in tests.",
      recommended: true,
    },
    schema: [],
    messages: {
      optionalDomRead:
        "Assert the queried DOM element exists before reading from it; optional chaining in expect() can hide missing markup.",
    },
  },
  create(context) {
    const filename = context.filename || context.getFilename?.() || "";
    if (!TEST_FILE_RE.test(filename.replace(/\\/g, "/"))) return {};

    const domVarScopes = [new Set()];
    const currentDomVars = () => domVarScopes[domVarScopes.length - 1];
    const allDomVars = () => {
      const names = new Set();
      for (const scope of domVarScopes) {
        for (const name of scope) names.add(name);
      }
      return names;
    };

    return {
      FunctionDeclaration() {
        domVarScopes.push(new Set());
      },
      "FunctionDeclaration:exit"() {
        domVarScopes.pop();
      },
      FunctionExpression() {
        domVarScopes.push(new Set());
      },
      "FunctionExpression:exit"() {
        domVarScopes.pop();
      },
      ArrowFunctionExpression() {
        domVarScopes.push(new Set());
      },
      "ArrowFunctionExpression:exit"() {
        domVarScopes.pop();
      },
      VariableDeclarator(node) {
        if (isDomQueryCall(node.init)) {
          addPatternIdentifiers(node.id, currentDomVars());
        }
      },
      AssignmentExpression(node) {
        if (isDomQueryCall(node.right)) {
          addPatternIdentifiers(node.left, currentDomVars());
        }
      },
      CallExpression(node) {
        if (!isExpectCall(node) || node.arguments.length === 0) return;
        if (containsOptionalDomRead(node.arguments[0], allDomVars())) {
          context.report({
            node: node.arguments[0],
            messageId: "optionalDomRead",
          });
        }
      },
    };
  },
};

export default rule;
