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
          return <>{title !== null && title !== undefined ? title : null}</>;
        }
      `,
    },
    {
      code: `
        import { normalizeRenderableSlot } from "@/lib/renderable-slot";
        function Banner({ title }: { title?: React.ReactNode }) {
          const renderedTitle = normalizeRenderableSlot(title);
          return <>{renderedTitle !== null ? <div>{renderedTitle}</div> : null}</>;
        }
      `,
    },
    {
      code: `
        import { normalizeRenderableSlot as normalizeSlot } from "@/lib/renderable-slot";
        function Banner({ title }: { title?: React.ReactNode }) {
          const renderedTitle = normalizeSlot(title);
          return <>{renderedTitle !== null ? <div>{renderedTitle}</div> : null}</>;
        }
      `,
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title === null ? <div>No title</div> : null}</>;
        }
      `,
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title !== null ? title : <div>No title</div>}</>;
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
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return title !== null && title !== undefined ? <div>{title}</div> : null;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title != null && <div>{title}</div>}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          const hasTitle = title !== null && title !== undefined;
          return <>{hasTitle && <div>{title}</div>}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title !== null && title !== undefined ? <div>{title}</div> : null}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          const content = title != null ? <div>{title}</div> : null;
          return <>{content}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          return <>{title === null || title === undefined ? null : <div>{title}</div>}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        function Banner({ title }: { title?: React.ReactNode }) {
          function normalizeRenderableSlot(value: React.ReactNode) {
            return value;
          }
          const renderedTitle: React.ReactNode = normalizeRenderableSlot(title);
          return <>{renderedTitle !== null ? <div>{renderedTitle}</div> : null}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        import { normalizeRenderableSlot } from "@/lib/renderable-slot";
        function Banner({ title }: { title?: React.ReactNode }) {
          function normalizeRenderableSlot(value: React.ReactNode) {
            return value;
          }
          const renderedTitle: React.ReactNode = normalizeRenderableSlot(title);
          return renderedTitle !== null ? <div>{renderedTitle}</div> : null;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
    {
      code: `
        import { normalizeRenderableSlot } from "@/lib/renderable-slot";
        function Banner({ title }: { title?: React.ReactNode }) {
          let renderedTitle: React.ReactNode = normalizeRenderableSlot(title);
          renderedTitle = title;
          return <>{renderedTitle !== null ? <div>{renderedTitle}</div> : null}</>;
        }
      `,
      errors: [{ messageId: "reactNodeNullishWrapper" }],
    },
  ],
});
