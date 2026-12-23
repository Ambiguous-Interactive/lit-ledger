/**
 * @fileoverview Enforce that every rendered `<StatCard>` is either a link,
 * an explicit `as="static"` opt-out, or wrapped in an ancestor `<Link>` /
 * `<NavLink>` / `<a>` carrying a `to` or `href` attribute.
 *
 * A "stat-shaped" surface — large count + label — reads as clickable. A
 * bare `<div>` StatCard that is neither a link nor nested inside one is a
 * dead click target, which the redesign plan deliberately forbids. See
 * `.llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract`.
 *
 * Exemptions:
 *   - `web/src/components/StatCard.tsx` — the primitive itself.
 *   - `web/src/components/__tests__/**` — tests legitimately instantiate
 *     all branches (including bare + static) and the runtime assertions
 *     are covered by the stat-card-link-contract Vitest suite.
 *
 * Known limitation: alias imports like `import { StatCard as Foo }` are
 * not detected — the rule matches on the opener identifier `StatCard`
 * literally. The belt-guard shell script and the runtime Playwright /
 * Vitest contracts provide a defense-in-depth backstop.
 */

const EXEMPT_PATH_SUFFIXES = [
  "/components/StatCard.tsx",
  "/components/__tests__/",
];

const ANCESTOR_LINK_NAMES = new Set(["Link", "NavLink", "a"]);

function getOpenerName(openingElement) {
  const name = openingElement.name;
  if (!name || name.type !== "JSXIdentifier") {
    return null;
  }
  return name.name;
}

function getAttribute(openingElement, attrName) {
  for (const attr of openingElement.attributes) {
    if (
      attr.type === "JSXAttribute" &&
      attr.name &&
      attr.name.type === "JSXIdentifier" &&
      attr.name.name === attrName
    ) {
      return attr;
    }
  }
  return null;
}

function attributeHasNonEmptyStringValue(attr) {
  if (!attr || !attr.value) {
    return false;
  }
  const v = attr.value;
  if (v.type === "Literal" && typeof v.value === "string") {
    return v.value.length > 0;
  }
  if (v.type === "JSXExpressionContainer") {
    const expr = v.expression;
    if (!expr) return false;
    if (expr.type === "Literal") {
      if (typeof expr.value === "string") return expr.value.length > 0;
      // non-string literal (null/number/boolean) — treat as absent.
      return false;
    }
    if (expr.type === "TemplateLiteral") {
      // Any expression or non-empty quasi counts as non-empty.
      if (expr.expressions.length > 0) return true;
      for (const q of expr.quasis) {
        if (q.value.raw.length > 0) return true;
      }
      return false;
    }
    // Other expressions (Identifier, MemberExpression, etc.) — assume
    // the author wired a runtime value; treat as non-empty. Detecting
    // always-empty runtime values is outside AST reach.
    return true;
  }
  return false;
}

function attributeHasStaticValue(attr, expected) {
  if (!attr || !attr.value) return false;
  const v = attr.value;
  if (v.type === "Literal") {
    return v.value === expected;
  }
  if (v.type === "JSXExpressionContainer") {
    const expr = v.expression;
    return (
      expr && expr.type === "Literal" && expr.value === expected
    );
  }
  return false;
}

function hasAncestorLink(node) {
  let parent = node.parent;
  while (parent) {
    if (parent.type === "JSXElement") {
      const opener = parent.openingElement;
      const name = opener && getOpenerName(opener);
      if (name && ANCESTOR_LINK_NAMES.has(name)) {
        const toAttr = getAttribute(opener, "to");
        const hrefAttr = getAttribute(opener, "href");
        if (
          attributeHasNonEmptyStringValue(toAttr) ||
          attributeHasNonEmptyStringValue(hrefAttr)
        ) {
          return true;
        }
      }
    }
    parent = parent.parent;
  }
  return false;
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "<StatCard> must have a `to`, an `as=\"static\"` opt-out, or an ancestor Link/NavLink/a.",
      recommended: true,
    },
    schema: [],
    messages: {
      statCardMustLink:
        'StatCard must be wrapped in a <Link to=...> or have a `to` prop (or set `as="static"` for deliberately non-navigable stats). See .llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract.',
    },
  },
  create(context) {
    const filename = context.filename || context.getFilename?.() || "";
    const normalized = filename.replace(/\\/g, "/");
    for (const suffix of EXEMPT_PATH_SUFFIXES) {
      if (normalized.includes(suffix)) {
        return {};
      }
    }

    return {
      JSXOpeningElement(node) {
        const name = getOpenerName(node);
        if (name !== "StatCard") return;

        // `to` prop with non-empty value.
        const toAttr = getAttribute(node, "to");
        if (attributeHasNonEmptyStringValue(toAttr)) return;

        // `href` prop with non-empty value (rare alias path).
        const hrefAttr = getAttribute(node, "href");
        if (attributeHasNonEmptyStringValue(hrefAttr)) return;

        // `as="static"` opt-out (preferred typed form).
        const asAttr = getAttribute(node, "as");
        if (attributeHasStaticValue(asAttr, "static")) return;

        // Ancestor `<Link>` / `<NavLink>` / `<a>` with a to/href.
        if (hasAncestorLink(node)) return;

        context.report({ node, messageId: "statCardMustLink" });
      },
    };
  },
};

export default rule;
