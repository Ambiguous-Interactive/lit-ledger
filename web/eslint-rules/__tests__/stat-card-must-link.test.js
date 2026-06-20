// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for lit-ledger/stat-card-must-link.
 *
 * Mirrors the top-level invocation pattern used by the existing rule tests
 * (see no-ad-hoc-button.test.js) — RuleTester generates its own describe/it
 * blocks via vitest globals, so the run() call sits at the top level.
 */

import { RuleTester } from "eslint";
import rule from "../stat-card-must-link.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
});

ruleTester.run("stat-card-must-link", rule, {
  valid: [
    // `to` prop with a literal path.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return <StatCard to="/library" title="Books" />;
        }
      `,
    },
    // `to` prop with an expression (runtime value — assume non-empty).
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard({ href }) {
          return <StatCard to={href} title="Books" />;
        }
      `,
    },
    // `as="static"` opt-out.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return <StatCard as="static" title="Read-only" />;
        }
      `,
    },
    // Ancestor <Link to=...> wraps the StatCard.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <Link to="/library">
              <StatCard title="Books" />
            </Link>
          );
        }
      `,
    },
    // Ancestor lowercase <a href=...> wraps the StatCard.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <a href="/library">
              <StatCard title="Books" />
            </a>
          );
        }
      `,
    },
    // Ancestor NavLink.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <NavLink to="/library">
              <StatCard title="Books" />
            </NavLink>
          );
        }
      `,
    },
    // Files under components/__tests__/ are exempt.
    {
      filename: "web/src/components/__tests__/StatCard.test.tsx",
      code: `
        function Test() {
          return <StatCard title="Bare in a test" />;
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
    // Template literal `to` with a dynamic segment is non-empty.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard({ id }) {
          return <StatCard to={\`/library?x=\${id}\`} title="Books" />;
        }
      `,
    },
  ],
  invalid: [
    // Bare StatCard with no `to`, no ancestor, no opt-out.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return <StatCard title="Books" />;
        }
      `,
      errors: [{ messageId: "statCardMustLink" }],
    },
    // Empty-string `to`.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return <StatCard to="" title="Books" />;
        }
      `,
      errors: [{ messageId: "statCardMustLink" }],
    },
    // Runtime marker attribute is not a source-level escape hatch.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return <StatCard data-stat-card-static="true" title="Books" />;
        }
      `,
      errors: [{ messageId: "statCardMustLink" }],
    },
    // Non-link parent.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <div>
              <StatCard title="Books" />
            </div>
          );
        }
      `,
      errors: [{ messageId: "statCardMustLink" }],
    },
    // Ancestor Link without a to/href doesn't save it.
    {
      filename: "web/src/pages/Dashboard.tsx",
      code: `
        function Dashboard() {
          return (
            <Link>
              <StatCard title="Books" />
            </Link>
          );
        }
      `,
      errors: [{ messageId: "statCardMustLink" }],
    },
  ],
});
