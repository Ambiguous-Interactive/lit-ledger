/**
 * @fileoverview Disallow hardcoded "Failed to load" / "Could not load" /
 * "Couldn't load" / "Unable to load" / "Error loading" text in JSX. Force
 * callers to use `<DataErrorState>` from `@/components/DataErrorState` so
 * the severity ladder stays consistent (degraded fetch errors render in
 * `text-muted-foreground` with a subtle warning icon, NOT in red — see
 * `.llm/skills/ui-empty-error-states/SKILL.md`).
 *
 * Detection model: the rule fires on TWO orthogonal signals:
 *   1. Load-failure copy in JSX text (or string-literal JSX expression).
 *      This is unambiguous and catches the common case directly.
 *   2. A `text-destructive` className PAIRED with load-failure copy
 *      somewhere in the same JSXElement subtree. The pairing is what
 *      makes the destructive treatment a fetch-error signal.
 *
 * Carve-outs (intentional false-negatives):
 *   `text-destructive` is permitted for destructive action buttons
 *   (Delete / Remove), form validation messages, required-field markers
 *   (`<span className="text-destructive">*</span>`), inline status badges,
 *   and mutation error toasts. Only fetch-error regions — i.e. surfaces
 *   that ALSO render load-failure copy — must use `<DataErrorState>`.
 *
 * Escape hatches:
 *   - The canonical primitive itself: `web/src/components/DataErrorState.tsx`
 *     and `web/src/components/__tests__/DataErrorState.test.tsx`. Matched by
 *     path SUFFIX (the H9 lesson from `no-raw-dangerous-html.js`) so a
 *     `DataErrorState.tsx` dropped elsewhere does NOT silently inherit
 *     the escape.
 *   - Test files (`*.test.{ts,tsx}` and `*.spec.{ts,tsx}`) are skipped
 *     entirely — tests routinely render the very strings/classNames the
 *     rule forbids in production source as part of negative assertions.
 *   - Per-line override: `// eslint-disable-next-line lit-ledger/no-raw-data-error-text`.
 */

