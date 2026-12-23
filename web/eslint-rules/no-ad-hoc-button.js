/**
 * @fileoverview Forbid ad-hoc "span/div styled to look like a button" patterns.
 * Any `<span>` / `<div>` whose className contains both `rounded-md` and
 * either `border` or `bg-`, and that is clearly interactive (has an
 * `onClick` handler, is nested under a `<label>`, or carries a
 * `cursor-pointer` className), should be replaced with a <Button>,
 * <FileUploadButton>, or <IconButton> from components/ui/.
 *
 * Files under web/src/components/ui/** are exempt — that is where the
 * primitives themselves live.
 *
 * className-extraction walks all the call-shapes we actually use:
 *   - plain string literal: `className="rounded-md border"`
 *   - template literal (with or without expressions): ``className={`rounded-md ${dyn}`}``
 *   - `cn("...", cond && "...")` — each string argument is harvested
 *     (ternaries, logical, conditional expressions recurse into both
 *     branches so transient classes are caught)
 *   - `classnames(...)` — alias of cn()
 *
 * See .llm/skills/ui-button-primitives/SKILL.md.
 */

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
    meta: {
        type: "problem",
        docs: {
            description:
                "Use a Button / FileUploadButton primitive from components/ui/ rather than ad-hoc styled spans/divs.",
            recommended: true,
        },
        schema: [],
        messages: {
            adHocButton:
                "Use a Button / FileUploadButton primitive from components/ui/ rather than ad-hoc styled spans. See .llm/skills/ui-button-primitives/SKILL.md",
        },
    },
    create(context) {
        const filename = context.filename || context.getFilename?.() || "";
        // Exempt the primitives themselves. Use a path-fragment match so
        // Windows / POSIX separators both work.
        if (
            filename.includes("/components/ui/") ||
            filename.includes("\\components\\ui\\")
        ) {
            return {};
        }

        // collectStringsFromExpression walks a JS expression and pushes
        // every string-literal it encounters into `out`. It understands:
        //   - Literal / string
        //   - TemplateLiteral (quasis only; expression placeholders are
        //     unknown at lint time and ignored)
        //   - CallExpression to `cn`/`classnames` — recurse into every
        //     argument
        //   - Logical (&&, ||, ??) — recurse into both sides
        //   - Conditional (a ? b : c) — recurse into consequent + alternate
        //   - ArrayExpression — recurse into every element
        // Anything else is treated as opaque and ignored (we cannot
        // introspect runtime-computed classes).
        function collectStringsFromExpression(expr, out) {
            if (!expr) return;
            if (expr.type === "Literal" && typeof expr.value === "string") {
                out.push(expr.value);
                return;
            }
            if (expr.type === "TemplateLiteral") {
                for (const q of expr.quasis) {
                    out.push(q.value.raw);
                }
                // Recurse into interpolated expressions so e.g.
                // `${cond && "rounded-md border"}` is still caught.
                for (const e of expr.expressions) {
                    collectStringsFromExpression(e, out);
                }
                return;
            }
            if (expr.type === "CallExpression") {
                const callee = expr.callee;
                const calleeName =
                    callee && callee.type === "Identifier" ? callee.name : null;
                if (calleeName === "cn" || calleeName === "classnames") {
                    for (const a of expr.arguments) {
                        collectStringsFromExpression(a, out);
                    }
                }
                return;
            }
            if (expr.type === "LogicalExpression") {
                collectStringsFromExpression(expr.left, out);
                collectStringsFromExpression(expr.right, out);
                return;
            }
            if (expr.type === "ConditionalExpression") {
                collectStringsFromExpression(expr.consequent, out);
                collectStringsFromExpression(expr.alternate, out);
                return;
            }
            if (expr.type === "ArrayExpression") {
                for (const el of expr.elements) {
                    collectStringsFromExpression(el, out);
                }
                return;
            }
            // Object properties inside cn({foo: bool}) — the keys are the
            // classes, values are flags. Harvest the keys.
            if (expr.type === "ObjectExpression") {
                for (const prop of expr.properties) {
                    if (
                        prop.type === "Property" &&
                        prop.key &&
                        prop.key.type === "Literal" &&
                        typeof prop.key.value === "string"
                    ) {
                        out.push(prop.key.value);
                    } else if (
                        prop.type === "Property" &&
                        prop.key &&
                        prop.key.type === "Identifier"
                    ) {
                        out.push(prop.key.name);
                    }
                }
                return;
            }
        }

        function getClassNameText(openingElement) {
            for (const attr of openingElement.attributes) {
                if (
                    attr.type === "JSXAttribute" &&
                    attr.name &&
                    attr.name.type === "JSXIdentifier" &&
                    attr.name.name === "className"
                ) {
                    const v = attr.value;
                    if (!v) return null;
                    if (v.type === "Literal" && typeof v.value === "string") {
                        return v.value;
                    }
                    if (v.type === "JSXExpressionContainer") {
                        const parts = [];
                        collectStringsFromExpression(v.expression, parts);
                        if (parts.length === 0) return null;
                        return parts.join(" ");
                    }
                }
            }
            return null;
        }

        function hasOnClick(openingElement) {
            for (const attr of openingElement.attributes) {
                if (
                    attr.type === "JSXAttribute" &&
                    attr.name &&
                    attr.name.type === "JSXIdentifier" &&
                    attr.name.name === "onClick"
                ) {
                    return true;
                }
            }
            return false;
        }

        // isInsideLabel walks upward from the given node through every
        // ancestor JSXElement and returns true if any of them is a
        // `<label>`. The helper starts from `node.parent` itself, so
        // callers pass the JSXOpeningElement directly — the previous
        // impl had an off-by-one where callers passed `node.parent`
        // and skipped the node's own immediate parent.
        function isInsideLabel(node) {
            let parent = node.parent;
            while (parent) {
                if (parent.type === "JSXElement") {
                    const opener = parent.openingElement;
                    if (
                        opener &&
                        opener.name &&
                        opener.name.type === "JSXIdentifier" &&
                        opener.name.name === "label"
                    ) {
                        return true;
                    }
                }
                parent = parent.parent;
            }
            return false;
        }

        return {
            JSXOpeningElement(node) {
                const name = node.name;
                if (!name || name.type !== "JSXIdentifier") return;
                if (name.name !== "span" && name.name !== "div") return;

                const className = getClassNameText(node);
                if (!className) return;
                const hasRounded = /\brounded-md\b/.test(className);
                if (!hasRounded) return;
                const hasBorderOrBg =
                    /\bborder\b/.test(className) || /\bbg-/.test(className);
                if (!hasBorderOrBg) return;

                const interactive =
                    hasOnClick(node) ||
                    /\bcursor-pointer\b/.test(className) ||
                    isInsideLabel(node);

                if (!interactive) return;

                context.report({
                    node,
                    messageId: "adHocButton",
                });
            },
        };
    },
};

export default rule;
