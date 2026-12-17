/**
 * @fileoverview Prevent ReactNode values from being used as truthiness guards.
 *
 * ReactNode includes renderable falsy values such as `0` and `""`. A guard like
 * `description && <div>{description}</div>` silently drops those valid inputs.
 * A nullish-only wrapper guard has the opposite problem: it renders empty
 * structural wrappers for non-rendering values such as `false`, `""`, empty
 * arrays, and empty fragments. Use normalizeRenderableSlot before rendering
 * optional ReactNode values in structural wrappers.
 */

import {
  addReactNodePatternIdentifiers,
  expressionHasReactNodeType,
  isReactNodeType,
  unwrapExpression,
} from "./reactnode-utils.js";

const normalizerExportName = "normalizeRenderableSlot";
const normalizerModule = "@/lib/renderable-slot";

function findVariable(context, name, node) {
  const sourceCode = context.sourceCode;
  let scope = sourceCode?.getScope
    ? sourceCode.getScope(node)
    : context.getScope?.();

  while (scope) {
    const variable = scope.variables.find(
      (candidate) => candidate.name === name,
    );
    if (variable) return variable;
    scope = scope.upper;
  }

  return null;
}

function isNormalizerCall(expr, normalizerVariables, context) {
  const unwrapped = unwrapExpression(expr);
  if (
    unwrapped?.type !== "CallExpression" ||
    unwrapped.callee.type !== "Identifier"
  ) {
    return false;
  }
  const variable = findVariable(
    context,
    unwrapped.callee.name,
    unwrapped.callee,
  );
  return variable !== null && normalizerVariables.has(variable);
}

function variableForIdentifier(context, node) {
  return node.type === "Identifier"
    ? findVariable(context, node.name, node)
    : null;
}

function isNullishExpression(expr) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return false;
  if (unwrapped.type === "Literal" && unwrapped.value === null) return true;
  if (unwrapped.type === "Identifier" && unwrapped.name === "undefined") {
    return true;
  }
  return (
    unwrapped.type === "UnaryExpression" &&
    unwrapped.operator === "void" &&
    unwrapped.argument.type === "Literal" &&
    unwrapped.argument.value === 0
  );
}

function reactNodeNameInTruthinessExpression(expr, reactNodeNames, context) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return null;

  if (expressionHasReactNodeType(unwrapped, context) === true) {
    return context.sourceCode.getText(unwrapped);
  }
  if (unwrapped.type === "Identifier") {
    return reactNodeNames.has(unwrapped.name) ? unwrapped.name : null;
  }
  return null;
}

function reactNodeNameForNullishOperand(
  expr,
  reactNodeNames,
  normalizedSlotVariables,
  normalizerVariables,
  context,
) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return null;
  if (isNormalizerCall(unwrapped, normalizerVariables, context)) return null;
  if (unwrapped.type === "Identifier") {
    const variable = variableForIdentifier(context, unwrapped);
    if (variable !== null && normalizedSlotVariables.has(variable)) {
      return null;
    }
  }
  if (expressionHasReactNodeType(unwrapped, context) === true) {
    return context.sourceCode.getText(unwrapped);
  }
  if (unwrapped.type === "Identifier") {
    return reactNodeNames.has(unwrapped.name) ? unwrapped.name : null;
  }
  return null;
}

function reactNodeNameInNullishComparison(
  expr,
  reactNodeNames,
  normalizedSlotVariables,
  normalizerVariables,
  context,
) {
  const unwrapped = unwrapExpression(expr);
  if (
    !unwrapped ||
    unwrapped.type !== "BinaryExpression" ||
    !["==", "===", "!=", "!=="].includes(unwrapped.operator)
  ) {
    return null;
  }

  if (isNullishExpression(unwrapped.left)) {
    return reactNodeNameForNullishOperand(
      unwrapped.right,
      reactNodeNames,
      normalizedSlotVariables,
      normalizerVariables,
      context,
    );
  }
  if (isNullishExpression(unwrapped.right)) {
    return reactNodeNameForNullishOperand(
      unwrapped.left,
      reactNodeNames,
      normalizedSlotVariables,
      normalizerVariables,
      context,
    );
  }
  return null;
}

