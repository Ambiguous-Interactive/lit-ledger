/**
 * @fileoverview RuleTester coverage for lit-ledger/no-raw-data-error-text.
 *
 * Mirrors the top-level invocation pattern used by the existing rule tests
 * (see no-raw-dangerous-html.test.js) — RuleTester generates its own
 * describe/it blocks via vitest globals, so the run() call sits at the top
 * level.
 */

import { RuleTester } from "eslint";
import rule from "../no-raw-data-error-text.js";

const ruleTester = new RuleTester({
    languageOptions: {
        ecmaVersion: 2023,
        sourceType: "module",
        parserOptions: { ecmaFeatures: { jsx: true } },
    },
});

ruleTester.run("no-raw-data-error-text", rule, {
    valid: [
        // The canonical primitive renders the only sanctioned surface.
        {
            filename: "web/src/components/DataErrorState.tsx",
            code: `
                function DataErrorState() {
                    return <p className="text-destructive">Failed to load</p>;
                }
            `,
        },
        // Absolute-path variant of the canonical primitive.
        {
            filename: "/repo/web/src/components/DataErrorState.tsx",
            code: `
                function DataErrorState() {
                    return <p className="text-destructive">Failed to load</p>;
                }
            `,
        },
        // The primitive's own test file is exempt.
        {
            filename: "web/src/components/__tests__/DataErrorState.test.tsx",
            code: `
                function Test() {
                    return <p className="text-destructive">Failed to load</p>;
                }
            `,
        },
        // Generic test files are skipped entirely (negative assertions
        // routinely render the very strings the rule forbids in prod).
        {
            filename: "web/src/components/__tests__/SomeOther.test.tsx",
            code: `
                function Test() {
                    return <p className="text-destructive">Failed to load</p>;
                }
            `,
        },
        // A bland JSX literal that doesn't mention loading at all.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p>Welcome</p>;
                }
            `,
        },
        // Approved text-foreground class is fine.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p className="text-foreground">Hello</p>;
                }
            `,
        },
        // Loading skeleton text is fine — it's not an error.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p>Loading...</p>;
                }
            `,
        },
        // Different verb ("find") — the rule is narrowly scoped to "load".
        {
            filename: "web/src/pages/Library.tsx",
            code: `
                function Library() {
                    return <p>Couldn't find any books</p>;
                }
            `,
        },
        // Unrelated className that simply doesn't include text-destructive.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <div className={cn("text-sm", "text-muted-foreground")}>Body</div>;
                }
            `,
        },
        // Required-field marker — destructive treatment, no load copy.
        {
            filename: "web/src/components/forms/Field.tsx",
            code: `
                function Field() {
                    return <span className="text-destructive">*</span>;
                }
            `,
        },
        // Destructive action button — destructive treatment, no load copy.
        {
            filename: "web/src/components/ConfirmDelete.tsx",
            code: `
                function ConfirmDelete() {
                    return <button className="text-destructive">Delete</button>;
                }
            `,
        },
        // Form validation message — destructive treatment, no load copy.
        {
            filename: "web/src/components/forms/EmailField.tsx",
            code: `
                function EmailField({ validationMessage }) {
                    return <p role="alert" className="text-destructive">{validationMessage}</p>;
                }
            `,
        },
        // Status field display — destructive treatment, no "load" word.
        {
            filename: "web/src/pages/Jobs.tsx",
            code: `
                function Jobs({ item }) {
                    return <p className="text-destructive">Error: {item.lastError}</p>;
                }
            `,
        },
        // Mixed classes including text-destructive but no load copy.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <div className="mt-2 text-destructive">Oops</div>;
                }
            `,
        },
        // text-destructive nested in a cn() call but no load copy.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p className={cn("text-sm", "text-destructive")}>Network down</p>;
                }
            `,
        },
    ],
    invalid: [
        // Direct hardcoded "Failed to load" copy.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <p>Failed to load</p>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // "Failed to load" with a trailing object name.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <p>Failed to load recent books</p>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // "Couldn't load" variant.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <span>Couldn't load</span>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // "Unable to load" variant.
        {
            filename: "web/src/pages/Loans.tsx",
            code: `
                function Loans() {
                    return <div>Unable to load loans</div>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // "Could not load" variant.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p>Could not load data</p>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // "Error loading" variant.
        {
            filename: "web/src/pages/Foo.tsx",
            code: `
                function Foo() {
                    return <p>Error loading content</p>;
                }
            `,
            errors: [{ messageId: "loadFailureText" }],
        },
        // text-destructive PAIRED with load-failure copy in the same JSX
        // subtree — the canonical Dashboard fetch-error pattern.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <div className="text-destructive">Failed to load history</div>;
                }
            `,
            errors: [
                { messageId: "loadFailureWithDestructive" },
                { messageId: "loadFailureText" },
            ],
        },
        // text-destructive paired with load copy nested deeper in the subtree.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return (
                        <div className="text-destructive">
                            <Icon />
                            <span>Failed to load metrics</span>
                        </div>
                    );
                }
            `,
            errors: [
                { messageId: "loadFailureWithDestructive" },
                { messageId: "loadFailureText" },
            ],
        },
    ],
});
