---
name: "settings-registry-playbook"
description: "Step-by-step playbook for adding a user-tunable setting (key naming, Setting literal, contract test, TS mirror regeneration, rendering in Settings.tsx or the legacy allowlist, WizardStep, CHANGELOG), the enforcement-layer table, and the common-mistakes table for the settings registry. Use when adding, changing, or debugging an app_config-backed setting."
metadata:
  trigger: "add setting, new setting playbook, SettingField, REGISTRY_BY_KEY, SETTINGS_LEGACY_ALLOWLIST, generate-settings-registry, settings-coverage test, KindRatio, untyped nil Default, common mistakes settings"
  category: "feature"
---

# Skill: Settings Registry — Playbook & Enforcement

Child of [settings-registry](../settings-registry/SKILL.md); invariants 1-9 and the Why
live in the parent.

## Enforcement Layers

| Layer                                                                                                                                                                           | What it catches                                                                                                                                   | Runner                                                      |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| Go test [`internal/settings/registry_contract_test.go`](../../../internal/settings/registry_contract_test.go)                                                                   | Unregistered literal/identifier keys; type-mismatched Defaults; KindEnum invariants; KindDependency+Resetable; credential-suffix Sensitivity rule | `go test ./internal/settings/...`                           |
| Go test [`internal/settings/registry_test.go`](../../../internal/settings/registry_test.go) and [`registry_review_test.go`](../../../internal/settings/registry_review_test.go) | Register-time panics, deepCopy isolation, `Validate` per-Kind rules, `FuzzValidate`                                                               | `go test -race ./internal/settings/...`                     |
| Generator [`cmd/generate-settings-registry`](../../../cmd/generate-settings-registry)                                                                                           | Byte-deterministic Go→TS mirror; KindEnum empty-Options rejection                                                                                 | `make generate-settings-registry`                           |
| Shell lint [`scripts/lint-settings-registry-mirror.sh`](../../../scripts/lint-settings-registry-mirror.sh)                                                                      | TS mirror staleness                                                                                                                               | `check-agent-workflow-preflights` + `agent-workflow-checks` |
| Vitest [`web/src/__tests__/settings-coverage.test.tsx`](../../../web/src/__tests__/settings-coverage.test.tsx)                                                                  | Surfaced/WizardStep settings missing from `Settings.tsx` / `SetupWizard.tsx`                                                                      | `cd web && npx vitest run`                                  |

Skill size ceiling enforced by `make lint-skill-sizes` (≤150 lines).

---

## When to Add a New Setting (Playbook)

1. **Pick a stable lowercase snake_case key**. Group ≈ the Settings UI
   section. If your key is credential-shaped, end it with one of the
   suffixes in
   [`credentials.go:21-30`](../../../internal/settings/credentials.go#L21-L30)
   so the Sensitivity heuristic enforces redaction automatically.

2. **Add a `Setting{...}` literal** in the appropriate
   `internal/settings/*.go` `init()` block (or create a new file if no
   group fits). Choose `Kind`, `Default`, `Sensitivity`, `Surfaced`,
   `Resetable` carefully. Use untyped nil for `Default: nil` — a typed
   nil pointer reads as non-nil under interface comparison.

3. **Run `go test -race ./internal/settings/...`** — the contract test
   asserts the registration; if Sensitivity is wrong for credential-
   shaped keys, you'll see a `CredentialSuffixViolation`.

4. **Run `make generate-settings-registry`** to refresh
   `web/src/lib/settings-registry.ts`. Commit the regenerated file in
   the same change.

5. **Render the new field**. Either add a
   `<SettingField setting={REGISTRY_BY_KEY['<key>']} />` to
   `Settings.tsx`, OR (for legacy fields needing custom UI) update
   `SETTINGS_LEGACY_ALLOWLIST` in
   `web/src/__tests__/settings-coverage.test.tsx` with a rationale
   comment. Prefer the SettingField path — the allowlist is a soft-fail
   seam, not a permanent home.

6. **If `WizardStep` is set, render the field in the matching wizard
   step component**.

7. **Run `cd web && npx vitest run src/__tests__/settings-coverage.test.tsx`**.

8. **Update `CHANGELOG.md`** under `## [Unreleased]` if the setting is
   user-facing.

---

## Common Mistakes

| Mistake                                                                                 | Consequence                                                                                                                                                                         |
| --------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Reading `app_config` by literal key without registering it in `settings.All()`          | Contract test fails at `go test`; if you slipped past the test by using an identifier, `Register` panics on the eventual settings-side registration when `Default` doesn't validate |
| Forgetting `make generate-settings-registry` after adding/changing a setting            | `lint-settings-registry-mirror` fails in explicit preflight/full gates; CI blocks the merge                                                                                         |
| Setting `Sensitivity: SensPublic` on a `*_api_key` / `*_token` / `*_secret` key         | `frozenSettingViolation` rejects via `CredentialSuffixViolation`; the registry refuses the entry at init                                                                            |
| Choosing `Resetable=true` with no `Default` and `Required=false`                        | `Register` panics at init: "Resetable=true with no Default and Required=false"                                                                                                      |
| `Surfaced=true` without rendering in `Settings.tsx` (and without an allowlist entry)    | Vitest `settings-coverage.test.tsx` fails with the missing key                                                                                                                      |
| `KindDependency` with `Resetable=true`                                                  | `Register` panics at init; dep keys are owned by `deps.Manager`, not the generic reset path                                                                                         |
| Using a typed nil pointer for `Default` (e.g. `Default: (*string)(nil)`)                | Reads as non-nil under interface comparison; `FormatDefault` produces a surprising failure. Use untyped `Default: nil`                                                              |
| Persisting a `KindBool` value as `"True"` or `"TRUE"` without calling `Normalize` first | Storage drift between writers; case-sensitive comparisons start to fail downstream                                                                                                  |

| Adding a credential-shaped suffix not in
[`credentials.go`](../../../internal/settings/credentials.go) | The heuristic doesn't fire; the new suffix is silently SensPublic-allowed. Extend the slice and document |

---

## Related Skills

- [settings-registry](../settings-registry/SKILL.md) — parent skill: invariants 1-9.
- [settings-registry-reset-credentials](../settings-registry-reset-credentials/SKILL.md) —
  reset semantics for credential-shaped keys.
- [dependency-autohost](../dependency-autohost/SKILL.md) — the `dep.*`
  settings this playbook registers for auto-hosted deps.
