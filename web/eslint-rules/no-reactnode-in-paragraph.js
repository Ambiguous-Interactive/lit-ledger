/**
 * @fileoverview Prevent invalid HTML from unconstrained ReactNode content.
 *
 * A prop or local typed as React.ReactNode can legally be a block element,
 * list, fragment, or another paragraph. Rendering that value directly inside
 * `<p>` silently relies on callers passing only phrasing content. Prefer a
 * neutral wrapper (`div`, `span` with a narrowed prop type, etc.) or narrow the
 * public contract to text/phrasing content.
 */

import {
  addReactNodePatternIdentifiers,
  expressionHasReactNodeType,
  isReactNodeType,
  unwrapExpression,
} from "./reactnode-utils.js";

function reactNodeNameInExpression(expr, reactNodeNames, context) {
  const unwrapped = unwrapExpression(expr);
  if (!unwrapped) return null;

  if (unwrapped.type === "LogicalExpression") {
    if (unwrapped.operator === "&&") {
      return reactNodeNameInExpression(
        unwrapped.right,
        reactNodeNames,
        context,
      );
    }
    return (
      reactNodeNameInExpression(unwrapped.left, reactNodeNames, context) ??
      reactNodeNameInExpression(unwrapped.right, reactNodeNames, context)
    );
  }
  if (unwrapped.type === "ConditionalExpression") {
    return (
      reactNodeNameInExpression(
        unwrapped.consequent,
        reactNodeNames,
        context,
      ) ??
      reactNodeNameInExpression(unwrapped.alternate, reactNodeNames, context)
    );
  }
  if (unwrapped.type === "SequenceExpression") {
    return reactNodeNameInExpression(
      unwrapped.expressions[unwrapped.expressions.length - 1],
      reactNodeNames,
      context,
    );
  }
  if (expressionHasReactNodeType(unwrapped, context) === true) {
    return context.sourceCode.getText(unwrapped);
  }
  if (unwrapped.type === "Identifier") {
    return reactNodeNames.has(unwrapped.name) ? unwrapped.name : null;
  }
  return null;
}

function isParagraphElement(node) {
  return (
    node.openingElement.name.type === "JSXIdentifier" &&
    node.openingElement.name.name === "p"
  );
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Disallow ReactNode-typed values rendered directly inside <p>.",
      recommended: true,
    },
    schema: [],
    messages: {
      reactNodeInParagraph:
        "`{{name}}` is typed as ReactNode and may contain block content; render it in a non-paragraph wrapper or narrow the prop type.",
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
      JSXElement(node) {
        if (!isParagraphElement(node)) return;

        for (const child of node.children) {
          if (child.type !== "JSXExpressionContainer") continue;
          const name = reactNodeNameInExpression(
            child.expression,
            allReactNodeNames(),
            context,
          );
          if (!name) continue;
          context.report({
            node: child,
            messageId: "reactNodeInParagraph",
            data: { name },
          });
        }
      },
    };
  },
};

export default rule;
