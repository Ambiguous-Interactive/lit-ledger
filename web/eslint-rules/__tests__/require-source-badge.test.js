// @vitest-environment node

/**
 * @fileoverview Unit tests for lit-ledger/require-source-badge using
 * ESLint's built-in RuleTester.
 *
 * See sibling `no-ad-hoc-button.test.js` for the rationale behind
 * running `ruleTester.run(...)` at module top-level rather than inside
 * a vitest `it(...)` block — RuleTester creates its own suites.
 *
 * See scripts/lint-source-coverage.test.sh for the shell lint self-test
 * and `web/src/__tests__/source-coverage.test.tsx` for the runtime
 * coverage invariant check.
 */

import { RuleTester } from "eslint";
import rule from "../require-source-badge.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parserOptions: {
      ecmaFeatures: { jsx: true },
    },
  },
});

ruleTester.run("require-source-badge", rule, {
  valid: [
    // Book-like render WITH SourceBadge — the happy path.
    {
      code: `
                function BookCard({ book }) {
                    return (
                        <div>
                            <h3>{book.title}</h3>
                            <SourceBadge source={book.source} />
                        </div>
                    );
                }
            `,
    },
    // Component doesn't touch book.source — rule does not fire.
    {
      code: `
                function ExportRow({ book }) {
                    return <td>{book.title}</td>;
                }
            `,
    },
    // Escape hatch attribute on a root wrapper opener.
    {
      code: `
                function PrintRow({ book }) {
                    return (
                        <article data-source-badge-override="allowed">
                            <h2>{book.title}</h2>
                            <span>{book.source}</span>
                        </article>
                    );
                }
            `,
    },
    // Escape hatch on an INNER (nested) opener — the rule walks the
    // full JSX tree, so an override deep inside the component still
    // satisfies the invariant.
    {
      code: `
                function PrintRowNested({ book }) {
                    return (
                        <div>
                            <article data-source-badge-override="allowed">
                                <h2>{book.title}</h2>
                                <span>{book.source}</span>
                            </article>
                        </div>
                    );
                }
            `,
    },
    // No JSX body — rule must not fire.
    {
      code: `
                function bookLabel(book) {
                    return book.title + " (" + book.source + ")";
                }
            `,
    },
    // Destructured title/source WITH SourceBadge — the happy path
    // for the new destructuring awareness.
    {
      code: `
                function BookCardDestructured({ book }) {
                    const { title, source } = book;
                    return (
                        <div>
                            <h3>{title}</h3>
                            <SourceBadge source={source} />
                        </div>
                    );
                }
            `,
    },
  ],
  invalid: [
    // book.title + book.source rendered without SourceBadge.
    {
      code: `
                function BadCard({ book }) {
                    return (
                        <div>
                            <h3>{book.title}</h3>
                            <span>{book.source}</span>
                        </div>
                    );
                }
            `,
      errors: [{ messageId: "missingSourceBadge" }],
    },
    // Arrow form.
    {
      code: `
                const Row = ({ book }) => (
                    <li>
                        <strong>{book.title}</strong>
                        <em>{book.source}</em>
                    </li>
                );
            `,
      errors: [{ messageId: "missingSourceBadge" }],
    },
    // Destructured `{ title, source } = book` — the previous rule
    // implementation missed this shape entirely.
    {
      code: `
                function BadDestructured({ book }) {
                    const { title, source } = book;
                    return (
                        <div>
                            <h3>{title}</h3>
                            <span>{source}</span>
                        </div>
                    );
                }
            `,
      errors: [{ messageId: "missingSourceBadge" }],
    },
    // Destructured with renamed aliases.
    {
      code: `
                function BadRenamed({ book }) {
                    const { title: t, source: s } = book;
                    return (
                        <div>
                            <h3>{t}</h3>
                            <span>{s}</span>
                        </div>
                    );
                }
            `,
      errors: [{ messageId: "missingSourceBadge" }],
    },
    // Function-expression assigned to a const — same AST shape
    // (FunctionExpression, not FunctionDeclaration). Confirms the
    // rule registers on FunctionExpression.
    {
      code: `
                const BadFnExpr = function ({ book }) {
                    return (
                        <article>
                            <h3>{book.title}</h3>
                            <span>{book.source}</span>
                        </article>
                    );
                };
            `,
      errors: [{ messageId: "missingSourceBadge" }],
    },
  ],
});
