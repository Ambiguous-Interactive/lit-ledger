---
name: "ui-empty-error-states-onboarding"
description: "Two-stage onboarding gate for the dashboard — wizard_completed and library_seeded server config keys, the OnboardGate component, redirect flow /setup → /onboard → /dashboard, and multi-source page error boundaries"
metadata:
  trigger: "OnboardGate, WizardGate, wizard_completed, library_seeded, LibrarySeedWizard, SetupWizard, totalBooks, onboarding redirect, fresh install, ErrorBoundary, multi-source page"
  category: "feature"
---

# Skill: UI Empty/Error States — Onboarding Gate

Parent skill: [ui-empty-error-states](../ui-empty-error-states/SKILL.md)

**Trigger**: When wiring the `/setup` → `/onboard` → `/dashboard` flow
or gating a page on seeded-library state.

---

## Two-Stage Onboarding Gate

Two server-side config keys gate the dashboard. Both live in the
config table — never `localStorage` (clearing browser data should not
re-trigger the wizard).

```text
                 ┌─────────────────┐
  request /  →   │ wizard_completed │  no  →  redirect /setup  (SetupWizard:
                 │       == true?   │           sources, LLM, themes)
                 └────────┬────────┘
                          │ yes
                          ▼
                 ┌──────────────────────┐
                 │ library_seeded == true│  no  →  redirect /onboard
                 │  OR totalBooks > 0?  │         (LibrarySeedWizard: Add-a-Book /
                 └────────┬─────────────┘          Connect-Calibre / Import)
                          │ yes
                          ▼
                    /dashboard renders
```

- **Stage 1 — `wizard_completed`**: gates `/setup`. The existing
  `WizardGate` (see `web/src/App.tsx`) covers initial config (source
  connectors, LLM provider keys, theme) via `SetupWizard`.
- **Stage 2 — `library_seeded`** OR `totalBooks > 0`:
  gates `/onboard`. `LibrarySeedWizard` offers three entry points:
  Add-a-Book, Connect-Calibre, Import (TSV/CSV/OPML).
- **Stage 3**: dashboard renders. All tiles assume seeded data is the
  _normal_ path; empty tiles default to `hideWhenZero`.

The `OnboardGate` component in [web/src/App.tsx](../../../web/src/App.tsx) wraps
the existing `WizardGate` and MUST resolve both stages before rendering
children to avoid a flash of dashboard between the queries.

### Multi-source pages

Pages combining a snapshot fetch with an SSE patch stream MUST wrap the
page body in `<ErrorBoundary>` and render three explicit branches
(loading / error / ready) themselves; never delegate the error path to a
single child. A child swallowing the error leaves the page blank on
first load — see Activity page regression. Reset with a manual nonce so
a transient failure doesn't poison the cache permanently.
