/**
 * @fileoverview Enforce that every rendered `<StatCard>` declares its
 * zero-count behavior explicitly. A stat surface that silently disappears
 * (or worse, displays `0` with no context) is a UX bug — the design plan
 * requires the call-site to make the choice visible.
 *
 * Pass conditions (any one):
 *   - `hideWhenZero` prop present (any value) — the default policy: the
 *     card hides when its count is zero.
 *   - `showWhenZero` prop present — opt in to rendering at zero (e.g.
 *     onboarding tiles where presence itself is the signal).
 *   - `data-stat-card-zero-policy="rationale"` attribute — escape hatch
 *     for cases where the zero-count behavior is upstream / external.
 *     Mirrors the `as="static"` opt-out for `stat-card-must-link`.
 *
 * Exemptions (matched by path SUFFIX so the H9 lesson from
 * `no-raw-dangerous-html.js` carries over — a `StatCard.tsx` dropped
 * outside `web/src/components/` does NOT inherit the escape):
 *   - `web/src/components/StatCard.tsx` — the primitive itself.
 *   - `web/src/components/__tests__/StatCard.test.tsx` — its tests.
 *
 * Known limitation: alias imports (`import { StatCard as Foo }`) are not
 * detected — the rule matches on the opener identifier `StatCard`
 * literally, mirroring the matching in `stat-card-must-link.js`.
 */

const EXEMPT_PATH_SUFFIXES = [
    "web/src/components/StatCard.tsx",
    "/components/StatCard.tsx",
    "web/src/components/__tests__/StatCard.test.tsx",
    "/components/__tests__/StatCard.test.tsx",
];

const ZERO_POLICY_ATTRS = new Set([
    "hideWhenZero",
    "showWhenZero",
    "data-stat-card-zero-policy",
]);

function getOpenerName(openingElement) {
    const name = openingElement.name;
    if (!name || name.type !== "JSXIdentifier") {
        return null;
    }
    return name.name;
}

// Mirrors the `as="static"` literal-string check in stat-card-must-link.js:
// for the `data-stat-card-zero-policy` escape hatch we require a non-empty
// rationale string so a bare `data-stat-card-zero-policy=""` cannot silently
// satisfy the rule.
function hasZeroPolicyAttribute(openingElement) {
    for (const attr of openingElement.attributes) {
        if (
            attr.type !== "JSXAttribute" ||
            !attr.name ||
            attr.name.type !== "JSXIdentifier" ||
            !ZERO_POLICY_ATTRS.has(attr.name.name)
        ) {
            continue;
        }
        if (attr.name.name !== "data-stat-card-zero-policy") {
            return true;
        }
        const value = attr.value;
        if (!value) continue;
        if (value.type === "Literal") {
            if (
                typeof value.value === "string" &&
                value.value.trim().length > 0
            ) {
                return true;
            }
            continue;
        }
        if (value.type === "JSXExpressionContainer") {
            const expr = value.expression;
            if (!expr) continue;
            if (expr.type === "Literal") {
                if (
                    typeof expr.value === "string" &&
                    expr.value.trim().length > 0
                ) {
                    return true;
                }
                continue;
            }
            // Runtime expression (Identifier, MemberExpression, etc.) —
            // assume the author wired a real rationale; AST can't prove
            // otherwise.
            return true;
        }
    }
    return false;
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
    meta: {
        type: "problem",
        docs: {
            description:
                "<StatCard> must declare a zero-count policy: `hideWhenZero`, `showWhenZero`, or `data-stat-card-zero-policy`.",
            recommended: true,
        },
        schema: [],
        messages: {
            zeroPolicyRequired:
                'Every <StatCard> must declare a zero-count policy: `hideWhenZero`, `showWhenZero`, or `data-stat-card-zero-policy="rationale"` for opt-out. See .llm/skills/ui-empty-error-states/SKILL.md',
        },
    },
    create(context) {
        const filename = context.filename || context.getFilename?.() || "";
        const normalized = filename.replace(/\\/g, "/");
        for (const suffix of EXEMPT_PATH_SUFFIXES) {
            if (normalized.endsWith(suffix)) {
                return {};
            }
        }

        return {
            JSXOpeningElement(node) {
                const name = getOpenerName(node);
                if (name !== "StatCard") return;
                if (hasZeroPolicyAttribute(node)) return;
                context.report({ node, messageId: "zeroPolicyRequired" });
            },
        };
    },
};

export default rule;
