# Session 092 — Phase 6.5 Web Raw-Color → Design-Token Migration

## Summary

Completed the Phase 6.5 item **"Replace legacy raw semantic color classes in
production UI with design tokens or shared tone components."** Every raw
chromatic Tailwind palette class in the production web UI (`web/src`, excluding
tests) was migrated onto the semantic token vocabulary established in earlier
Phase 6.5 sessions, and a build-time regression guard now prevents new ones.

This was the highest-value remaining Phase 6.5 frontier with a crisp, testable
definition of done. Sessions 090 (shared primitives) and 091 (mobile theme
module) were already complete; the canonical `status-tone.ts` tone vocabulary
and the warm/paper/dusk token bridge (`web/src/index.css` + `lib/themes.ts`)
were already in place, so this work is pure adoption + enforcement.

## PLAN items advanced / completed

Phase 6.5 — Product UX And Design System Foundation:

- [x] Replace legacy raw semantic color classes in production UI with design
      tokens or shared tone components.

One large PLAN item, fully completed (20 surfaces + a regression guard).

Also **partially advances** "Migrate high-value web surfaces to the new design
system" (the touched surfaces — settings, setup, dashboard, library detail,
loans, contacts, recommendations, ebook-sync, import/export, notifications,
filesystem/observability — are now token-driven, and PushNotificationSettings'
ad-hoc `<button>`s were replaced with the `Button` primitive). That umbrella
item remains open (full primitive adoption per surface is broader than color).

Two follow-ups were **discovered and added to PLAN.md** (honest `[ ]` items, not
folded into the completed sweep):

- [ ] Theme-aware categorical palette for the observability charts (they still
      hardcode raw hex series colors in `fill`/`stroke`).
- [ ] Darken the warm/paper `warning` token so amber icons/dots clear WCAG
      1.4.11 non-text 3:1 on light surfaces (directional palette tweak).

## The core insight (this is a correctness fix, not just cosmetics)

The app themes via `[data-theme="dusk"]` + `applyTheme()` setting `--color-*`
custom properties at runtime. But there is **no `@custom-variant dark`** defined
(Tailwind v4), so the raw `dark:` variants that pervaded the old code
(`text-emerald-700 dark:text-emerald-400`) key off the OS `prefers-color-scheme`
media query — **completely independent of the in-app theme selection**. A user
on a light OS who picks the "dusk" theme got dusk token backgrounds but the
_light_ raw-color variant, and vice-versa. The semantic tokens are redefined
per theme by `applyTheme()`, so migrating to them fixes this latent mismatch.

## What changed

### New regression guard (red → green)

- `web/src/__tests__/no-raw-palette-color-classes.test.ts` — scans all
  `web/src/**/*.{ts,tsx}` (excluding tests) via `import.meta.glob(..., '?raw')`
  and fails on any raw chromatic Tailwind palette utility class across all 22
  hue families (`slate…rose`) in any `text|bg|border|border-[trblxyse]|ring|
from|via|to|fill|stroke|divide|outline|decoration|placeholder|accent|caret|
shadow` prefix, with optional `/<opacity>` suffix; variant prefixes
  (`dark:`/`hover:`/`lg:`) are caught because the bare class is a substring.
  Includes a **detector self-check** (10 positive + 10 negative samples, so a
  future regex refactor can't silently stop catching variants/border-side/
  opacity forms) and a **vacuous-pass guard** (`scanned.length > 50`, so a
  broken glob fails loudly instead of passing on zero files). Achromatic
  overlays (`bg-black/50` scrims, `border-black/10` hairlines) are intentionally
  not matched. The docstring explicitly scopes the guard to class syntax (hex
  literals / arbitrary-value classes are a separate concern).

### Migrated surfaces (20 files)

