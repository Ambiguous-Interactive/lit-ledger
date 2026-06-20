// @vitest-environment node

/**
 * @fileoverview RuleTester coverage for lit-ledger/detail-page-requires-backlink.
 *
 * The rule only fires on an allowlist of known nested-route pages. Valid
 * cases include: an unrelated file (allowlist miss → skip); and an
 * allowlisted file with an absolute-path <Link>. Invalid cases include:
 * allowlisted files with no absolute-path links and allowlisted files
 * whose only links are relative or template-literal with a non-absolute
 * leading quasi.
 */

import { RuleTester } from "eslint";
import rule from "../detail-page-requires-backlink.js";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2023,
    sourceType: "module",
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
});

ruleTester.run("detail-page-requires-backlink", rule, {
  valid: [
    // Unrelated file — allowlist miss, no-op.
    {
      filename: "web/src/pages/Library.tsx",
      code: `
        function Library() {
          return <div>No back-link needed here.</div>;
        }
      `,
    },
    // Allowlisted page with an absolute-path <Link to="/...">.
    {
      filename: "web/src/pages/BookDetail.tsx",
      code: `
        function BookDetail() {
          return (
            <div>
              <Link to="/library">Back to library</Link>
              <p>Body</p>
            </div>
          );
        }
      `,
    },
    // Allowlisted page with an absolute-path <a href="/...">.
    {
      filename: "web/src/pages/ContactDetail.tsx",
      code: `
        function ContactDetail() {
          return <a href="/contacts">Back</a>;
        }
      `,
    },
    // Allowlisted page with an absolute-path <NavLink to="/...">.
    {
      filename: "web/src/pages/CalibreLibraryDetail.tsx",
      code: `
        function CalibreLibraryDetail() {
          return <NavLink to="/calibre/libraries">Back</NavLink>;
        }
      `,
    },
    // Allowlisted page with template literal that starts absolute.
    {
      filename: "web/src/pages/CalibreLibraryDetail.tsx",
      code: `
        function CalibreLibraryDetail({ id }) {
          return <Link to={\`/calibre/libraries/\${id}\`}>Back</Link>;
        }
      `,
    },
  ],
  invalid: [
    // Allowlisted page with no links at all.
    {
      filename: "web/src/pages/BookDetail.tsx",
      code: `
        function BookDetail() {
          return <div>No way back.</div>;
        }
      `,
      errors: [{ messageId: "missingBacklink" }],
    },
    // Allowlisted page with only a same-page-ish template-literal link
    // whose leading quasi is NOT absolute.
    {
      filename: "web/src/pages/BookDetail.tsx",
      code: `
        function BookDetail({ id }) {
          return <Link to={\`\${id}/edit\`}>Edit</Link>;
        }
      `,
      errors: [{ messageId: "missingBacklink" }],
    },
    // Allowlisted page with only a relative link.
    {
      filename: "web/src/pages/CalibreLibraryDetail.tsx",
      code: `
        function CalibreLibraryDetail() {
          return <Link to="edit">Edit</Link>;
        }
      `,
      errors: [{ messageId: "missingBacklink" }],
    },
  ],
});
