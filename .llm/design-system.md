# Design System: Lit Ledger

## Visual Theme

Warm, bookish operational software: dense enough for library administration,
polished enough for family/friend readers, with paper surfaces, leather accents,
serif page titles, and quiet utility-first controls.

Four themes ship: `warm` (default), `paper`, and `dusk` share the serif/sans
identity; `dispatch` is an operational dark theme (signal red, Geist typography,
lowercase headings, tighter radii) for high-density operator surfaces. Themes are
applied at runtime by `applyTheme()` in `web/src/lib/themes.ts`, which also writes
each theme's `appearance` (fonts, radius scale, heading treatment) so the
non-color traits switch with the palette.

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
the rows they render, dashboard active/overdue counts must stay data-derived,
the Color Palette table must match the web token bridge, controlled inputs must
be editable or explicitly read-only, HTML entrypoints use kebab-case filenames
with valid local references, and production source must not import from
`design-system/`.

## Color Palette

| Token                      | Warm      | Paper     | Dusk      | Dispatch                  | Usage               |
| -------------------------- | --------- | --------- | --------- | ------------------------- | ------------------- |
| `--color-background`       | `#faf1dd` | `#f9f5ed` | `#1f1812` | `#131312`                 | App canvas          |
| `--color-sidebar`          | `#f4e6c8` | `#f1eadb` | `#1a130d` | `#0a0a09`                 | Global nav          |
| `--color-card`             | `#fbf6e8` | `#ffffff` | `#261d15` | `#1c1c1b`                 | Cards, panels       |
| `--color-elev`             | `#ffffff` | `#ffffff` | `#2e231a` | `#1c1c1b`                 | Inputs, popovers    |
| `--color-foreground`       | `#3b2618` | `#2b1f14` | `#f3e6cf` | `#ffffff`                 | Primary text        |
| `--color-muted-foreground` | `#805936` | `#7a614b` | `#a89173` | `#8a8a85`                 | Secondary text      |
| `--color-border`           | `#e6d4b2` | `#e7dcc7` | `#3a2c1f` | `#3a3a37`                 | Borders             |
| `--color-primary`          | `#9a5224` | `#9a5224` | `#c4742f` | `#ff4023`                 | Primary actions     |
| `--color-accent`           | `#e9d4be` | `#ecdcc7` | `#3a2515` | `rgba(255, 64, 35, 0.12)` | Soft selected state |

Status tones must use semantic tokens: `success`, `warning`, `destructive`,
and `info`. Avoid raw `green-*`, `amber-*`, `blue-*`, and `red-*` classes in
new code. This is machine-enforced for production web UI by
`web/src/__tests__/no-raw-palette-color-classes.test.ts`, which fails the build
on any raw chromatic Tailwind palette utility class (e.g. `text-emerald-500`,
`dark:bg-red-400`). The guard covers class syntax; observability chart
`fill`/`stroke` props use the shared theme-aware palette and are guarded by
`web/src/components/observability/__tests__/chart-colors.contract.test.ts`.

Primary action states must preserve WCAG AA contrast (4.5:1) in every built-in
theme. The theme accent (`--color-primary`) keeps its identity value, but the
primary BUTTON's hover/pressed shades are computed by `getPrimaryActionColors`
to stay above AA against the label: light themes carry a deep accent with light
text and darken on hover/pressed; dark themes (`dusk`, `dispatch`) carry a bright
accent with dark text and LIGHTEN on hover/pressed (darkening would sink the dark
label below AA). Dusk and dispatch both use dark foreground text on primary
controls — do not assume `primary-foreground` is always light.

## Typography

| Token          | Stack                             | Usage                                  |
| -------------- | --------------------------------- | -------------------------------------- |
| `--font-sans`  | Plus Jakarta Sans fallback stack  | Body, controls, tables                 |
| `--font-serif` | Newsreader/Georgia fallback stack | Page titles, editorial detail headings |
| `--font-mono`  | JetBrains Mono fallback stack     | Counts, IDs, timestamps, paths         |

The `dispatch` theme swaps all three roles to Geist / Geist Mono and lowercases
headings via `--ll-heading-transform` while setting `--ll-heading-weight` to
`500`; `.ll-serif` consumes both variables. Font families are
declared-not-bundled; they fall back through the system stack when the family is
unavailable.

Use fixed responsive breakpoints and do not scale font size with viewport width.
Use `.ll-serif` for main page headings, `.ll-mono` for technical values, and
`.ll-eyebrow` for small uppercase section labels.

## Spacing And Density

Production tokens mirror the Claude export:

| Token        | Compact    | Comfortable | Spacious    | Usage            |
| ------------ | ---------- | ----------- | ----------- | ---------------- |
| `--row-h`    | `42px`     | `52px`      | `64px`      | Dense rows       |
| `--pad-card` | `16px`     | `22px`      | `30px`      | Card padding     |
| `--pad-cell` | `8px 14px` | `12px 16px` | `16px 20px` | Table/list cells |

Prefer the comfortable density by default. Web compact rows are `42px`; the
mobile theme (`apps/mobile/src/theme/`) intentionally pins compact `rowHeight` to
the `44px` WCAG touch-target floor, the one place the two clients diverge (encoded
in `theme-parity.test.ts`). Admin tables and observability panels may opt into
compact density only when all interactive controls remain 44px touch-friendly.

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
  `.llm/skills/ui-empty-error-states/SKILL.md`.
- Inline status callouts: use `Banner` with an explicit `tone`. Never hand-roll
  a tone-tinted surface (`bg-destructive/10 … p-3`) — `Banner` owns the tone
  surface, leading icon, and `alert`/`status` live-region mapping so the same
  failure announces identically on every screen. Enforced by
  `web/src/__tests__/no-handrolled-status-callouts.test.ts`.

## Reader-Facing Screen Patterns

Reader surfaces are warmer and more editorial than admin tools, but they still
use the same tokens, primitives, and access-state rules on web and mobile. The
first viewport should answer "what can I read or do next?" before exposing
administrative metadata.

- Catalog browse/search: use a searchable library/collection header, compact
  filter chips, stable book-card grids on mobile and desktop, source/media
  badges, clean/unclean asset state, and empty states that preserve the current
  query or collection context.
- Book detail: lead with the cover, title, primary contributors, reading
  action, and progress state; place editions/assets/holdings in scannable rows
  below; never expose download/open actions until authorization and clean-asset
  state are explicit.
- Checkout/request/hold flows: present one primary action, explain availability
  and policy in the same panel, keep destructive/cancel actions secondary, and
  surface waitlist or due-date changes through `Banner`/toast status patterns.
- Shelf/progress: group currently reading, want to read, and finished shelves as
  quick-switching tabs or segmented controls, with inline progress editing,
  private-state copy, and no cross-user progress leakage.
- Loans: readers see their own active, overdue, and history rows first; admin
  ownership/contact tooling stays out of the default reader path unless the
  caller has the matching role.
- Notifications: use chronological grouped lists, unread/read affordances,
  source icons, and direct links to the affected book, loan, invite, or job
  without exposing raw event payloads.
- Settings/profile: keep account identity, preferences, notification controls,
  export, deactivate, and delete actions separated by risk; destructive account
  actions require confirmation and never sit beside routine preference saves.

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
