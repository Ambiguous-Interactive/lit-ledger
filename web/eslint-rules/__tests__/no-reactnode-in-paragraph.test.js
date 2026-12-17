// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for
 * lit-ledger/no-reactnode-in-paragraph.
 */

import { RuleTester } from "eslint";
import tseslint from "typescript-eslint";
import rule from "../no-reactnode-in-paragraph.js";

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

ruleTester.run("no-reactnode-in-paragraph", rule, {
  valid: [
    {
      code: `
        interface BannerProps {
          title: React.ReactNode;
        }
        function Banner({ title }: BannerProps) {
          return <div>{title}</div>;
        }
      `,
    },
    {
      code: `
        interface BannerProps {
          title: string;
        }
        function Banner({ title }: BannerProps) {
          return <p>{title}</p>;
        }
      `,
    },
    {
      code: `
        function Label({ title }: { title: string }) {
          return <p>{title}</p>;
        }
      `,
    },
    {
      code: `
        interface BannerProps {
          title: React.ReactNode;
        }
        function Banner({ title }: BannerProps) {
          return <div>{title}</div>;
        }
        function Book({ book }: { book: { title: string } }) {
          return <p>{book.title}</p>;
        }
      `,
    },
    {
      code: `
        let richNode: React.ReactNode;
        function Label() {
          return <p>{richNode && "safe text"}</p>;
        }
      `,
    },
    {
      code: `
        let richNode: React.ReactNode;
        function Label({ ready }: { ready: boolean }) {
          return <p>{ready ? "safe text" : richNode && null}</p>;
        }
      `,
    },
    {
      code: `
        let richNode: React.ReactNode;
        function Label() {
          return <p>{(richNode, "safe text")}</p>;
        }
      `,
    },
  ],
  invalid: [
    {
      code: `
        function Banner({ title }: { title: React.ReactNode }) {
          return <p>{title}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        import type { ReactNode } from "react";
        function Toast({ description }: { description?: ReactNode }) {
          return <p>{description}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function Dialog() {
          return <p>{description ? description : null}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        type RichText = React.ReactNode;
        let description: RichText;
        function Dialog() {
          return <p>{description}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function Dialog({ visible }: { visible: boolean }) {
          return <p>{visible && description}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function Dialog() {
          return <p>{description || "fallback"}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
    {
      code: `
        let description: React.ReactNode;
        function Dialog() {
          return <p>{description ?? null}</p>;
        }
      `,
      errors: [{ messageId: "reactNodeInParagraph" }],
    },
  ],
});
