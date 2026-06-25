# Session 093 — Phase 6.5 Warning Contrast And Chart Palette

## Summary

Completed two focused Phase 6.5 design-system follow-ups:

- Darkened the Warm/Paper warning token so warning icons and dots meet the WCAG
  1.4.11 non-text 3:1 contrast floor on warning-tinted light surfaces.
- Replaced raw observability chart hex colors with a theme-aware categorical
  chart palette, including custom-dark-theme handling and non-color stroke cues.

These were the highest-priority actionable Phase 6.5 items after the raw
Tailwind palette-class migration in session 092. Broader page migration and
visual-regression work remain open.

## PLAN items completed

Phase 6.5 — Product UX And Design System Foundation:

- [x] Give the observability charts (`RequestRatePanel`, `LatencyPanel`,
      `LogsPanel`) a theme-aware categorical color palette.
- [x] Darken the warm/paper `warning` token (`--ll-warn-500`) so warning
      icons/dots clear WCAG 1.4.11 non-text contrast on light warning tints.

Two small-to-medium PLAN items completed this session.

## What changed

### Warning token contrast

- Warm/Paper `--ll-warn-500` changed to `#966800` in `web/src/index.css`.
- `web/src/lib/themes.ts` built-in Warm/Paper `colors.warning` now matches the
  CSS bridge, so runtime `applyTheme()` no longer reintroduces the old amber.
- `apps/mobile/src/theme/tokens.ts` mirrors the new web warning token; the
  mobile parity test remains byte-for-byte aligned.
- Dusk `warningForeground` now uses the light foreground (`#F3E6CF`) instead of
  the dark primary-control foreground on warning-tinted surfaces.
- Persisted legacy built-in theme JSONs canonicalize forward:
  - Warm old warning `#B58517`.
  - Paper old warning `#A87A13`.
  - Dusk old warning foreground `#1F1812`.
  - Existing legacy muted foreground values still canonicalize.
- Static CSS fallback `--color-warning-foreground` now references
  `var(--ll-fg-1)`, avoiding white-on-light warning surfaces before runtime
  theme hydration.

### Observability charts

- Added `web/src/components/observability/chart-palette.ts` as the chart color
  seam consumed by request-rate, latency, and logs charts.
- Added dedicated `--ll-chart-1` through `--ll-chart-6` and
  `--ll-chart-danger` CSS variables for Warm/Paper/Dusk in `web/src/index.css`.
- `applyTheme()` now sets chart variables at runtime. Palette selection is
  background-luminance based, so custom dark themes get the dark chart palette
  instead of the light one.
- `RequestRatePanel` and `LatencyPanel` now consume `var(--ll-chart-*)` series
  colors; `LogsPanel` consumes `var(--ll-chart-danger)`.
- `RequestRatePanel` now uses dashed line/legend swatches as a non-color cue.
  The dash cycle length is intentionally not aligned with the six chart colors,
  so the seventh route does not look identical to the first.
- `LatencyPanel` now uses a wider dash cycle for groups and varied stroke
  widths across percentiles so custom percentile sets are less color-dependent.

### Contracts and docs

- `status-tone-contrast.test.ts` now checks:
  - warning icon/dot contrast against the effective warning tint (>= 3:1).
  - warning foreground text contrast against the same surfaces (>= 4.5:1).
- `themes.test.ts` now covers legacy built-in warning canonicalization, Dusk
  warning foreground canonicalization, static CSS warning foreground fallback,
  and custom-dark-theme chart palette selection.
- `chart-colors.contract.test.ts` scans production observability chart files
  (including `chart-palette.ts`) for raw color literals and pins the shared
  palette to dedicated `--ll-chart-*` variables.
- `.llm/design-system.md` and the raw Tailwind palette-class guard comments now
  point to the chart color contract instead of describing chart hex colors as a
  future follow-up.

## Red / Green

- Red: added warning non-text contrast and raw chart-color contract tests; they
  failed against the old `#B58517` / `#A87A13` warning values and the raw
  Recharts hex literals.
- Green: updated tokens, runtime themes, mobile mirror, chart palette seam, and
  chart consumers until focused checks passed where the local runner was able
  to execute.

## Adversarial review loop

- Initial chart/theme explorers confirmed the likely files and test shape.
- Round 1 reviewers found:
  - persisted Warm/Paper built-in themes would keep the old failing warning
    token;
  - static CSS warning foreground was still white;
  - Dusk runtime warning foreground failed on warning tints;
  - the first chart contract did not scan the new palette module;
  - semantic status tokens were too weak as a categorical chart palette.
- Fixes:
  - generalized built-in legacy canonicalization;
  - corrected static and runtime warning foregrounds;
  - strengthened chart-color contract scanning;
  - moved charts to dedicated `--ll-chart-*` variables;
  - added request-rate non-color stroke cues.
- Final warning reviewer: SHIP, no severity findings.
- Final chart reviewer round 1 found two medium issues:
  - custom dark themes still received the light chart palette;
  - color and dash cycles repeated together.
- Fixes:
  - `applyTheme()` now selects chart palettes by background luminance;
  - request-rate dash cycle length no longer aligns with the color cycle;
  - latency gained a wider dash cycle and percentile stroke-width variation.
- Final chart reviewer round 2 found one remaining medium issue:
  - the custom theme UI accepts 3-digit hex values, but luminance parsing only
    handled 6-digit hex, so `#111` still classified as light.
- Fix: `hexToRgb()` now expands valid shorthand hex before luminance checks, and
  `themes.test.ts` covers shorthand custom dark themes.

## Verification

- `npm run typecheck:test --workspace web` — passed.
- Targeted web ESLint for changed files — passed:
  `chart-palette.ts`, observability panels/tests, status-tone/theme tests,
  `themes.ts`, and raw-palette guard.
- Final targeted web ESLint rerun after the shorthand parser patch hung in this
  container and was interrupted; `typecheck:test` and static shorthand checks
  passed after the final patch.
- `npm test --workspace @lit-ledger/mobile -- src/theme/theme-parity.test.ts src/theme/tokens.test.ts`
  — 19 passed.
- Direct static contrast/palette script — passed for warning icon/text contrast
  and raw chart-palette literals.
- `git diff --check` — passed.
- `npm run check:plan-checkboxes` — passed.
- `make lint-skill-sizes` — passed with existing critical-size warnings only.
- `make lint-llm-instructions` — passed.
- `make check-agent-workflow-preflights` — passed after installing the missing
  local `goimports` tool with `go install golang.org/x/tools/cmd/goimports@v0.44.0`.
- `make agent-workflow-checks` — passed.

## Verification caveat

Focused web Vitest suites initially passed before the later adversarial fixes,
but subsequent web Vitest invocations in this container repeatedly failed before
test import with `vitest-pool` worker startup timeouts or hung under the threads
pool. The reliable signals after the final fixes were TypeScript, targeted
ESLint, mobile Vitest parity, static contrast checks, full agent workflow
checks, and sub-agent review.

## Remaining Phase 6.5 work

- Decide the long-term role of `design-system/`.
- Continue migrating high-value web surfaces to shared primitives.
- Define reader-facing mobile/web screen patterns.
- Add critical-route desktop/mobile visual-regression coverage.
