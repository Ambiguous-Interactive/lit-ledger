// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for
 * lit-ledger/no-reactnode-truthiness.
 */

import { RuleTester } from "eslint";
import tseslint from "typescript-eslint";
import rule from "../no-reactnode-truthiness.js";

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

ruleTester.run("no-reactnode-truthiness", rule, {
  valid: [
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          const hasTitle = title !== null && title !== undefined;
          return <>{hasTitle && <div>{title}</div>}</>;
        }
      `,
    },
    {
      code: `
        import type { ReactNode } from "react";
        function Banner({ children }: { children?: ReactNode }) {
          return <>{children ?? null}</>;
        }
      `,
    },
    {
      code: `
        function Banner({ ready, title }: { ready: boolean; title?: React.ReactNode }) {
          return <>{ready && title}</>;
        }
      `,
    },
    {
      code: `
        function Label({ label }: { label?: string }) {
          return <>{label && <span>{label}</span>}</>;
        }
      `,
    },
    {
      code: `
        function ErrorBoundary({
          fallback,
        }: {
          fallback?: (error: Error) => React.ReactNode;
        }) {
          return <>{fallback ? fallback(new Error("boom")) : null}</>;
        }
      `,
    },
  ],
  invalid: [
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title && <div>{title}</div>}</>;
        }
      `,
      errors: [{ messageId: "reactNodeTruthiness" }],
    },
    {
      code: `
        import type { ReactNode } from "react";
        function Banner({ children }: { children?: ReactNode }) {
          return <>{children ? <div>{children}</div> : null}</>;
        }
      `,
      errors: [{ messageId: "reactNodeTruthiness" }],
    },
    {
      code: `
        type RichText = React.ReactNode;
        let description: RichText;
        function present() {
          if (description) return true;
          return false;
        }
      `,
      errors: [{ messageId: "reactNodeTruthiness" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function missing() {
          return !description;
        }
      `,
      errors: [{ messageId: "reactNodeTruthiness" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function fallback() {
          return description || "fallback";
        }
      `,
      errors: [{ messageId: "reactNodeTruthiness" }],
    },
  ],
});
