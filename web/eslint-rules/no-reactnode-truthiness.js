/**
 * @fileoverview Prevent ReactNode values from being used as truthiness guards.
 *
 * ReactNode includes renderable falsy values such as `0` and `""`. A guard like
 * `description && <div>{description}</div>` silently drops those valid inputs.
 * Use an explicit null/undefined comparison before conditional rendering.
 */

import {
  addReactNodePatternIdentifiers,
  expressionHasReactNodeType,
  isReactNodeType,
  unwrapExpression,
} from "./reactnode-utils.js";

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
    },
  },
  create(context) {
    const reactNodeNameScopes = [new Set()];
    const reactNodeAliases = new Set();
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

    return {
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
      },
      ConditionalExpression(node) {
        reportIfReactNodeTruthiness(node.test);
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
    };
  },
};

export default rule;