Components: `PushNotificationSettings` (ad-hoc `<button>` → `Button`
variant=destructive/default/secondary, chrome → `bg-card`/`border-border`/
`text-foreground`/`text-muted-foreground`, error → `role="alert"` +
`text-destructive`), `RatingWidget` (gold star → `text-warning`),
`NotificationCenter` (type dots → `bg-success`/`bg-warning`/`bg-info`/
`bg-destructive`), `EnrichmentPanel` ("Found" badge + applied-success banner),
`DependencyStatusCard`, `observability/DependencyHealthPanel`,
`filesystem/HintBadge` (tones → `status-tone` surfaces),
`filesystem/EntryRow` (dir→`text-warning`, symlink→`text-info`),
`filesystem/DirectoryBrowser` (truncation banner), `filesystem/PathInputWithBrowser`.

Pages: `Dashboard` (Active badge + reading-shelf accent icons),
`ContactDetail`/`Loans`/`BookDetail` (Active loan badges → soft success
surface; Loans overdue row → `border-l-warning bg-warning-bg/50`),
`Recommendations` (Trophy → `text-warning`), `EbookSync`/`ImportExport`
(`statusColor()` solid badges → soft tone surfaces; success/error result
banners; checkmarks), `Settings` (invalid-hex input ring → `border-destructive
ring-destructive`, backup checkmarks, "Backed up" text, data-dir restart
banner), `SetupWizard` (warning + success banners + Ollama checkmark).

Lib: deleted the dead `coverColor` palette helper from `lib/format.ts` (zero
importers repo-wide — the real cover placeholder uses `BookCover`'s
`designerCoverPalette`).

### Conventions applied (consistent across all sites — verified by review)

- Status **surfaces**: tone-tinted background + `text-foreground` body +
  tone-colored icon (matches the vetted `status-tone.ts::statusToneSurface` /
  `statusToneIconColor`). Error surfaces use `bg-destructive/10` (there is no
  `--color-destructive-bg`).
- Status **icons** standing alone: solid `text-success`/`text-warning`/
  `text-info`/`text-destructive`.
- Status **dots**: solid `bg-success`/`bg-warning`/`bg-info`/`bg-destructive`.
- Neutral chrome: `bg-card`/`bg-muted`/`border-border`/`text-foreground`/
  `text-muted-foreground`.

## Key decisions

- **No new `Badge` variant.** A `success` Badge variant mirroring `destructive`
  (`bg-success/10 text-success`) computes to **3.51:1** in the warm theme —
  below AA for 12px-bold badge text. The vetted soft tone surface
  (`bg-success-bg text-foreground`) computes to **10.7:1**. So status badges
  reuse the soft tone surface directly on `<Badge>`, which `tailwind-merge`
  overrides cleanly (empirically verified — no hover-flash).
- **`coverColor` deleted, not allow-listed.** It was dead code; deleting it
  keeps the guard exception-free.
- **Soft tone surfaces over solid status badges.** Solid semantic badges with
  white text fail AA for the lighter green/amber tones, so the
  completed/running/failed badges became soft tinted surfaces (label text
  carries the state; the tint is a secondary cue).

## Adversarial review loop

Three parallel adversarial reviewers (behavior/React, contrast/WCAG-AA,
completeness/consistency/guard-robustness):

- **Behavior/React: 100/100, SHIP.** Empirically probed `tailwind-merge@3.6.0`
  and confirmed every Badge `className` override drops the variant's conflicting
  base classes including `hover:` states (no hover-flash); the `Button` swap
  preserves every onClick/disabled/label and adds a correct `role="alert"`;
  `coverColor` is provably dead; the guard is rigorous and non-vacuous; no
  existing test regresses (ran 6 suites).
- **Completeness: 88/100.** Confirmed the class sweep is complete (0 hits),
  the guard is robust (no bypass/self-flag/vacuous pass; all 22 palettes;
  `.ts`+`.tsx`), and the mapping is consistent against `status-tone.ts` (full
  table). Findings → actions below.
- **Contrast/a11y: 78/100.** One genuine in-scope failure (below) plus
  pre-existing token-lightness observations.

### Findings actioned

