// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for
 * lit-ledger/no-dom-query-optional-assertion.
 */

import { RuleTester } from "eslint";
import rule from "../no-dom-query-optional-assertion.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
});

ruleTester.run("no-dom-query-optional-assertion", rule, {
  valid: [
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("asserts before reading", () => {
          const anchor = container.querySelector("a");
          expect(anchor).not.toBeNull();
          expect(anchor.getAttribute("href")).toBe("/books");
        });
      `,
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("allows optional reads on domain objects", () => {
          const book = books.find((b) => b.id === 1);
          expect(book?.title).toBe("Dune");
        });
      `,
    },
    {
      filename: "web/src/components/Thing.tsx",
      code: `
        const anchor = document.querySelector("a");
        expect(anchor?.getAttribute("href")).toBe("/books");
      `,
    },
  ],
  invalid: [
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects optional reads on query variables", () => {
          const anchor = container.querySelector("a");
          expect(anchor?.getAttribute("href") ?? "").toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects direct optional query reads", () => {
          expect(container.querySelector("svg")?.className.baseVal).toContain("x");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/pages/Foo.spec.tsx",
      code: `
        it("rejects closest optional reads", () => {
          const row = screen.getByText("Recent").closest("a");
          expect(row?.getAttribute("href")).toBe("/books/1");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects direct testing-library query reads", () => {
          expect(screen.queryByRole("link")?.getAttribute("href")).toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects testing-library query arrays", () => {
          expect(screen.queryAllByRole("link")[0]?.getAttribute("href")).toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects destructured testing-library query arrays", () => {
          const [link] = screen.queryAllByRole("link");
          expect(link?.getAttribute("href")).toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects assigned testing-library query results", () => {
          let link;
          [link] = screen.queryAllByRole("link");
          expect(link?.getAttribute("href")).toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects awaited find query variables", async () => {
          const link = await screen.findByRole("link", { name: /book/i });
          expect(link?.getAttribute("href")).toBe("/books");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
    {
      filename: "web/src/components/__tests__/Thing.test.tsx",
      code: `
        it("rejects within query variables", () => {
          const label = within(region).queryByLabelText("Email");
          expect(label?.className).toContain("required");
        });
      `,
      errors: [{ messageId: "optionalDomRead" }],
    },
  ],
});
