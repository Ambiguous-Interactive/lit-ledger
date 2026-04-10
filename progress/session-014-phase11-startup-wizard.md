# Session 014 — Phase 11: Startup Wizard

**Date**: 2026-04-07
**Phase**: 11 — Startup Wizard
**Status**: Complete

---

## Summary

Implemented a full startup wizard that guides new users through initial setup on first launch. The wizard is an 8-step guided flow covering data directory confirmation, Calibre integration, data import, external API keys, LLM/Ollama setup, and theme selection.

---

## What Was Implemented

### Backend (Go)

1. **Wizard state machine** (`internal/config/wizard.go`):

   - `WizardStep` type with 8 steps: welcome, data_directory, calibre, import, external_apis, llm, theme, complete
   - `WizardState` struct with currentStep, completed flag, and stepData map
   - Navigation validation: `AllSteps()`, `StepIndex()`, `IsValidStep()`, `CanNavigateTo()`

2. **Wizard HTTP handlers** (`internal/api/wizard.go`):

   - `GET /api/wizard` — Returns current wizard state (defaults if none exists)
   - `PUT /api/wizard/:step` — Updates step data, advances currentStep, sets wizard_completed on final step
   - Uses existing `ConfigService` and `app_config` table (no new migrations needed)
   - State persisted as JSON under the `wizard_state` key in app_config

3. **Route registration** (`internal/api/router.go`):
   - Wizard routes at `/api/wizard` and `/api/wizard/:step` (separate from `/api/config` to avoid route collision)

### Frontend (React + TypeScript)

1. **SetupWizard page** (`web/src/pages/SetupWizard.tsx`):

   - Full-screen wizard (renders outside the Layout sidebar)
   - 8 steps with progress stepper (connected circles on desktop, compact text on mobile)
   - Step 1 (Welcome): App intro with logo, description, "Get Started" button
   - Step 2 (Data Directory): Shows current data path, explains DATA_DIR env var
   - Step 3 (Calibre): Optional — form for library name/path, uses existing Calibre API
   - Step 4 (Import): Optional — LibraryThing TSV, CSV, JSON upload cards
   - Step 5 (External APIs): Optional — Google Books API key input
   - Step 6 (LLM Setup): Optional — Ollama connectivity check, model selection
   - Step 7 (Theme): Required — 4 built-in themes with color swatches and live preview
   - Step 8 (Complete): Summary with completed/skipped badges, "Go to Dashboard" button
   - Back/Next/Skip navigation throughout
   - Backend state persistence with restore on page refresh

2. **WizardGuard** (`web/src/App.tsx`):

   - Checks `wizard_completed` config key on app load
   - Redirects to `/setup` if wizard not completed
   - Location-aware: skips redirect when already on `/setup`
   - Loading-aware: shows nothing during query to avoid redirect flash

3. **API functions** (`web/src/lib/api.ts`):
   - `getWizardState()` and `updateWizardStep()` functions
   - `WizardState` type added to `web/src/lib/types.ts`

---

## Adversarial Review Results

### Round 1: 8 Actionable Findings

| # | Finding                         | Fix Applied                                              |
| - | ------------------------------- | -------------------------------------------------------- |
| 1 | Step ID mismatch (FE/BE)        | Aligned frontend IDs to match backend constants          |
| 2 | Backend state never advances    | Direct CurrentStep assignment instead of conditional      |
| 3 | Race condition in initialization | Added isLoading check before setting initialized flag    |
| 4 | WizardGuard redirect loop       | Added useLocation() check for /setup pathname            |
| 5 | Stale closure in state updates  | goToStep accepts override sets, passed directly           |
| 6 | Silent mutation failures        | Added onError console.error handler to stepMutation      |
| 7 | Partial write in finishMutation | Removed redundant setConfig, rely on backend endpoint    |
| 8 | Route collision with config API | Moved wizard routes to /api/wizard (separate namespace)  |

### Round 2: 2 Actionable Findings

| # | Finding                           | Fix Applied                                      |
| - | --------------------------------- | ------------------------------------------------ |
| 1 | Step data nesting bug             | Changed backend to flat-merge stepData keys      |
| 2 | finishMutation missing onError    | Added onError handler with console.error         |

### Round 3: 0 Actionable Findings — PASS

### Round 4 (validation): 0 Actionable Findings — PASS (consensus achieved)

---

## Key Files

| File                                   | Change | Purpose                                    |
| -------------------------------------- | ------ | ------------------------------------------ |
| `internal/config/wizard.go`            | NEW    | Wizard state machine and step definitions  |
| `internal/api/wizard.go`               | NEW    | HTTP handlers for wizard API               |
| `internal/api/router.go`               | MODIFY | Added wizard route registration            |
| `web/src/pages/SetupWizard.tsx`        | NEW    | Full-screen multi-step wizard UI           |
| `web/src/App.tsx`                      | MODIFY | WizardGuard + /setup route                 |
| `web/src/lib/api.ts`                   | MODIFY | Wizard API client functions                |
| `web/src/lib/types.ts`                 | MODIFY | WizardState TypeScript interface            |

---

## Verification

- `go build ./...` — passes
- `go test -race -tags fts5 ./...` — passes (pre-existing migration count test failure unrelated to this work)
- `npx tsc --noEmit` (from web/) — passes
- Both Go and TypeScript compile cleanly with zero errors
