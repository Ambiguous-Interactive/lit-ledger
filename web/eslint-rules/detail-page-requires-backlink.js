/**
 * @fileoverview Enforce that nested-route / detail pages render at least
 * one absolute-path back-link or breadcrumb (a `<Link>`, `<NavLink>`, or
 * lowercase `<a>` whose `to` / `href` begins with `/`). Without one, users
 * who deep-link into a detail view have no parent to navigate back to.
 *
 * Scoped to a hardcoded allowlist of known nested-route pages. Update the
 * allowlist below when new detail pages are introduced (Phases 3/4 will
 * retire some of these — remove them at the same time the routes disappear).
 *
 * KNOWN LIMITATIONS (by design — the Playwright spec is the runtime backstop):
 *   - The rule accepts ANY qualifying `<Link to="/...">` anywhere in the
 *     file body, not just near the top of the page's default export. A
 *     file that only has such a link deep inside, say, a loan-row hover
 *     dropdown would pass this rule but might not render a visible back
 *     affordance at the top of the page. The runtime invariant is covered
 *     by `web/e2e/detail-page-backlink.spec.ts`, which asserts a back-text
 *     anchor or a `<nav aria-label="...breadcrumb...">` landmark on the
 *     rendered detail URLs. Keep that spec in sync with this allowlist.
 *   - Alias imports like `import { Link as RouterLink } from "react-router-dom"`
 *     are not detected — the rule matches on the opener identifier
 *     (`Link` / `NavLink` / `a`) literally.
 *
 * See `.llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract`.
 */

// Path suffixes (forward-slash normalized) for the pages this rule guards.
// Match on suffix so the rule works regardless of whether ESLint supplies
// the absolute or repo-relative filename.
//
// Phase 3 retired `/pages/CalibreBookHistory.tsx` as a standalone detail
// page — the route now redirects into `/books/:id?history=open` and the
// actual history view lives in `components/CalibreBookHistoryDialog.tsx`.
// Phase 4 retired `/pages/CalibreLibraryBackup.tsx` — the page has been
// merged into `/settings#backups` and `/backup/calibre` is now a
// redirect-only route. Both wrappers/redirects have no UI of their own,
// so the back-link invariant no longer applies.
const ALLOWLIST_SUFFIXES = [
  "/pages/BookDetail.tsx",
  "/pages/ContactDetail.tsx",
  "/pages/CalibreLibraryDetail.tsx",
];

const LINK_NAMES = new Set(["Link", "NavLink", "a"]);

function isAllowlistedFile(filename) {
  const normalized = filename.replace(/\\/g, "/");
  for (const suffix of ALLOWLIST_SUFFIXES) {
    if (normalized.endsWith(suffix)) return true;
  }
  return false;
}

function getOpenerName(openingElement) {
  const name = openingElement.name;
  if (!name || name.type !== "JSXIdentifier") return null;
  return name.name;
}

function getAttributeValue(openingElement, attrName) {
  for (const attr of openingElement.attributes) {
    if (
      attr.type === "JSXAttribute" &&
      attr.name &&
      attr.name.type === "JSXIdentifier" &&
      attr.name.name === attrName
    ) {
      return attr.value;
    }
  }
  return null;
}

// Returns the first static string value for `to` / `href` or `null` when
// the value is dynamic or missing. We accept: plain string literal, brace-
// wrapped string literal, and template literals whose first quasi starts
// with `/` (e.g. `{`/books/${id}/edit`}` — treated as starting with "/").
function extractLeadingLiteralPath(value) {
  if (!value) return null;
  if (value.type === "Literal" && typeof value.value === "string") {
    return value.value;
  }
  if (value.type === "JSXExpressionContainer") {
    const expr = value.expression;
    if (!expr) return null;
    if (expr.type === "Literal" && typeof expr.value === "string") {
      return expr.value;
    }
    if (expr.type === "TemplateLiteral") {
      if (expr.quasis.length > 0) {
        return expr.quasis[0].value.raw;
      }
    }
  }
  return null;
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Nested-route pages must render an absolute-path back-link or breadcrumb.",
      recommended: true,
    },
    schema: [],
    messages: {
      missingBacklink:
        'Detail / nested-route pages must render a back-link or breadcrumb (<Link to="/...">) so users can navigate up. See .llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract.',
    },
  },
  create(context) {
    const filename = context.filename || context.getFilename?.() || "";
    if (!isAllowlistedFile(filename)) return {};

    let hasAbsolutePathLink = false;
    let programNode = null;

    return {
      Program(node) {
        programNode = node;
      },
      JSXOpeningElement(node) {
        if (hasAbsolutePathLink) return;
        const name = getOpenerName(node);
        if (!name || !LINK_NAMES.has(name)) return;
        const to = extractLeadingLiteralPath(getAttributeValue(node, "to"));
        const href = extractLeadingLiteralPath(
          getAttributeValue(node, "href"),
        );
        const candidate = to ?? href;
        if (candidate && candidate.startsWith("/")) {
          hasAbsolutePathLink = true;
        }
      },
      "Program:exit"() {
        if (!hasAbsolutePathLink && programNode) {
          context.report({ node: programNode, messageId: "missingBacklink" });
        }
      },
    };
  },
};

export default rule;
