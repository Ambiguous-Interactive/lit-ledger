# ADR 0004: Design System Source Of Truth

## Status

Accepted.

## Context

Phase 6.5 adopts the Claude Design export while the production web and mobile
apps continue to evolve independently. The repository needs one clear rule for
whether `design-system/` is a canonical source, an exploratory prototype, or a
generator input.

Leaving the export ambiguous creates two risks:

- Production code could import prototype JSX/globals directly and bypass typed,
  accessible primitives.
- Future UI work could treat visual tweaks in the export as production-ready
  without token, mobile parity, accessibility, and regression coverage.

## Decision

`design-system/` remains a checked-in reference artifact. It is useful for
visual comparison and future ideation, but it is not a runtime dependency and is
not a generator input.

The production design-system sources of truth are:

- `.llm/design-system.md` for agent/reviewer guidance.
- `web/src/index.css` for web semantic tokens and density variables.
- `web/src/components/ui/` for typed accessible web primitives.
- `apps/mobile/src/theme/` for mobile tokens and theme parity.

Production web/mobile code must promote any useful prototype idea through those
production surfaces instead of importing from `design-system/`. A future change
may promote the export into a generator/input workflow only if that change also
adds an explicit freshness contract, CI/preflight wiring, and ownership rules.

## Consequences

- The prototype can keep changing for exploration, but visible-canvas contracts
  still protect its local behavior.
- Production code remains type-checked, tested, theme-aware, and accessible.
- The design-system contract checker rejects imports from `design-system/` in
  production JS/TS source roots.
- PLAN Phase 6.5 can treat the role decision as complete while page migration
  and visual-regression coverage remain separate work.
