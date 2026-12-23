/**
 * @fileoverview Enforce media-source coverage in book-rendering JSX.
 *
 * Any component function that both (a) accesses `book.title` AND
 * (b) accesses `book.source` in its JSX must also render at least one
 * `<SourceBadge>` in the same component body, unless ANY JSX opener in
 * that component carries the escape-hatch attribute
 * `data-source-badge-override="allowed"`.
 *
 * Why this narrow AST pattern: the "rendering a book" fingerprint varies
 * across the codebase (grid rows, list rows, detail pages). Gating on the
 * co-occurrence of `book.title` + `book.source` keeps false positives off
 * export-table and print-view components that mention `book.title` for
 * display-only purposes without otherwise engaging source semantics.
 *
 * Destructuring: when a component destructures `{ title, source } = book`,
 * references to `title` / `source` are treated as equivalent to
 * `book.title` / `book.source`. The rule tracks destructured bindings
 * whose initializer resolves (directly or transitively) to a `book`-like
 * identifier.
 *
 * See .llm/skills/media-source-coverage/SKILL.md for the invariant this rule
 * enforces.
 */

const BOOK_IDENT_RE = /^(book|props)$/;

function isBookIdentifierName(name) {
  return typeof name === "string" && BOOK_IDENT_RE.test(name);
}

function isBookMemberAccess(node, field, bookAliases) {
  // `book.<field>` OR destructured `book.<field>` via `(book) => book.field`.
  if (
    node.type === "MemberExpression" &&
    !node.computed &&
    node.property &&
    node.property.type === "Identifier" &&
    node.property.name === field
  ) {
    const obj = node.object;
    if (obj.type === "Identifier" && isBookIdentifierName(obj.name)) {
      return true;
    }
    if (obj.type === "Identifier" && bookAliases.has(obj.name)) {
      return true;
    }
    // Also accept `props.book.field` or `data.book.field`.
    if (
      obj.type === "MemberExpression" &&
      !obj.computed &&
      obj.property &&
      obj.property.type === "Identifier" &&
      obj.property.name === "book"
    ) {
      return true;
    }
  }
  return false;
}

function hasSourceBadgeJSX(functionNode) {
  let found = false;
  // Walk function body statements; look for any JSXOpeningElement named
  // "SourceBadge" (self-closing or not). The AST walker is authoritative;
  // we deliberately do not fall back to raw-text scanning because that
  // generated false positives on comments that merely mention the token.
  function visit(node) {
    if (found || !node || typeof node !== "object") return;
    if (Array.isArray(node)) {
      for (const child of node) visit(child);
      return;
    }
    if (
      node.type === "JSXOpeningElement" &&
      node.name &&
      node.name.type === "JSXIdentifier" &&
      node.name.name === "SourceBadge"
    ) {
      found = true;
      return;
    }
    for (const key of Object.keys(node)) {
      if (key === "parent" || key === "loc" || key === "range") continue;
      const val = node[key];
      if (val && typeof val === "object") visit(val);
    }
  }
  visit(functionNode.body);
  return found;
}

function hasOverrideAttributeOnAnyOpener(functionNode) {
  let has = false;
  function visit(node) {
    if (has || !node || typeof node !== "object") return;
    if (Array.isArray(node)) {
      for (const c of node) visit(c);
      return;
    }
    if (node.type === "JSXOpeningElement" && Array.isArray(node.attributes)) {
      for (const attr of node.attributes) {
        if (
          attr.type === "JSXAttribute" &&
          attr.name &&
          attr.name.type === "JSXIdentifier" &&
          attr.name.name === "data-source-badge-override"
        ) {
          const v = attr.value;
          if (v && v.type === "Literal" && v.value === "allowed") {
            has = true;
            return;
          }
          if (
            v &&
            v.type === "JSXExpressionContainer" &&
            v.expression &&
            v.expression.type === "Literal" &&
            v.expression.value === "allowed"
          ) {
            has = true;
            return;
          }
        }
      }
    }
    for (const key of Object.keys(node)) {
      if (key === "parent" || key === "loc" || key === "range") continue;
      const val = node[key];
      if (val && typeof val === "object") visit(val);
    }
  }
  visit(functionNode.body);
  return has;
}

