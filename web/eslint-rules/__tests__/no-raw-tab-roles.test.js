// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for lit-ledger/no-raw-tab-roles.
 */

import { RuleTester } from "eslint";
import tseslint from "typescript-eslint";
import rule from "../no-raw-tab-roles.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parser: tseslint.parser,
    parserOptions: {
      ecmaFeatures: { jsx: true },
    },
  },
});

ruleTester.run("no-raw-tab-roles", rule, {
  valid: [
    {
      filename: "web/src/components/ui/tabs.tsx",
      code: `
        function TabsPrimitive() {
          return <button role="tab" />;
        }
      `,
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        function Recommendations() {
          return <TabsTrigger value="ai">AI</TabsTrigger>;
        }
      `,
    },
    {
      filename: "web/src/components/Thing.tsx",
      code: `
        function Thing() {
          return <div role="group" />;
        }
      `,
    },
    {
      filename: "web/src/components/Thing.tsx",
      code: `
        const GROUP_ROLE = "group";
        function Thing() {
          return <div role={GROUP_ROLE} />;
        }
      `,
    },
    {
      filename: "web/src/components/Thing.tsx",
      code: `
        function Thing({ tab }) {
          return <div role={tab} />;
        }
      `,
    },
    {
      filename: "web/src/components/Thing.tsx",
      code: `
        import { TAB_ROLE } from "./roles";
        function Thing() {
          return <div role={TAB_ROLE} />;
        }
      `,
    },
  ],
  invalid: [
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        function Recommendations() {
          return <div role="tablist" />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        function Recommendations() {
          return <button role={"tab"} />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        function Recommendations() {
          return <div role={\`tabpanel\`} />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        const TAB_ROLE = "tab";
        function Recommendations() {
          return <button role={TAB_ROLE} />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        const ROLES = { tab: "tab", group: "group" };
        function Recommendations() {
          return <button role={ROLES.tab} />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        const ROLES = { panel: "tabpanel" } as const;
        function Recommendations() {
          return <section role={ROLES["panel"]} />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
    {
      filename: "web/src/pages/Recommendations.tsx",
      code: `
        function Recommendations() {
          return <button role="presentation tab" />;
        }
      `,
      errors: [{ messageId: "rawTabRole" }],
    },
  ],
});