function reactNodeNameInNullishPresenceGuard(
  expr,
  reactNodeNames,
  normalizedSlotVariables,
  normalizerVariables,
  presenceGuardVariables,
  context,
) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return null;

  if (unwrapped.type === "Identifier") {
    const variable = variableForIdentifier(context, unwrapped);
    return variable === null
      ? null
      : (presenceGuardVariables.get(variable) ?? null);
  }
  if (unwrapped.type === "LogicalExpression") {
    return (
      reactNodeNameInNullishPresenceGuard(
        unwrapped.left,
        reactNodeNames,
        normalizedSlotVariables,
        normalizerVariables,
        presenceGuardVariables,
        context,
      ) ??
      reactNodeNameInNullishPresenceGuard(
        unwrapped.right,
        reactNodeNames,
        normalizedSlotVariables,
        normalizerVariables,
        presenceGuardVariables,
        context,
      )
    );
  }
  if (unwrapped.type === "UnaryExpression" && unwrapped.operator === "!") {
    return reactNodeNameInNullishPresenceGuard(
      unwrapped.argument,
      reactNodeNames,
      normalizedSlotVariables,
      normalizerVariables,
      presenceGuardVariables,
      context,
    );
  }
  if (unwrapped.type === "SequenceExpression") {
    return reactNodeNameInNullishPresenceGuard(
      unwrapped.expressions[unwrapped.expressions.length - 1],
      reactNodeNames,
      normalizedSlotVariables,
      normalizerVariables,
      presenceGuardVariables,
      context,
    );
  }
  return reactNodeNameInNullishComparison(
    unwrapped,
    reactNodeNames,
    normalizedSlotVariables,
    normalizerVariables,
    context,
  );
}

function isStructuralJsx(expr) {
  const unwrapped = unwrapExpression(expr);
  return unwrapped?.type === "JSXElement" || unwrapped?.type === "JSXFragment";
}

function expressionSourceMatches(expr, name, context) {
  const unwrapped = unwrapExpression(expr);
  return unwrapped ? context.sourceCode.getText(unwrapped) === name : false;
}

function expressionContainsGuardedSlot(expr, name, context) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return false;
  if (expressionSourceMatches(unwrapped, name, context)) return true;

  switch (unwrapped.type) {
    case "ArrayExpression":
      return unwrapped.elements.some(
        (element) =>
          element && expressionContainsGuardedSlot(element, name, context),
      );
    case "ConditionalExpression":
      return (
        expressionContainsGuardedSlot(unwrapped.consequent, name, context) ||
        expressionContainsGuardedSlot(unwrapped.alternate, name, context)
      );
    case "LogicalExpression":
      return (
        expressionContainsGuardedSlot(unwrapped.left, name, context) ||
        expressionContainsGuardedSlot(unwrapped.right, name, context)
      );
    case "SequenceExpression":
      return expressionContainsGuardedSlot(
        unwrapped.expressions[unwrapped.expressions.length - 1],
        name,
        context,
      );
    case "JSXElement":
    case "JSXFragment":
      return jsxContainsGuardedSlot(unwrapped, name, context);
    default:
      return false;
  }
}

function jsxContainsGuardedSlot(node, name, context) {
  return node.children.some((child) => {
    if (child.type !== "JSXExpressionContainer") return false;
    if (child.expression.type === "JSXEmptyExpression") return false;
    return expressionContainsGuardedSlot(child.expression, name, context);
  });
}