function containsJSX(functionNode) {
  let jsxFound = false;
  function visit(node) {
    if (jsxFound || !node || typeof node !== "object") return;
    if (Array.isArray(node)) {
      for (const c of node) visit(c);
      return;
    }
    if (
      node.type === "JSXElement" ||
      node.type === "JSXFragment" ||
      node.type === "JSXOpeningElement"
    ) {
      jsxFound = true;
      return;
    }
    for (const key of Object.keys(node)) {
      if (key === "parent" || key === "loc" || key === "range") continue;
      const val = node[key];
      if (val && typeof val === "object") visit(val);
    }
  }
  visit(functionNode.body);
  return jsxFound;
}

/**
 * Collect destructured aliases whose source resolves to a `book`-like
 * identifier (either a parameter named book/props, another alias already
 * in the set, or a MemberExpression ending in `.book`).
 *
 * Handles three shapes:
 *   const { title, source } = book;
 *   const { title: t, source: s } = book;
 *   const { title, source } = props.book;
 *
 * Also seeds the alias set with parameter patterns like `({book})` where
 * the component argument is destructured directly; in that case inner
 * fields like `title` / `source` map to `book.title` / `book.source`.
 */
function collectBookAliases(functionNode) {
  const titleAliases = new Set();
  const sourceAliases = new Set();
  const bookObjectAliases = new Set();

  // Seed from parameters: `function Foo({ book })` makes `book` a known
  // book identifier. `function Foo({ title, source })` is the
  // already-destructured shape — title/source come directly from a
  // book-shaped prop object.
  if (Array.isArray(functionNode.params)) {
    for (const param of functionNode.params) {
      collectFromPattern(param, /*fromBook=*/ true);
    }
  }

  function collectFromPattern(pattern, fromBook) {
    if (!pattern) return;
    if (pattern.type === "ObjectPattern") {
      for (const prop of pattern.properties ?? []) {
        if (prop.type === "Property") {
          const keyName =
            prop.key && prop.key.type === "Identifier" ? prop.key.name : null;
          const valueNode = prop.value;
          if (!valueNode) continue;
          if (valueNode.type === "Identifier") {
            if (fromBook && keyName === "title") {
              titleAliases.add(valueNode.name);
            }
            if (fromBook && keyName === "source") {
              sourceAliases.add(valueNode.name);
            }
            if (keyName === "book") {
              bookObjectAliases.add(valueNode.name);
            }
          } else if (
            valueNode.type === "ObjectPattern" ||
            valueNode.type === "ArrayPattern" ||
            valueNode.type === "AssignmentPattern"
          ) {
            // Nested pattern (`{ book: { title } }`) — recurse.
            collectFromPattern(
              valueNode,
              fromBook && keyName === "book" ? true : fromBook,
            );
          }
        }
      }
    } else if (pattern.type === "AssignmentPattern") {
      collectFromPattern(pattern.left, fromBook);
    }
  }

  function initResolvesToBook(initNode) {
    if (!initNode) return false;
    if (initNode.type === "Identifier") {
      return (
        isBookIdentifierName(initNode.name) ||
        bookObjectAliases.has(initNode.name)
      );
    }
    if (
      initNode.type === "MemberExpression" &&
      !initNode.computed &&
      initNode.property &&
      initNode.property.type === "Identifier" &&
      initNode.property.name === "book"
    ) {
      return true;
    }
    return false;
  }

  // Walk the body for `const { ... } = <book-expr>;` destructurings.
  function walk(node) {
    if (!node || typeof node !== "object") return;
    if (Array.isArray(node)) {
      for (const c of node) walk(c);
      return;
    }
    if (node.type === "VariableDeclarator") {
      if (
        node.id &&
        node.id.type === "ObjectPattern" &&
        initResolvesToBook(node.init)
      ) {
        for (const prop of node.id.properties ?? []) {
          if (prop.type !== "Property") continue;
          const keyName =
            prop.key && prop.key.type === "Identifier" ? prop.key.name : null;
          const valueNode = prop.value;
          if (!valueNode || valueNode.type !== "Identifier") continue;
          if (keyName === "title") titleAliases.add(valueNode.name);
          if (keyName === "source") sourceAliases.add(valueNode.name);
          if (keyName === "book") bookObjectAliases.add(valueNode.name);
        }
      }
    }
    for (const key of Object.keys(node)) {
      if (key === "parent" || key === "loc" || key === "range") continue;
      const val = node[key];
      if (val && typeof val === "object") walk(val);
    }
  }
  walk(functionNode.body);

  return { titleAliases, sourceAliases, bookObjectAliases };
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        'Components that render both `book.title` and `book.source` must also render <SourceBadge> (or carry data-source-badge-override="allowed").',
      recommended: true,
    },
    schema: [],
    messages: {
      missingSourceBadge:
        "This component renders book.title and book.source but does not render <SourceBadge>. " +
        "Add <SourceBadge source={book.source} /> or mark an opener with " +
        'data-source-badge-override="allowed" if a badge truly does not apply. ' +
        "See .llm/skills/media-source-coverage/SKILL.md.",
    },
  },
  create(context) {
    function check(functionNode) {
      if (!containsJSX(functionNode)) return;

      const { titleAliases, sourceAliases, bookObjectAliases } =
        collectBookAliases(functionNode);

      let hasTitle = false;
      let hasSource = false;
      function scan(node) {
        if ((hasTitle && hasSource) || !node || typeof node !== "object") {
          return;
        }
        if (Array.isArray(node)) {
          for (const c of node) scan(c);
          return;
        }
        if (!hasTitle && isBookMemberAccess(node, "title", bookObjectAliases)) {
          hasTitle = true;
        }
        if (
          !hasSource &&
          isBookMemberAccess(node, "source", bookObjectAliases)
        ) {
          hasSource = true;
        }
        // Identifier reference of a destructured alias counts the
        // same as `book.<field>`. Skip the alias-binding sites
        // themselves (property keys and destructuring patterns) so
        // the DECLARATION of the alias doesn't satisfy the rule
        // by itself — we want the USE of title/source in JSX.
        if (
          node.type === "Identifier" &&
          (titleAliases.has(node.name) || sourceAliases.has(node.name))
        ) {
          // Skip binding positions: ObjectPattern property values
          // and VariableDeclarator ids are declarations, not uses.
          const parent = node.parent;
          const isDeclaration =
            parent &&
            ((parent.type === "Property" && parent.value === node) ||
              (parent.type === "VariableDeclarator" && parent.id === node) ||
              parent.type === "ObjectPattern" ||
              parent.type === "ArrayPattern");
          if (!isDeclaration) {
            if (titleAliases.has(node.name)) hasTitle = true;
            if (sourceAliases.has(node.name)) hasSource = true;
          }
        }
        for (const key of Object.keys(node)) {
          if (key === "parent" || key === "loc" || key === "range") continue;
          const val = node[key];
          if (val && typeof val === "object") scan(val);
        }
      }
      scan(functionNode.body);

      if (!hasTitle || !hasSource) return;
      if (hasSourceBadgeJSX(functionNode)) return;
      if (hasOverrideAttributeOnAnyOpener(functionNode)) return;

      context.report({
        node: functionNode,
        messageId: "missingSourceBadge",
      });
    }
    return {
      FunctionDeclaration: check,
      FunctionExpression: check,
      ArrowFunctionExpression: check,
    };
  },
};

export default rule;