- **Fixed (A):** `Settings.tsx` "Backed up" used `text-success` as body **text**
  (3.91:1 warm, fails AA 4.5:1) → `font-medium text-foreground`. (The original
  `text-green-600` was worse at 3.02:1; this had been a pre-existing failure.)
- **Fixed (B):** my success-banner change had made `ImportExport`'s sibling
  error banner asymmetric (success → foreground text + tone icon; error → whole
  `text-destructive`). Aligned the error banner to the same
  `border-destructive/30 bg-destructive/10 text-foreground` + `text-destructive`
  icon pattern (also the `status-tone.ts` canonical).
- **Fixed (C):** clarified the guard docstring + `.llm/design-system.md` to make
  the class-syntax scope explicit and name the hex-chart-color follow-up, so the
  guard does not imply a completeness the codebase lacks.

### Findings deferred (with rationale — added to PLAN.md)

- **Observability chart hex colors** (`#dc2626`, `SERIES_COLOURS`, …): these are
  categorical data-viz hex literals in `fill`/`stroke`, not semantic color
  _classes_. Theming them needs a per-theme categorical palette (a design
  decision), so it is a separate follow-up — out of scope for the class sweep
  and explicitly noted in the guard docstring.
- **Warm/paper `warning` token lightness**: `--ll-warn-500` is marginally light
  (~2.4–3.1:1, worst case on the warning-bg tint) for amber icons/dots on light
  surfaces. This is a **pre-existing
  token value** used by 18 files including session-090-vetted components;
  darkening it is a directional palette change affecting the whole app, so it is
  deferred (not a regression — the migration faithfully uses the existing token,
  and most icon sites are shape/label-redundant). Added as a PLAN follow-up.
- **`RatingWidget` empty star** (`text-muted-foreground/40`): the behavior
  reviewer confirmed this is a deliberate theme-aware choice, not a bug — filled
  vs empty state is distinguished by SVG solid-fill vs hollow-stroke (color-
  independent, satisfying WCAG 1.4.1/1.4.11), and the original `text-gray-300`
  was fainter. Left as-is.
- **`PushNotificationSettings` is currently unmounted** (zero importers). The
  token/`Button` refactor is still correct (the guard covers the file and it
  will be design-system-compliant whenever it is wired in); removing it would
  need explicit user confirmation, and wiring it into Settings is a separate
  feature. Noted as an observation.

## Verification

- `web/src/__tests__/no-raw-palette-color-classes.test.ts` — red (131
  occurrences) → green (0).
- Repo grep confirms **zero** raw chromatic palette classes in production
  source.
- `tsc -p tsconfig.app.json --noEmit` — clean.
- `npm run lint:eslint` (`--max-warnings=0`) — clean.
- Every changed file's test suite confirmed green across two targeted batches:
  86 passed (ImportExport, Settings, EbookSync, BookDetail, EnrichmentPanel,
  HintBadge, contract) + 130 passed (Dashboard ×4, ContactDetail, Loans,
  Recommendations, SetupWizard, DependencyStatusCard, EnrichmentPanel
  candidate-picker, DependencyHealthPanel, DirectoryBrowser,
  PathInputWithBrowser, contract). 0 failures.
- Full `vitest run` — 904 passed, **0 failed**. (This WSL2 environment cannot
  run all 116 files in one parallel pass: the default worker count causes
  ~18–45 vitest _worker-pool timeouts_ under memory pressure — cumulative
  environment-setup time ~4300s — regardless of code. These are infrastructure
  timeouts, not assertion failures, and the affected files are random; every
  file this change touches was run green in the targeted batches above. CI runs
  the suite in a cleaner environment.)
- `npm run build` (`tsc -b && vite build`) — succeeds in 8.71s; 2509 modules
  transformed; Tailwind generated all new utility classes (CSS 61.72 kB). The
  incidental `web/dist/index.html` build churn was reverted.

## Notes

- The first "full suite" run additionally showed timeouts amplified by three
  review sub-agents running concurrently with the suite (70 files / 677 tests
  completed); the clean re-run without that extra contention reached 97 files /
  904 tests. Both runs reported **0 test failures**.
