# Design System: Lit Ledger

## Visual Theme

Warm, bookish operational software: dense enough for library administration,
polished enough for family/friend readers, with paper surfaces, leather accents,
serif page titles, and quiet utility-first controls.

## Source Of Truth

`.llm/design-system.md`, `web/src/index.css`,
`web/src/components/ui/`, and `apps/mobile/src/theme/` are the production
design-system sources of truth. They own the semantic tokens, primitive
contracts, mobile parity, and review rules used by future UI work.

The Claude Design export in `design-system/` is a checked-in reference artifact,
not a runtime dependency and not a generator input. Production web/mobile code
must implement visual ideas through typed React components, Tailwind tokens,
React Native theme tokens, and accessible primitives rather than importing
prototype globals. A future promotion to generator/input status must add an
explicit freshness contract in the same change.

Run `make lint-design-system-contracts` after editing the export. Prototype
tweaks must affect visible canvas output, status tabs/counts must derive from
the rows they render, controlled inputs must be editable or explicitly
read-only, HTML entrypoints use kebab-case filenames with valid local
references, and production source must not import from `design-system/`.

## Color Palette

| Token                      | Warm      | Paper     | Dusk      | Usage               |
| -------------------------- | --------- | --------- | --------- | ------------------- |
| `--color-background`       | `#faf1dd` | `#f9f5ed` | `#1f1812` | App canvas          |
| `--color-sidebar`          | `#f4e6c8` | `#f1eadb` | `#1a130d` | Global nav          |
| `--color-card`             | `#fbf6e8` | `#ffffff` | `#261d15` | Cards, panels       |
| `--color-elev`             | `#ffffff` | `#ffffff` | `#2e231a` | Inputs, popovers    |
| `--color-foreground`       | `#3b2618` | `#2b1f14` | `#f3e6cf` | Primary text        |
| `--color-muted-foreground` | `#805936` | `#7a614b` | `#a89173` | Secondary text      |
| `--color-border`           | `#e6d4b2` | `#e7dcc7` | `#3a2c1f` | Borders             |
| `--color-primary`          | `#9a5224` | `#9a5224` | `#d08b4a` | Primary actions     |
| `--color-accent`           | `#e9d4be` | `#ecdcc7` | `#3a2515` | Soft selected state |

Status tones must use semantic tokens: `success`, `warning`, `destructive`,
and `info`. Avoid raw `green-*`, `amber-*`, `blue-*`, and `red-*` classes in
new code. This is machine-enforced for production web UI by
`web/src/__tests__/no-raw-palette-color-classes.test.ts`, which fails the build
on any raw chromatic Tailwind palette utility class (e.g. `text-emerald-500`,
`dark:bg-red-400`). The guard covers class syntax; observability chart
`fill`/`stroke` props use the shared theme-aware palette and are guarded by
`web/src/components/observability/__tests__/chart-colors.contract.test.ts`.

Primary action states must preserve WCAG AA contrast in every built-in theme.
Dusk uses dark foreground text on primary controls; do not assume
`primary-foreground` is always light.

## Typography

| Token          | Stack                             | Usage                                  |
| -------------- | --------------------------------- | -------------------------------------- |
| `--font-sans`  | Plus Jakarta Sans fallback stack  | Body, controls, tables                 |
| `--font-serif` | Newsreader/Georgia fallback stack | Page titles, editorial detail headings |
| `--font-mono`  | JetBrains Mono fallback stack     | Counts, IDs, timestamps, paths         |

Use fixed responsive breakpoints and do not scale font size with viewport width.
Use `.ll-serif` for main page headings, `.ll-mono` for technical values, and
`.ll-eyebrow` for small uppercase section labels.

## Spacing And Density

Production tokens mirror the Claude export:

| Token        | Compact    | Comfortable | Spacious    | Usage            |
| ------------ | ---------- | ----------- | ----------- | ---------------- |
| `--row-h`    | `44px`     | `56px`      | `68px`      | Dense rows       |
| `--pad-card` | `18px`     | `24px`      | `32px`      | Card padding     |
| `--pad-cell` | `9px 14px` | `14px 16px` | `18px 20px` | Table/list cells |

Prefer the comfortable density by default. Admin tables and observability panels
may opt into compact density only when all controls remain 44px touch-friendly.

## Component Patterns

- Shell: left admin sidebar, grouped primary/tools nav, 56px topbar, global
  search, realtime status, notifications, and primary add action.
- Buttons: use `Button`/`buttonVariants`; no ad hoc button-shaped spans or
  labels. Primary is reserved for the most likely action.
- Cards: shallow warm borders and `--shadow-1`; avoid nested cards.
- Pills/badges: use `Pill` for status/tags and `Badge` for compact counts.
- Book covers: real covers must route through `/api/books/{id}/cover`; designer
  generated covers are fallback/empty artwork only.
- Tables/lists: dense rows, visible hover, whole-row links where the row implies
  navigation.
- Empty/error states: use `EmptyState` and `DataErrorState` severity rules from
  `.llm/skills/ui-empty-error-states.md`.

## Responsive Behavior

Use mobile-first breakpoints: `sm` 640px, `md` 768px, `lg` 1024px, `xl` 1280px.
The app shell collapses to a slide-out sidebar below `md`. Primary content must
remain usable at 360px width with no text overlap.

## Accessibility

All interactive controls need native semantics, visible focus, keyboard access,
and WCAG 2.2 AA contrast. Use `role="status"` for non-blocking empty/degraded
states and `role="alert"` only when user intent failed.

## Do

- Use semantic Tailwind tokens and shared primitives.
- Keep operational screens dense, scannable, and predictable.
- Preserve current route/auth/error behavior while redesigning visuals.
- Add tests for behavioral, keyboard, accessibility, and visual-regression
  risks when migrating a page.

## Don't

- Import prototype JSX globals from `design-system/` into production.
- Introduce one-off palettes, gradient blobs, nested cards, or marketing hero
  layouts for app screens.
- Replace secure cover routing with remote/local source URLs.
- Mark PLAN checklist items complete until the UI is actually migrated and
  verified.