function structuralBranchContainsGuardedSlot(expr, name, context) {
  return (
    isStructuralJsx(expr) &&
    jsxContainsGuardedSlot(unwrapExpression(expr), name, context)
  );
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Disallow ReactNode-typed values in truthiness checks because 0 and empty strings are valid renderable nodes.",
      recommended: true,
    },
    schema: [],
    messages: {
      reactNodeTruthiness:
        "`{{name}}` is typed as ReactNode; compare it against null/undefined instead of relying on truthiness.",
      reactNodeNullishWrapper:
        "`{{name}}` is an optional ReactNode used to guard a JSX wrapper; normalize it with normalizeRenderableSlot before rendering the wrapper.",
    },
  },
  create(context) {
    const reactNodeNameScopes = [new Set()];
    const reactNodeAliases = new Set();
    const normalizerVariables = new Set();
    const normalizedSlotVariables = new Set();
    const presenceGuardVariables = new Map();
    const reportedNullishWrapperNodes = new WeakSet();
    const currentReactNodeNames = () =>
      reactNodeNameScopes[reactNodeNameScopes.length - 1];
    const allReactNodeNames = () => {
      const names = new Set();
      for (const scope of reactNodeNameScopes) {
        for (const name of scope) names.add(name);
      }
      return names;
    };

    function enterFunction(node) {
      reactNodeNameScopes.push(new Set());
      for (const param of node.params) {
        addReactNodePatternIdentifiers(
          param,
          param.typeAnnotation,
          currentReactNodeNames(),
          reactNodeAliases,
        );
      }
    }

    function exitFunction() {
      reactNodeNameScopes.pop();
    }

    function reportIfReactNodeTruthiness(expr) {
      const name = reactNodeNameInTruthinessExpression(
        expr,
        allReactNodeNames(),
        context,
      );
      if (!name) return;
      context.report({
        node: expr,
        messageId: "reactNodeTruthiness",
        data: { name },
      });
    }

    function reportIfNullishGuardedJsxWrapper(expr) {
      const unwrapped = unwrapExpression(expr);
      if (!unwrapped) return;

      if (
        unwrapped.type === "LogicalExpression" &&
        unwrapped.operator === "&&" &&
        isStructuralJsx(unwrapped.right)
      ) {
        const name = reactNodeNameInNullishPresenceGuard(
          unwrapped.left,
          allReactNodeNames(),
          normalizedSlotVariables,
          normalizerVariables,
          presenceGuardVariables,
          context,
        );
        if (!name) return;
        if (
          !structuralBranchContainsGuardedSlot(unwrapped.right, name, context)
        ) {
          return;
        }
        if (reportedNullishWrapperNodes.has(unwrapped.left)) return;
        reportedNullishWrapperNodes.add(unwrapped.left);
        context.report({
          node: unwrapped.left,
          messageId: "reactNodeNullishWrapper",
          data: { name },
        });
        return;
      }

      if (
        unwrapped.type === "ConditionalExpression" &&
        (isStructuralJsx(unwrapped.consequent) ||
          isStructuralJsx(unwrapped.alternate))
      ) {
        const name = reactNodeNameInNullishPresenceGuard(
          unwrapped.test,
          allReactNodeNames(),
          normalizedSlotVariables,
          normalizerVariables,
          presenceGuardVariables,
          context,
        );
        if (!name) return;
        if (
          !structuralBranchContainsGuardedSlot(
            unwrapped.consequent,
            name,
            context,
          ) &&
          !structuralBranchContainsGuardedSlot(
            unwrapped.alternate,
            name,
            context,
          )
        ) {
          return;
        }
        if (reportedNullishWrapperNodes.has(unwrapped.test)) return;
        reportedNullishWrapperNodes.add(unwrapped.test);
        context.report({
          node: unwrapped.test,
          messageId: "reactNodeNullishWrapper",
          data: { name },
        });
      }
    }

    return {
      ImportDeclaration(node) {
        if (node.source.value !== normalizerModule) return;
        for (const specifier of node.specifiers) {
          if (
            specifier.type === "ImportSpecifier" &&
            specifier.imported.type === "Identifier" &&
            specifier.imported.name === normalizerExportName
          ) {
            const variable = variableForIdentifier(context, specifier.local);
            if (variable !== null) {
              normalizerVariables.add(variable);
            }
          }
        }
      },
      TSTypeAliasDeclaration(node) {
        if (isReactNodeType(node.typeAnnotation, reactNodeAliases)) {
          reactNodeAliases.add(node.id.name);
        }
      },
      VariableDeclarator(node) {
        if (
          node.id.type === "Identifier" &&
          isReactNodeType(node.id.typeAnnotation, reactNodeAliases)
        ) {
          currentReactNodeNames().add(node.id.name);
        }
        if (node.id.type !== "Identifier" || !node.init) return;
        if (
          node.parent.type === "VariableDeclaration" &&
          node.parent.kind === "const" &&
          isNormalizerCall(node.init, normalizerVariables, context)
        ) {
          const variable = variableForIdentifier(context, node.id);
          if (variable !== null) {
            normalizedSlotVariables.add(variable);
          }
          return;
        }
        const guardedName = reactNodeNameInNullishPresenceGuard(
          node.init,
          allReactNodeNames(),
          normalizedSlotVariables,
          normalizerVariables,
          presenceGuardVariables,
          context,
        );
        if (guardedName) {
          const variable = variableForIdentifier(context, node.id);
          if (variable !== null) {
            presenceGuardVariables.set(variable, guardedName);
          }
        }
      },
      FunctionDeclaration: enterFunction,
      "FunctionDeclaration:exit": exitFunction,
      FunctionExpression: enterFunction,
      "FunctionExpression:exit": exitFunction,
      ArrowFunctionExpression: enterFunction,
      "ArrowFunctionExpression:exit": exitFunction,
      LogicalExpression(node) {
        if (node.operator === "&&" || node.operator === "||") {
          reportIfReactNodeTruthiness(node.left);
        }
        reportIfNullishGuardedJsxWrapper(node);
      },
      ConditionalExpression(node) {
        reportIfReactNodeTruthiness(node.test);
        reportIfNullishGuardedJsxWrapper(node);
      },
      IfStatement(node) {
        reportIfReactNodeTruthiness(node.test);
      },
      WhileStatement(node) {
        reportIfReactNodeTruthiness(node.test);
      },
      DoWhileStatement(node) {
        reportIfReactNodeTruthiness(node.test);
      },
      ForStatement(node) {
        if (node.test) {
          reportIfReactNodeTruthiness(node.test);
        }
      },
      UnaryExpression(node) {
        if (node.operator === "!") {
          reportIfReactNodeTruthiness(node.argument);
        }
      },
      JSXExpressionContainer(node) {
        reportIfNullishGuardedJsxWrapper(node.expression);
      },
    };
  },
};

export default rule;