// The `[''']` character class covers U+2018 (left single quote), U+2019
// (right single quote / curly apostrophe), U+201B (single high-reversed-9),
// plus the straight ASCII apostrophe — variants of "couldn't" / "couldn't".
const FAIL_LOAD_REGEX =
    /(failed|unable|could ?not|couldn[''']t|error)\s+(to\s+)?load/i;

const DESTRUCTIVE_CLASS = "text-destructive";

const PRIMITIVE_PATH_SUFFIXES = [
    "web/src/components/DataErrorState.tsx",
    "/components/DataErrorState.tsx",
    "web/src/components/__tests__/DataErrorState.test.tsx",
    "/components/__tests__/DataErrorState.test.tsx",
];

function isTestFile(normalized) {
    return /\.(test|spec)\.(ts|tsx|js|jsx)$/.test(normalized);
}

function isPrimitiveFile(normalized) {
    for (const suffix of PRIMITIVE_PATH_SUFFIXES) {
        if (normalized.endsWith(suffix)) return true;
    }
    return false;
}

function stringContainsDestructive(str) {
    return typeof str === "string" && str.includes(DESTRUCTIVE_CLASS);
}

/**
 * Walk a className expression looking for the `text-destructive` substring.
 * Handles literals, template literals, `cn()`/`clsx()`/`classNames()`
 * calls, conditionals, logical expressions, arrays, and object keys.
 */
function expressionMentionsDestructive(expr) {
    if (!expr) return false;
    if (expr.type === "Literal") {
        return stringContainsDestructive(expr.value);
    }
    if (expr.type === "TemplateLiteral") {
        for (const q of expr.quasis) {
            if (stringContainsDestructive(q.value.cooked)) return true;
            if (stringContainsDestructive(q.value.raw)) return true;
        }
        for (const e of expr.expressions) {
            if (expressionMentionsDestructive(e)) return true;
        }
        return false;
    }
    if (expr.type === "CallExpression") {
        for (const arg of expr.arguments) {
            if (expressionMentionsDestructive(arg)) return true;
        }
        return false;
    }
    if (expr.type === "ConditionalExpression") {
        return (
            expressionMentionsDestructive(expr.consequent) ||
            expressionMentionsDestructive(expr.alternate)
        );
    }
    if (expr.type === "LogicalExpression") {
        return (
            expressionMentionsDestructive(expr.left) ||
            expressionMentionsDestructive(expr.right)
        );
    }
    if (expr.type === "ArrayExpression") {
        for (const el of expr.elements) {
            if (expressionMentionsDestructive(el)) return true;
        }
        return false;
    }
    if (expr.type === "ObjectExpression") {
        for (const prop of expr.properties) {
            if (
                prop.type === "Property" &&
                prop.key &&
                ((prop.key.type === "Literal" &&
                    stringContainsDestructive(prop.key.value)) ||
                    (prop.key.type === "Identifier" &&
                        stringContainsDestructive(prop.key.name)))
            ) {
                return true;
            }
        }
        return false;
    }
    return false;
}

/**
 * Recursively walk a JSXElement's children looking for any descendant
 * JSXText or string-literal JSXExpressionContainer matching the
 * load-failure regex.
 */
function subtreeMentionsLoadFailure(jsxElement) {
    if (!jsxElement || !jsxElement.children) return false;
    for (const child of jsxElement.children) {
        if (child.type === "JSXText") {
            const trimmed = (child.value || "").trim();
            if (trimmed && FAIL_LOAD_REGEX.test(trimmed)) return true;
            continue;
        }
        if (child.type === "JSXExpressionContainer") {
            const expr = child.expression;
            if (
                expr &&
                expr.type === "Literal" &&
                typeof expr.value === "string"
            ) {
                const trimmed = expr.value.trim();
                if (trimmed && FAIL_LOAD_REGEX.test(trimmed)) return true;
            }
            continue;
        }
        if (child.type === "JSXElement") {
            if (subtreeMentionsLoadFailure(child)) return true;
        }
        if (child.type === "JSXFragment") {
            // Fragments don't have an opener, so recurse via a shim that
            // exposes `.children`.
            if (subtreeMentionsLoadFailure({ children: child.children })) {
                return true;
            }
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
                "Disallow raw 'Failed to load'-style text and `text-destructive` paired with load-failure copy in JSX; require <DataErrorState>.",
            recommended: true,
        },
        schema: [],
        messages: {
            loadFailureText:
                "Use <DataErrorState> instead of hardcoded 'Failed to load' text. See .llm/skills/ui-empty-error-states/SKILL.md",
            loadFailureWithDestructive:
                "Use <DataErrorState> instead of `text-destructive` paired with 'Failed to load' copy. See .llm/skills/ui-empty-error-states/SKILL.md",
        },
    },
    create(context) {
        const filename = context.filename || context.getFilename?.() || "";
        const normalized = filename.replace(/\\/g, "/");
        if (isPrimitiveFile(normalized)) {
            return {};
        }
        if (isTestFile(normalized)) {
            return {};
        }
        return {
            JSXText(node) {
                const trimmed = (node.value || "").trim();
                if (!trimmed) return;
                if (FAIL_LOAD_REGEX.test(trimmed)) {
                    context.report({ node, messageId: "loadFailureText" });
                }
            },
            // Plain text inside a JSXExpressionContainer like
            // `<p>{"Failed to load"}</p>`.
            Literal(node) {
                if (
                    typeof node.value !== "string" ||
                    !node.parent ||
                    node.parent.type !== "JSXExpressionContainer"
                ) {
                    return;
                }
                const trimmed = node.value.trim();
                if (trimmed && FAIL_LOAD_REGEX.test(trimmed)) {
                    context.report({ node, messageId: "loadFailureText" });
                }
            },
            JSXAttribute(node) {
                if (
                    !node.name ||
                    node.name.type !== "JSXIdentifier" ||
                    node.name.name !== "className"
                ) {
                    return;
                }
                const value = node.value;
                if (!value) return;

                let mentionsDestructive = false;
                if (value.type === "Literal") {
                    mentionsDestructive = stringContainsDestructive(
                        value.value,
                    );
                } else if (value.type === "JSXExpressionContainer") {
                    mentionsDestructive = expressionMentionsDestructive(
                        value.expression,
                    );
                }
                if (!mentionsDestructive) return;

                // Only fire when the surrounding JSXElement subtree ALSO
                // renders load-failure copy — destructive treatment alone
                // is permitted (action buttons, validation, required-field
                // markers, inline status badges).
                const opener = node.parent;
                if (!opener || opener.type !== "JSXOpeningElement") return;
                const element = opener.parent;
                if (!element || element.type !== "JSXElement") return;
                if (!subtreeMentionsLoadFailure(element)) return;

                context.report({
                    node,
                    messageId: "loadFailureWithDestructive",
                });
            },
        };
    },
};

export default rule;
