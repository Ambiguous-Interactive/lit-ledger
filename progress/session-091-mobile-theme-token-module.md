# Session 091 — Phase 6.5 Mobile Token/Theme Module

## Summary

Implemented the Phase 6.5 "Define the mobile token/theme module for
`apps/mobile`" item: a shared design-token/theme system for the Expo app so
native screens render with the same semantic design language as the web app
(warm/paper/dusk palette, radius scale, density spacing, typography intent,
motion durations, and elevation) instead of re-creating web styles by hand with
ad-hoc hex colors.

The web token bridge `web/src/index.css` is the single source of truth; the
mobile module mirrors it and a parity contract test fails the build if the two
ever drift — matching this repo's established "mirror contract" culture.

Phase 6 (Library Membership Authorization) and the Phase 6.5 shared web
primitives (session 090) were already complete, so the mobile theme module was
the highest-value, self-contained Phase 6.5 frontier with a clearly defined test
contract ("Token contract tests for web and mobile theme parity").

## PLAN items advanced / completed

Phase 6.5 — Product UX And Design System Foundation:

- [x] Define the mobile token/theme module for `apps/mobile`.

One large PLAN item this session.

## What changed

### New module (`apps/mobile/src/theme/`)

- `tokens.ts` — the canonical mobile token tables and `buildTheme(name,
density)` resolver.
  - `ThemeColors`: 26 semantic colors per theme mirroring the web `--ll-*`
    custom properties for **warm**, **paper**, and **dusk** (hex + rgba values
    transcribed verbatim, including dusk's translucent status backgrounds).
  - `Radii` (xs/sm/md/lg/xl/pill), `DensitySpacing` (rowHeight / cardPadding /
    cellPadding split into vertical+horizontal), `FontFamilies` (primary family
    of each web stack: Plus Jakarta Sans / Newsreader / JetBrains Mono),
    `Motion` (120/180/320 ms), and an `Elevation` scale (sm/md/lg) shaped for
    React Native (`shadowColor`/`shadowOffset`/`shadowOpacity`/`shadowRadius` +
    Android `elevation`) over the shared warm `rgb(74, 48, 24)` shadow tint.
  - `Typography`: mobile-owned semantic text roles (eyebrow/title/heading/body/
    label/caption/mono) built from the shared families — serif titles, sans
    body, mono technical values, per the design contract.
  - `buildTheme` returns a fully **cloned** `Theme` per call (colors, radii,
    spacing, fonts, motion, elevation incl. nested `shadowOffset`, typography)
    so callers can never mutate shared token state.
  - `defaultThemeForColorScheme` maps the system scheme to a default theme
    (warm in light, dusk in dark), mirroring the web default.
- `ThemeProvider.tsx` — `ThemeProvider` (resolves theme from explicit
  `theme`/`density` props or `useColorScheme()`, memoized on those inputs) and
  `useTheme()` (throws outside a provider so missing providers fail loudly).

### Migrated Expo screens (ad-hoc hex → semantic tokens)

- `app/_layout.tsx` — wraps the app in `<ThemeProvider>` outside the auth
  provider so every screen (including unauthenticated states) gets the theme.
- `app/index.tsx` — connect-your-library + library-access screens now build
  styles via `useMemo(() => createStyles(theme), [theme])`; serif page titles,
  mono server-URL, accent primary button with theme `fgOnAccent` text (dark on
  dusk), `elevation.sm` on the card, and a higher-contrast placeholder color.
- `app/auth/callback.tsx` — OIDC handoff screen migrated to the same pattern.

### Tests (red → green)

- `theme-parity.test.ts` — parses `web/src/index.css` and asserts the mobile
  module mirrors **every** color token (forward + reverse "no unmapped mobile
  color" check), the radius scale, all three density blocks (including the
  two-value `pad-cell` parse), motion durations, the primary font family of
  each role, the warm shadow tint behind `--ll-shadow-*`, and the light/dark
  color-scheme intent.
- `tokens.test.ts` — `buildTheme` shape across all theme×density pairs, the
  44px minimum row height (touch targets), per-call immutability of colors and
  of nested elevation objects, the dusk dark-`fgOnAccent` design rule, and
  `defaultThemeForColorScheme` mapping.

## Red / Green

- Red: wrote `tokens.test.ts` + `theme-parity.test.ts` first and confirmed
  failure (module-not-found) before implementing.
- Green: implemented `tokens.ts` then `ThemeProvider.tsx`, then migrated the
  screens; 30 mobile tests pass.

## Constraints respected

- `check:mobile-unused-exports` requires every **value** export to be imported
  by a non-test mobile module. The module exposes exactly `THEME_NAMES`,
  `DENSITY_NAMES`, `buildTheme`, `defaultThemeForColorScheme` (all imported and
  used by `ThemeProvider.tsx`) and `ThemeProvider`, `useTheme` (imported by the
  app screens). Token tables / `elevation` / `cloneElevation` are module-private;
  all interfaces are type-only exports. Gate passes.
- `defaultThemeForColorScheme` accepts a broad input so it composes with RN's
  `useColorScheme()` (which can yield `"unspecified"`).

## Sub-agent adversarial review loop

- Round 1 — three parallel adversarial reviewers (parity/correctness,
  RN/React correctness, design-system fidelity/a11y):
  - Parity reviewer: verified all 78 color tokens (26 × 3) match byte-for-byte,
    regex block extraction is safe, and the drift-detection + reverse-mapping
    checks are sound. No bugs.
  - RN/React reviewer: verified `useMemo` deps, provider hierarchy guarantees,
    RN-valid style props/`fontWeight` strings/rgba colors, typography spread +
    override pattern, and the unused-exports gate. No bugs.
  - Design-system reviewer: confirmed palette fidelity, dusk dark-on-accent,
    zero leftover hex, serif/mono usage, 44px+ touch targets, alert roles —
    and flagged (a) missing elevation/shadow tokens vs the `--shadow-1` card
    rule and (b) low dusk placeholder contrast (fg4).
- Fixes: added the RN `Elevation` scale + shadow-tint parity test and applied
  `elevation.sm` to the card; switched the placeholder to `fg3` (≈5.7:1 on the
  input surface). Added an elevation-immutability unit test.
- Round 2 — a fresh verifier confirmed shadow props are valid/monotonic, the
  tint `#4a3018` equals `rgb(74,48,24)`, `cloneElevation` is sound, no parity
  break, no orphaned exports, and the placeholder change improves contrast:
  verdict **SHIP**, no blockers.

## Verification

- `npm test --workspace @lit-ledger/mobile` — 30 passed (5 files).
- `npm run typecheck:mobile` (`tsc --noEmit`) — clean.
- `npm run check:mobile-unused-exports` — passes.
- `npm run check:plan-checkboxes` — 0 warnings.
- Prettier-formatted all new/changed files.

## Notes / follow-ups (remaining Phase 6.5 items, untouched this session)

- Decide the long-term role of `design-system/` (directional — needs operator
  input).
- Migrate high-value **web** surfaces to the new design system.
- Define reader-facing mobile/web screen patterns (catalog/detail/checkout/
  shelf/loans/notifications/settings) — now unblocked by this theme module.
- Replace remaining legacy raw semantic color classes in production web UI.
- Visual-regression coverage for critical routes at desktop/mobile widths.
- Typography size/weight values are mobile-owned (no web CSS token to mirror),
  so they are intentionally not parity-tested; the font _families_ are.
