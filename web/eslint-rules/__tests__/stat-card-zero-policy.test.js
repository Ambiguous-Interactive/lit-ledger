/**
 * @fileoverview RuleTester coverage for lit-ledger/stat-card-zero-policy.
 *
 * Mirrors the top-level invocation pattern used by stat-card-must-link.test.js
 * — RuleTester generates its own describe/it blocks via vitest globals, so
 * the run() call sits at the top level.
 */

import { RuleTester } from "eslint";
import rule from "../stat-card-zero-policy.js";

const ruleTester = new RuleTester({
    languageOptions: {
        ecmaVersion: 2023,
        sourceType: "module",
        parserOptions: { ecmaFeatures: { jsx: true } },
    },
});

ruleTester.run("stat-card-zero-policy", rule, {
    valid: [
        // hideWhenZero (boolean shorthand) satisfies the policy.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" hideWhenZero title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
        },
        // showWhenZero (boolean shorthand) satisfies the policy.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" showWhenZero title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
        },
        // hideWhenZero={true} explicit form.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" hideWhenZero={true} title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
        },
        // data-stat-card-zero-policy escape hatch with a rationale string.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" data-stat-card-zero-policy="presence-as-signal" title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
        },
        // The primitive itself is exempt.
        {
            filename: "web/src/components/StatCard.tsx",
            code: `
                function Example() {
                    return <StatCard title="Test harness" />;
                }
            `,
        },
        // Absolute-path variant of the primitive is also exempt.
        {
            filename: "/repo/web/src/components/StatCard.tsx",
            code: `
                function Example() {
                    return <StatCard title="Test harness" />;
                }
            `,
        },
        // The primitive's own test file is exempt.
        {
            filename: "web/src/components/__tests__/StatCard.test.tsx",
            code: `
                function Test() {
                    return <StatCard title="Bare in a test" />;
                }
            `,
        },
        // Non-StatCard JSX is irrelevant.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <div>Hello</div>;
                }
            `,
        },
    ],
    invalid: [
        // Bare StatCard with no zero-policy attribute.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
            errors: [{ messageId: "zeroPolicyRequired" }],
        },
        // A bare StatCard with no attributes at all.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard() {
                    return <StatCard />;
                }
            `,
            errors: [{ messageId: "zeroPolicyRequired" }],
        },
        // A StatCard.tsx file outside the canonical components/ folder
        // does NOT inherit the escape (H9 lesson).
        {
            filename: "web/src/features/foo/StatCard.tsx",
            code: `
                function Foo() {
                    return <StatCard title="Bare" />;
                }
            `,
            errors: [{ messageId: "zeroPolicyRequired" }],
        },
        // Empty-string escape hatch must NOT silently pass — mirrors the
        // `as="static"` literal-string check in stat-card-must-link.js.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" data-stat-card-zero-policy="" title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
            errors: [{ messageId: "zeroPolicyRequired" }],
        },
        // Whitespace-only rationale also fails.
        {
            filename: "web/src/pages/Dashboard.tsx",
            code: `
                function Dashboard({ c, A }) {
                    return <StatCard to="/x" data-stat-card-zero-policy="   " title="X" icon={A} count={c} isLoading={false} isError={false} />;
                }
            `,
            errors: [{ messageId: "zeroPolicyRequired" }],
        },
    ],
});
