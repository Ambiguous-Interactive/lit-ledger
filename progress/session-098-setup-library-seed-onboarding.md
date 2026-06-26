# Session 098: Setup And Library-Seed Onboarding

## Scope

Completed one focused Phase 6.5 sub-item:

- Migrate setup and library-seed onboarding to the production design system.

Deferred by design:

- Dashboard, catalog grid/list/filtering, book detail/edit, contacts, loans,
  memberships, activity, observability, imports/exports, ebook sync, source
  configuration, and Calibre management surfaces remain open under the same
  Phase 6.5 high-value web-surface item.

## Changes

- Added a shared `OnboardingShell` and `OnboardingStepIntro` primitive for
  setup-style public onboarding flows.
- Migrated the setup wizard and first-library seed wizard onto the shared
  shell with the `ll-eyebrow` brand treatment, `ll-serif` level-one step
  headings, semantic token surfaces, and stable shell markers for tests.
- Replaced setup wizard one-off status paragraphs with shared `Banner`
  warning/error/success surfaces where setup actions report status.
- Converted import-source, LLM-model, and theme selection cards into native
  keyboard-reachable buttons with pressed-state semantics where applicable.
- Kept Calibre, import, External APIs, LLM, theme, and final setup behavior
  intact while adding guards for stale delayed success timers after Back.
- Added mounted guards for setup-step save mutations so late server responses
  cannot advance the wizard after the user has navigated away from a step.
- Hardened Calibre and Ollama dependency-mode persistence so Continue retries a
  failed eager mode write instead of silently dropping the user's choice.
- Updated `PLAN.md` and `CHANGELOG.md` for the completed onboarding slice.

## Red-Green Notes

- Added focused shell/heading tests for setup and library seed onboarding that
  fail against the legacy unbranded wrappers.
- Added keyboard and pressed-state tests for import source, LLM model, and
  theme choices before migrating those clickable card surfaces to native
  buttons.
- Added race-guard tests for Calibre persisted-enabled loading, Calibre and
  Ollama dependency-mode retry-on-Continue, and stale delayed success timers on
  External APIs, LLM, Theme, and Calibre steps.
- Added pending-response regressions for External APIs, LLM model save, LLM
  Continue, and Theme save so late mutation success cannot move the user from a
  previous step after Back.
- Implemented the shared shell migration and timer/dependency-mode guards until
  the focused onboarding and race tests passed.

## Review Loop

- An explorer mapped the setup/library-seed surfaces and identified the shared
  shell plus step-intro primitive as the smallest safe design-system slice.
- The first adversarial pass found paragraph semantics, truthy meta rendering,
  non-native clickable selection cards, and a loading branch outside the shell.
  Fixed all four and added/updated tests to pin the contract.
- The second adversarial pass found stale delayed success timers, Calibre
  enabled-state loading races, and dependency-mode persistence gaps. Fixed the
  production flows and added regression coverage.
- The final adversarial pass found only residual coverage gaps. Added direct
  tests for Ollama retry and LLM/Theme/Calibre delayed-advance cleanup.
- A closing adversarial pass found late mutation success could still advance
  after Back while the save request was pending. Fixed it with mounted guards
  and added direct pending-response regressions.
- The follow-up adversarial pass confirmed the late-mutation issue was closed
  and found invalid block-content wrappers inside library-seed offer buttons.
  Replaced those inner wrappers with phrasing-safe spans while preserving the
  visual card layout and keyboard behavior.

## Verification

Passed:

- `npm run test --workspace web -- --run src/pages/__tests__/SetupWizard.test.tsx -t "setup flow race guards"`
- `npm run test --workspace web -- --run src/pages/__tests__/LibrarySeedWizard.test.tsx src/pages/__tests__/SetupWizard.test.tsx`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/onboarding-shell.tsx src/pages/LibrarySeedWizard.tsx src/pages/SetupWizard.tsx src/pages/__tests__/LibrarySeedWizard.test.tsx src/pages/__tests__/SetupWizard.test.tsx --max-warnings=0`
- `npm run test --workspace web -- --run src/__tests__/no-raw-palette-color-classes.test.ts`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`
