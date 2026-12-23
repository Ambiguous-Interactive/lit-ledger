/**
 * @fileoverview Disallow raw `dangerouslySetInnerHTML` outside the single
 * sanctioned wrapper `web/src/components/SafeHtml.tsx`. All user /
 * source-supplied prose that may contain HTML (e.g. Calibre `comments`,
 * LibraryThing summaries) must flow through `<SafeHtml>` so it is
 * DOMPurify-sanitized with a strict allowlist and anchor-hardening hook.
 *
 * See .llm/skills/ui-safe-html/SKILL.md for the invariant and allowlist.
 *
 * Escape hatch: the sanitizer itself is exempt — the rule checks the
 * source filename and skips exactly `web/src/components/SafeHtml.tsx`.
 * Matching by basename alone is NOT enough — a new `SafeHtml.tsx` dropped
 * elsewhere in the tree (e.g. `web/src/features/foo/SafeHtml.tsx`) would
 * silently inherit the escape and ship raw dangerouslySetInnerHTML. We
 * check a path suffix so the allowlist only trips for the canonical
 * location.
 */

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
    meta: {
        type: "problem",
        docs: {
            description:
                "Disallow raw `dangerouslySetInnerHTML` outside web/src/components/SafeHtml.tsx.",
            recommended: true,
        },
        schema: [],
        messages: {
            rawDangerousHtml:
                "Use <SafeHtml> instead of raw dangerouslySetInnerHTML. See .llm/skills/ui-safe-html/SKILL.md",
        },
    },
    create(context) {
        const filename = context.filename || context.getFilename?.() || "";
        // Normalize Windows backslashes so the suffix check is cross-
        // platform. We accept either the full `web/src/components/SafeHtml.tsx`
        // suffix (the canonical anchored form used by the repo's
        // checkout) OR the trailing `/components/SafeHtml.tsx` so file
        // paths relative to the `web/` subtree still match. Both forms
        // require the explicit `components/` segment — a loose basename
        // match (`SafeHtml.tsx` anywhere) was the H9 escape.
        const normalized = filename.replace(/\\/g, "/");
        const CANONICAL_SUFFIX = "web/src/components/SafeHtml.tsx";
        const LOOSE_SUFFIX = "/components/SafeHtml.tsx";
        if (
            normalized.endsWith(CANONICAL_SUFFIX) ||
            normalized.endsWith(LOOSE_SUFFIX)
        ) {
            return {};
        }
        return {
            JSXAttribute(node) {
                if (
                    node.name &&
                    node.name.type === "JSXIdentifier" &&
                    node.name.name === "dangerouslySetInnerHTML"
                ) {
                    context.report({
                        node,
                        messageId: "rawDangerousHtml",
                    });
                }
            },
        };
    },
};

export default rule;
