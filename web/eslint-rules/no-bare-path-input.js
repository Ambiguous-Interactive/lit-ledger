/**
 * @fileoverview Disallow bare <Input> / <Textarea> elements whose placeholder
 * looks like a server-side filesystem path. Such inputs MUST use
 * <PathInputWithBrowser> from @/components/filesystem so users get a real
 * picker, purposeHint validation, and consistent accessibility wiring.
 *
 * Escape hatches (sparingly — reviewers should push back):
 *   - Add the attribute   data-pathinput-override="allowed"   to the opener.
 *   - Disable per line    // eslint-disable-next-line lit-ledger/no-bare-path-input
 *
 * The rule flags only likely "Input-like" elements (opener names Input,
 * input, Textarea, textarea) to minimize false positives on arbitrary
 * placeholder copy elsewhere.
 *
 * Detected placeholder forms:
 *   placeholder="/path/to/library"
 *   placeholder='/path/to/library'
 *   placeholder={"/path/to/library"}
 *   placeholder={'/path/to/library'}
 *   placeholder={`/path/to/${x}`}
 *   placeholder={`/path/${x}/books`}      (bare /path segment)
 *   placeholder="/path"                   (bare /path segment)
 *   placeholder="path/to/library"         (no leading slash)
 *
 * The sibling guardrail (scripts/lint-path-inputs.sh) provides a grep-based
 * belt check for CI / pre-push. See .llm/skills/ui-path-inputs/SKILL.md.
 */

const INPUT_LIKE_NAMES = new Set(["Input", "input", "Textarea", "textarea"]);

// Regexes for placeholder text that looks like a filesystem path.
// Matched case-insensitively.
const PATH_TO_RE = /\/path\/to\//i;
const UNSLASHED_PATH_TO_RE = /(^|[^/])path\/to\//i;
const BARE_PATH_RE = /(^|[^A-Za-z0-9_])\/path(\/|$)/i;

function placeholderLooksLikePath(value) {
    if (typeof value !== "string") {
        return false;
    }
    return (
        PATH_TO_RE.test(value) ||
        UNSLASHED_PATH_TO_RE.test(value) ||
        BARE_PATH_RE.test(value)
    );
}

function getOpenerName(openingElement) {
    const name = openingElement.name;
    if (!name) {
        return null;
    }
    if (name.type === "JSXIdentifier") {
        return name.name;
    }
    // Ignore member expressions (e.g. <Foo.Input>) — too broad to flag safely.
    return null;
}

function hasOverrideAttribute(openingElement) {
    for (const attr of openingElement.attributes) {
        if (attr.type !== "JSXAttribute" || !attr.name) {
            continue;
        }
        const attrName =
            attr.name.type === "JSXIdentifier" ? attr.name.name : null;
        if (attrName !== "data-pathinput-override") {
            continue;
        }
        const val = attr.value;
        if (!val) {
            continue;
        }
        if (val.type === "Literal" && val.value === "allowed") {
            return true;
        }
        // <Foo data-pathinput-override={"allowed"} />
        if (
            val.type === "JSXExpressionContainer" &&
            val.expression &&
            val.expression.type === "Literal" &&
            val.expression.value === "allowed"
        ) {
            return true;
        }
    }
    return false;
}

function extractPlaceholderText(attr) {
    // attr is a JSXAttribute with name.name === "placeholder".
    const val = attr.value;
    if (!val) {
        return null;
    }
    // placeholder="..." or placeholder='...'
    if (val.type === "Literal") {
        return typeof val.value === "string" ? val.value : null;
    }
    if (val.type === "JSXExpressionContainer") {
        const expr = val.expression;
        if (!expr) {
            return null;
        }
        // placeholder={"..."} / placeholder={'...'}
        if (expr.type === "Literal" && typeof expr.value === "string") {
            return expr.value;
        }
        // placeholder={`...${x}...`} — check the raw template literal text
        // (quasis) plus any string-literal expressions interpolated in.
        if (expr.type === "TemplateLiteral") {
            const parts = [];
            for (const quasi of expr.quasis) {
                if (quasi && quasi.value && typeof quasi.value.raw === "string") {
                    parts.push(quasi.value.raw);
                }
            }
            for (const e of expr.expressions) {
                if (e && e.type === "Literal" && typeof e.value === "string") {
                    parts.push(e.value);
                }
            }
            return parts.join("");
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
                "Disallow bare <Input>/<Textarea> elements with a filesystem-path placeholder; use <PathInputWithBrowser>.",
            recommended: true,
        },
        schema: [],
        messages: {
            barePathInput:
                "Bare <{{tag}}> with a filesystem-path placeholder ({{placeholder}}) is forbidden. " +
                "Use <PathInputWithBrowser> from @/components/filesystem instead. " +
                "See .llm/skills/ui-path-inputs/SKILL.md. If this placeholder is genuinely " +
                'not a server filesystem path, add data-pathinput-override="allowed" ' +
                "and an eslint-disable-next-line comment.",
        },
    },
    create(context) {
        return {
            JSXOpeningElement(node) {
                const tag = getOpenerName(node);
                if (!tag || !INPUT_LIKE_NAMES.has(tag)) {
                    return;
                }
                if (hasOverrideAttribute(node)) {
                    return;
                }
                for (const attr of node.attributes) {
                    if (attr.type !== "JSXAttribute" || !attr.name) {
                        continue;
                    }
                    const attrName =
                        attr.name.type === "JSXIdentifier"
                            ? attr.name.name
                            : null;
                    if (attrName !== "placeholder") {
                        continue;
                    }
                    const text = extractPlaceholderText(attr);
                    if (!text) {
                        continue;
                    }
                    if (placeholderLooksLikePath(text)) {
                        context.report({
                            node: attr,
                            messageId: "barePathInput",
                            data: {
                                tag,
                                placeholder: text,
                            },
                        });
                    }
                }
            },
        };
    },
};

export default rule;
