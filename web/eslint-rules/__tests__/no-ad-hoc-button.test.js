/**
 * @fileoverview RuleTester coverage for lit-ledger/no-ad-hoc-button.
 *
 * The ESLint `RuleTester` creates its own `describe` / `it` blocks via
 * the global test-framework hooks (vitest provides these when the file
 * is loaded as a test module). We therefore call `ruleTester.run(...)`
 * at the top level — wrapping it in an outer `it(...)` would nest
 * suites inside a test, which vitest rejects.
 */

import { RuleTester } from "eslint";
import rule from "../no-ad-hoc-button.js";

const ruleTester = new RuleTester({
    languageOptions: {
        ecmaVersion: 2023,
        sourceType: "module",
        parserOptions: { ecmaFeatures: { jsx: true } },
    },
});

ruleTester.run("no-ad-hoc-button", rule, {
    valid: [
        // A decorative rounded-md + border span — NOT interactive.
        {
            filename: "web/src/components/BookCard.tsx",
            code: `
                function BookCard() {
                    return <span className="rounded-md border px-2">badge</span>;
                }
            `,
        },
        // Interactive but inside a ui primitive file — exempt.
        {
            filename: "web/src/components/ui/MyPrimitive.tsx",
            code: `
                function MyPrimitive() {
                    return <span onClick={() => {}} className="rounded-md border cursor-pointer">x</span>;
                }
            `,
        },
        // Interactive rounded-md but no border/bg-.
        {
            filename: "web/src/pages/Something.tsx",
            code: `
                function Something() {
                    return <span onClick={() => {}} className="rounded-md px-2">x</span>;
                }
            `,
        },
        // cn() with a non-matching class list — valid.
        {
            filename: "web/src/pages/CnSafe.tsx",
            code: `
                function CnSafe() {
                    return <span onClick={() => {}} className={cn("px-2", "text-sm")}>x</span>;
                }
            `,
        },
    ],
    invalid: [
        // span inside a label with rounded-md + border, acts as a button.
        {
            filename: "web/src/pages/settings/Sources.tsx",
            code: `
                function Sources() {
                    return (
                        <label>
                            <input type="file" />
                            <span className="rounded-md border px-2">Import</span>
                        </label>
                    );
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // span with onClick + rounded-md + bg-.
        {
            filename: "web/src/pages/Other.tsx",
            code: `
                function Other() {
                    return <span onClick={() => {}} className="rounded-md bg-primary px-2">Go</span>;
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // div with cursor-pointer + rounded-md + border.
        {
            filename: "web/src/pages/Other2.tsx",
            code: `
                function Other2() {
                    return <div className="rounded-md border cursor-pointer px-2">Tap</div>;
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // H7: className via cn("...", cond && "...")
        // The rule must walk every string argument of cn().
        {
            filename: "web/src/pages/CnDynamic.tsx",
            code: `
                function CnDynamic({ active }) {
                    return (
                        <span
                            onClick={() => {}}
                            className={cn("px-2", active && "rounded-md border")}
                        >Go</span>
                    );
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // H7: className via classnames() alias.
        {
            filename: "web/src/pages/Classnames.tsx",
            code: `
                function Classnames({ active }) {
                    return (
                        <span
                            onClick={() => {}}
                            className={classnames("rounded-md", "bg-primary")}
                        >Tap</span>
                    );
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // H7: template literal with expression.
        {
            filename: "web/src/pages/Template.tsx",
            code: `
                function Template({ variant }) {
                    return (
                        <div
                            className={\`rounded-md border \${variant}\`}
                            onClick={() => {}}
                        >Tap</div>
                    );
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
        // H7/L23: label wrapping a div — the isInsideLabel helper must
        // detect the label ancestor from the div node itself (off-
        // by-one fix: caller now passes node, helper walks node.parent).
        {
            filename: "web/src/pages/LabelWrap.tsx",
            code: `
                function LabelWrap() {
                    return (
                        <label>
                            <input type="file" />
                            <div className={cn("rounded-md border px-2")}>Upload</div>
                        </label>
                    );
                }
            `,
            errors: [{ messageId: "adHocButton" }],
        },
    ],
});
