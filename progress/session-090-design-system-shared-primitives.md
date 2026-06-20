# Session 090 — Phase 6.5 Shared Design-System Primitives

## Summary

Completed the Phase 6.5 "Finish productionizing shared primitives" item: the
canonical, accessible, token-driven UI primitives the upcoming surface-migration,
upload, variant, OPDS, and mobile work will build on. Seven primitives were added
under `web/src/components/ui/`, each with red-green Vitest coverage, plus two
shared seams (`status-tone.ts` and a `mergeRefs` helper) and a design-system
contrast regression test.

Phase 6 (Library Membership Authorization) was already complete (sessions
081–089), so Phase 6.5 — the required bridge before Phase 7 — was the
highest-priority frontier.

## PLAN items advanced / completed

Phase 6.5 — Product UX And Design System Foundation:

- [x] Finish productionizing shared primitives.

One large PLAN item (seven primitive components) implemented this session.

## What changed

### New primitives (`web/src/components/ui/`)

- `icon-button.tsx` — `IconButton`: square icon-only button reusing the `Button`
  visual contract (variant/hover/focus/disabled). A required `label` forces an
  accessible name (`aria-label` + `title`); `asChild` supported.
- `avatar.tsx` — `Avatar`: image → initials → person-icon fallback chain. The
  image carries `alt`; the fallback wrapper exposes `role="img"` with the name.
  Resets the error latch when `src` changes.
- `progress.tsx` — `Progress`: determinate/indeterminate `role="progressbar"`
  with `aria-valuemin/max` always and `aria-valuenow` only when determinate.
  Non-finite values (`NaN`/`Infinity`) are treated as indeterminate. `className`
  styles the track (root); `indicatorClassName` the fill; reduced-motion honored.
- `banner.tsx` — `Banner`: inline status/callout with tone (neutral/info/
  success/warning/error), tone icon, optional dismiss, and `role` defaulting to
  `alert` for errors and `status` otherwise.
- `tabs.tsx` — `Tabs`/`TabsList`/`TabsTrigger`/`TabsContent`: WAI-ARIA tablist
  with roving tabindex, arrow/Home/End automatic activation, `line`+`segmented`
  variants, controlled/uncontrolled value, and a keyboard entry point even when
  the value matches no tab (Fragment/array compositions supported).
- `dropdown-menu.tsx` — `DropdownMenu` family: WAI-ARIA menu button with
  arrow/Home/End navigation, first-character type-ahead, Escape/Tab close,
  outside-click dismissal, empty-menu focus fallback, and focus restoration to
  the trigger.
- `toast.tsx` — `ToastProvider`/`useToast`: transient toasts with two
  always-mounted live regions (polite + assertive) for reliable announcement,
  tone styling, auto-dismiss (with correct `duration: undefined` → default
  fallback), and globally-unique ids.

### Shared seams

- `status-tone.ts` — single source of truth for tone → icon, icon color,
  live-region role, and tinted surface classes, consumed by both `Banner` and
  `Toast`.
- `web/src/lib/utils.ts` — new `mergeRefs` helper (function + object refs),
  replacing hand-rolled ref merging in `Tabs` and `DropdownMenu`.

### Tests

- One Vitest file per primitive (`__tests__/`), plus
  `status-tone-contrast.test.ts`, which composites each tone tint over theme
  surfaces and asserts body-text contrast stays ≥ AA (4.5:1) across warm,
  paper, and dusk. 56 tests total.

## Red / Green

- Red: wrote the test files first for each primitive; ran them to confirm
  failure (module-not-found / behavior gaps) before implementing.
- Green: implemented each primitive until its suite passed. Wave 1
  (icon-button, avatar, progress, banner) then Wave 2 (tabs, dropdown-menu,
  toast), then the contrast guard.

## Sub-agent adversarial review loop

- Round 1 — three parallel adversarial reviewers (a11y/interaction, React
  correctness/red-team, API/consistency/DRY) found, with runtime probes:
  - Tabs keyboard-unreachable when a controlled value matches no trigger
    (WCAG 2.1.1) and fragile `firstValue` detection for Fragment-wrapped
    triggers.
  - Toast `duration: undefined` clobbering the provider default (sticky toasts)
    and dynamically-inserted live regions that may not announce.
  - Progress `NaN`/`Infinity` → `aria-valuenow="NaN"`.
  - DropdownMenu empty/all-disabled focus stranding and Tab dropping focus to
    `<body>`.
  - Plus quality items: `className` inversion on Progress, residual
    banner/toast tone-surface duplication, triplicated ref-merge logic, and an
    inaccurate menu docstring.
- Fixes: all of the above, plus first-character type-ahead, reduced-motion,
  id sanitization, and global toast id uniqueness. Added a regression test for
  every confirmed bug.
- Round 2 — two fresh verifiers independently confirmed all round-1
  blockers/majors resolved with no regressions and the DRY seams in place; both
  scored 100/100 and SHIP. The three remaining inert nits were then polished
  away (disabled tab never tabbable, Space excluded from type-ahead, trigger
  nesting documented), reaching zero outstanding issues.

## Verification

- `npx vitest run` over all eight new test files — 56 passed.
- `npm run lint:eslint` — clean (`--max-warnings=0`).
- `npm run typecheck:test` and `tsc -p tsconfig.app.json --noEmit` — clean.
- `npm run build` (`tsc -b && vite build`) — succeeds; generated
  `web/dist/index.html` churn reverted.
- Working tree contains only the new primitives/tests and the `mergeRefs`
  addition to `web/src/lib/utils.ts`.

## Notes / follow-ups

- These primitives are the foundation layer; wiring them into existing surfaces
  (and replacing ad-hoc menus/progressbars such as `ExportMenu` and
  `JobProgress`) is the separate Phase 6.5 "Migrate high-value web surfaces"
  item.
- The remaining Phase 6.5 items are untouched this session: decide the
  long-term role of `design-system/`, the mobile token/theme module, reader
  screen patterns, the legacy-color sweep, and visual-regression coverage.
