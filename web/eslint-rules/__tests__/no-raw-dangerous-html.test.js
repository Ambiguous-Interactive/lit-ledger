/**
 * @fileoverview RuleTester coverage for lit-ledger/no-raw-dangerous-html.
 *
 * See sibling `no-ad-hoc-button.test.js` for the rationale behind
 * running `ruleTester.run(...)` at module top-level rather than inside
 * a vitest `it(...)` block — RuleTester creates its own suites.
 */

import { RuleTester } from "eslint";
import rule from "../no-raw-dangerous-html.js";

const ruleTester = new RuleTester({
    languageOptions: {
        ecmaVersion: 2023,
        sourceType: "module",
        parserOptions: { ecmaFeatures: { jsx: true } },
    },
});

ruleTester.run("no-raw-dangerous-html", rule, {
    valid: [
        // Canonical SafeHtml.tsx path is exempt.
        {
            filename: "web/src/components/SafeHtml.tsx",
            code: `
                function SafeHtml() {
                    return <div dangerouslySetInnerHTML={{ __html: 'x' }} />;
                }
            `,
        },
        // Absolute path variant of the canonical file (how ESLint
        // actually hands the filename to the rule in most envs).
        {
            filename: "/repo/web/src/components/SafeHtml.tsx",
            code: `
                function SafeHtml() {
                    return <div dangerouslySetInnerHTML={{ __html: 'x' }} />;
                }
            `,
        },
        // JSX that doesn't use the dangerous attribute at all.
        {
            filename: "web/src/components/SomeOther.tsx",
            code: `
                function SomeOther() {
                    return <p>Hello</p>;
                }
            `,
        },
    ],
    invalid: [
        // Raw dangerouslySetInnerHTML outside SafeHtml is rejected.
        {
            filename: "web/src/pages/BookDetail.tsx",
            code: `
                function BookDetail() {
                    return <div dangerouslySetInnerHTML={{ __html: 'x' }} />;
                }
            `,
            errors: [{ messageId: "rawDangerousHtml" }],
        },
        // Another non-SafeHtml file, same violation.
        {
            filename: "web/src/components/Risky.tsx",
            code: `
                const Risky = ({ html }) => (
                    <article dangerouslySetInnerHTML={{ __html: html }} />
                );
            `,
            errors: [{ messageId: "rawDangerousHtml" }],
        },
        // H9: a file named SafeHtml.tsx outside the canonical
        // components/ folder must NOT inherit the escape. Previously
        // a bare basename match would exempt this file silently.
        {
            filename: "web/src/features/foo/SafeHtml.tsx",
            code: `
                function SafeHtml() {
                    return <div dangerouslySetInnerHTML={{ __html: 'x' }} />;
                }
            `,
            errors: [{ messageId: "rawDangerousHtml" }],
        },
        // H9: a file named SafeHtml.tsx at the repo root is not
        // the canonical location either — must be rejected.
        {
            filename: "SafeHtml.tsx",
            code: `
                function SafeHtml() {
                    return <div dangerouslySetInnerHTML={{ __html: 'x' }} />;
                }
            `,
            errors: [{ messageId: "rawDangerousHtml" }],
        },
    ],
});
