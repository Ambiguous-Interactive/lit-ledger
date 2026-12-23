---
name: "ui-path-inputs"
description: "Enforce use of PathInputWithBrowser for any UI that collects a server-side filesystem path"
metadata:
  trigger: "path input, filesystem path, directory picker, folder picker, PathInputWithBrowser, file browser"
  category: "feature"
---

**Trigger**: When adding, editing, or reviewing React UI under `web/src/` that
collects a server-side filesystem path (library path, output folder, import
directory, book file, etc.). **Audience**: anyone touching `web/src/`.

---

## The Rule

Every UI that collects a server-side filesystem path **MUST** use
`<PathInputWithBrowser>` from `@/components/filesystem`; plain `<Input>`
elements for filesystem paths are **forbidden**.

## Why

- **Ergonomics**: a real filesystem picker (tree, breadcrumbs, bookmarks)
  instead of hand-typed paths that usually resolve to "file not found".
- **Correctness**: `purposeHint` validation talks to `/api/fs/stat` and surfaces "readable",
  "writable", and "calibre library" errors before submission — raw `<Input>` has no such hook.
- **Consistency**: one affordance, one keyboard model, one error UX across
  every settings form and import dialog.
- **Accessibility**: `PathInputWithBrowser` wires `aria-describedby`,
  `aria-invalid`, and focus-return on dialog close (hand-rolled inputs
  drift from this baseline).

## When It Applies

Any form field whose label or semantics refers to a path, folder, directory,
or file location **on the server**:

- Calibre library path
- Backup target directory
- Import source folder
- Book file (single-file picker)
- Any settings field describing "where on disk …"

## When It Does NOT Apply

- Arbitrary URLs (http/https, webhook URLs)
- Display-only paths (read-only text output)
- Virtual paths or routing paths (`/books/123`, React Router segments)
- In-browser paths that never reach the server filesystem

For those cases, use plain `<Input>` — and add the escape-hatch marker below if the lint rule flags a false positive.

## How to Use

```tsx
import { PathInputWithBrowser } from "@/components/filesystem";

function LibrarySettings({ libraryPath, onChange }: Props) {
  return (
    <div>
      <label htmlFor="library-path">Calibre library path</label>
      <PathInputWithBrowser
        id="library-path"
        value={libraryPath}
        onChange={onChange}
        purposeHint="calibre_library"
        mode="directory"
        browseTitle="Select Calibre library"
      />
    </div>
  );
}
```

### Common prop values

- `purposeHint`: `"calibre_library" | "writable_dir" | "readable_dir" | "any"`
- `mode`: `"directory"` (default) or `"file"`
- `fileExtensions`: optional `string[]` when `mode="file"` (e.g. `["epub", "pdf"]`)

## How to Verify Before Push

Run these in order — all must pass:

```bash
make lint-path-inputs         # grep-based guardrail (belt)
cd web && npm run lint        # ESLint, includes lit-ledger/no-bare-path-input (suspenders)
make lint-skill-sizes         # this skill must stay under 150 lines
```

The authoritative check is the ESLint rule `lit-ledger/no-bare-path-input`
(`web/eslint-rules/no-bare-path-input.js`): it walks the JSX AST, catches
template literals and brace-wrapped strings, and surfaces violations in
your editor. The grep lint is a narrow fast-path sanity check (pre-push + CI).

### Smoke check (optional)

To prove the guardrail still bites, drop a temporary file OUTSIDE the repo
(so no cleanup risk), lint it, confirm both fail, then delete it:

```bash
cat > /tmp/pathinput-smoke.tsx <<'EOF'
import { Input } from "@/components/ui/input";
export const X = () => <Input placeholder="/path/to/library" />;
EOF
# ESLint must run from web/ so it resolves the config; copy the fixture
# temporarily into web/src, lint, and delete. Alternatively keep the
# fixture path gitignored locally.
cp /tmp/pathinput-smoke.tsx web/src/__pathinput-smoke.tsx
(cd web && npx eslint src/__pathinput-smoke.tsx)   # expect error
make lint-path-inputs                              # expect exit 1
rm web/src/__pathinput-smoke.tsx /tmp/pathinput-smoke.tsx
```

## Escape Hatch

If you truly need a raw `<Input>` for a non-filesystem purpose but its
placeholder trips the lint, use EITHER (or both) of:

1. **Attribute override** — add `data-pathinput-override="allowed"` to the opener.
   Honored by BOTH the ESLint rule and the grep script. The grep script requires
   the marker as a JSX attribute on the same line (preceded by whitespace or `<`),
   so comments that merely mention the string (e.g. `/* data-pathinput-override="allowed" */`) do NOT bypass it.
2. **ESLint disable comment** — `// eslint-disable-next-line lit-ledger/no-bare-path-input`
   on the preceding line. Honored by ESLint only; the grep script will still flag
   the line unless (1) is also present.

Always leave a code comment explaining why the value is NOT a server filesystem
path. Use escape hatches sparingly — reviewers should push back on any new one.

## Pre-landing Checklist

Before opening a PR that touches path input code:

- [ ] Uses `PathInputWithBrowser`, not bare `<Input>`
- [ ] Correct `purposeHint` (one of: `calibre_library`, `writable_dir`, `readable_dir`, `any`)
- [ ] Accessibility: `<label htmlFor>` associated, `aria-describedby` wired for errors (the component does this by default — verify it in DOM)
- [ ] Placeholder does not contain `/path/to/...` anti-patterns
- [ ] Test coverage: at least one behavior test for the new field (mounts component, simulates browse, asserts `onChange`)
- [ ] `make lint-path-inputs` clean
- [ ] `npm run lint` clean

---

## Related Skills

- [web-accessibility](../web-accessibility/SKILL.md) — label/aria contracts
- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — form design patterns
- [validate-before-commit](../validate-before-commit/SKILL.md) — run the linters
