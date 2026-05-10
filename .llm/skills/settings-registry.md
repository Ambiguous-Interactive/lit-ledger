# Skill: Settings Registry

<!-- trigger: app_config, settings registry, ConfigRepository, settings.Register, settings.All, generate-settings-registry, settings-registry.ts, SettingField, REGISTRY_BY_KEY, settings-coverage, KindEnum, KindDependency, KindBool, KindURL, KindPath, Sensitivity, SensRedactInList, SensSecret, CredentialSuffixViolation, frozenSettingViolation, Resetable, WizardStep, Surfaced, dep. settings | Every user-tunable app_config key MUST be registered in internal/settings, mirrored to TS, and surfaced or allowlisted | Feature -->

**Trigger**: When adding, editing, or reviewing any file under
`internal/settings/`; any `*ConfigRepository.Get/Set/Delete/SetMany` call
site that adds a NEW literal or identifier key; `cmd/generate-settings-registry/`;
or `web/src/lib/settings-registry.ts`.

**Audience**: Any contributor — human or LLM — adding or modifying a
user-tunable setting (UI checkbox, URL field, API key, mode toggle, …).

---

## The Invariant

Every `app_config` key the application reads or writes MUST simultaneously
satisfy ALL of the following. A key that breaks any of these is either
silently invisible to the UI, breaks `/api/config/reset`, or leaks a
secret in plaintext, and will fail CI before merge.

**Reset semantics (Fix 4):** reset of any `Sensitivity >= SensRedactInList`
key (i.e. SensRedactInList AND SensSecret) requires `includeSecrets=true`
on both the bulk and per-key endpoints. The user-aligned rule is
"credentials persist across reset unless the user explicitly opts in" —
an API key tagged `SensRedactInList` is a secret from the user's
perspective just like a `SensSecret` value is, so a routine "reset to
defaults" must never wipe it. Enforced in
[`internal/settings/registry.go`](../../internal/settings/registry.go)
(`Defaults(includeSecrets)`) and
[`internal/api/config_reset.go`](../../internal/api/config_reset.go)
(`ResetAll` + `ResetKey` explicit-keys gate); locked in by
`TestConfigResetAll_NoKeysResetsEveryResetable`,
`TestConfigResetAll_IncludeSecretsTrueResetsCredentialKey`,
`TestConfigResetAll_ExplicitCredentialWithoutOptInReturns400`,
`TestConfigResetKey_CredentialWithoutOptInReturns400`,
`TestConfigResetKey_CredentialWithIncludeSecretsTrueResets`, and
`TestConfigResetKey_WireFormatIsQueryParamOnly` (the wire-format
fence — the per-key gate is `?includeSecrets=true` ONLY; a JSON body
flag must NOT be honored, so the gate cannot be bypassed by a client
that sends both shapes) in
[`internal/api/config_reset_test.go`](../../internal/api/config_reset_test.go)
plus the parent-state-lift Vitest in
[`web/src/pages/__tests__/Settings.reset-dialog.test.tsx`](../../web/src/pages/__tests__/Settings.reset-dialog.test.tsx)
and the controlled-dialog test in
[`web/src/components/__tests__/ResetConfirmDialog.test.tsx`](../../web/src/components/__tests__/ResetConfirmDialog.test.tsx).

1. **Registered**. Every key referenced via
   `*ConfigRepository.Get/Set/Delete/SetMany` (literal OR identifier-
   resolved) is registered in `internal/settings/All()` via a per-feature
   `init()` (one of `internal/settings/{calibre,general,external_apis,
notifications,backups,ollama}.go`). The contract test AST-walks the
   Go sources and rejects unregistered keys.

2. **Defaults closure**. Every entry has a non-nil `Default` OR
   `Required=true`. The `Default` value's Go type matches the declared
   `Kind` (see Kind constants in
   [`internal/settings/registry.go:55-66`](../../internal/settings/registry.go#L55-L66));
   a wrong Go type panics at `Register` time AND fails the contract test.

3. **Resetable closure**. `Resetable=true` settings have a non-nil
   `Default` OR `Required=true`. `KindDependency` entries CANNOT be
   `Resetable=true` — they are owned by `deps.Manager` (see
   [`registry.go:188-194`](../../internal/settings/registry.go#L188-L194)).

4. **Sensitivity heuristic**. Keys ending in `_api_key`, `_api_token`,
   `_secret`, `_token`, `_password`, `_private_key`, `_access_key`, or
   `_signing_key` MUST have `Sensitivity >= SensRedactInList`. Enforced
   by `frozenSettingViolation` via `settings.CredentialSuffixViolation`
   ([`internal/settings/credentials.go`](../../internal/settings/credentials.go)).
   The single suffix slice in `credentials.go` is the source of truth
   shared by the in-package review test and the cross-package contract
   test — extending the heuristic only requires touching that slice and
   this skill.

5. **TS mirror byte-equality**. `web/src/lib/settings-registry.ts` is
   auto-generated from the Go registry by
   `make generate-settings-registry` (which runs
   `cmd/generate-settings-registry`). Pre-push lint
   [`scripts/lint-settings-registry-mirror.sh`](../../scripts/lint-settings-registry-mirror.sh)
   asserts byte-equality against a fresh generation. A drifted mirror
   means the UI is reading stale schema while the backend has moved on.

6. **TestOnly settings stay invisible**. `Setting{TestOnly: true}`
   entries (e.g., `dep.noop.*` in
   [`internal/settings/noop.go`](../../internal/settings/noop.go))
   are stripped from `/api/config` list responses and from the TS
   mirror. Production-visible settings MUST leave the field false.

7. **Per-Kind validators**. The `Validate` function in
   [`internal/settings/validate.go`](../../internal/settings/validate.go)
   enforces type-specific rules: `KindBool` is case-insensitive on input
   but normalized to lowercase via `Normalize`; `KindURL` enforces a
   scheme allowlist of `{http, https}`; `KindEnum` is case-sensitive
   against `Options`. `Normalize` MUST be called before persisting so
   storage stays case-stable.
   - `KindRatio`: stored as string-formatted float in `[0.0, 1.0]`;
     canonical form is two-decimal (`'0.85'`). UI renders as
     Slider+numeric input — see [metadata-enrichment-ux](./metadata-enrichment-ux.md).

8. **WizardStep alignment**. Settings with non-empty `WizardStep` MUST
   be rendered in the corresponding wizard-step component. Enforced by
   `web/src/__tests__/settings-coverage.test.tsx`.

9. **Surfaced rendering**. Settings with `Surfaced=true` MUST be rendered
   in `web/src/pages/Settings.tsx`. The legacy allowlist
   `SETTINGS_LEGACY_ALLOWLIST` in `settings-coverage.test.tsx` admits
   manual rendering with rationale comments — it is the soft-fail seam
   for fields that need bespoke UI; reviewers should push back on new
   uses.

## Why

Without one source of truth, settings duplicate between Go and TS
mirrors, the wizard misses fields, search misses fields, reset misses
fields. Concretely:

- **Cost of a missed setting**: silent UI drift. The wizard advances
  without persisting; the field never appears in Settings; users cannot
  configure the feature.
- **Cost of a typo'd key**: runtime `ENOTFOUND` from
  `*ConfigRepository.Get` — the contract test catches this at `go test`
  time before the typo reaches production.
- **Cost of a wrong Sensitivity**: an API key returned in plaintext via
  `/api/config` list. `CredentialSuffixViolation` is the single
  enforcement function; missing it is an immediate security regression.

The registry's `Defaults()` is the only safe input to
`POST /api/config/reset`; a key that bypasses registration is also
unreachable from "Reset all to defaults".

---

## Enforcement Layers

| Layer                                                                                                                                                                     | What it catches                                                                                                                                   | Runner                                                        |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| Go test [`internal/settings/registry_contract_test.go`](../../internal/settings/registry_contract_test.go)                                                                | Unregistered literal/identifier keys; type-mismatched Defaults; KindEnum invariants; KindDependency+Resetable; credential-suffix Sensitivity rule | `go test ./internal/settings/...`                             |
| Go test [`internal/settings/registry_test.go`](../../internal/settings/registry_test.go) and [`registry_review_test.go`](../../internal/settings/registry_review_test.go) | Register-time panics, deepCopy isolation, `Validate` per-Kind rules, `FuzzValidate`                                                               | `go test -race ./internal/settings/...`                       |
| Generator [`cmd/generate-settings-registry`](../../cmd/generate-settings-registry/)                                                                                       | Byte-deterministic Go→TS mirror; KindEnum empty-Options rejection                                                                                 | `make generate-settings-registry`                             |
| Shell lint [`scripts/lint-settings-registry-mirror.sh`](../../scripts/lint-settings-registry-mirror.sh)                                                                   | TS mirror staleness                                                                                                                               | pre-push (per `.githooks/pre-push`) + `agent-workflow-checks` |
| Vitest [`web/src/__tests__/settings-coverage.test.tsx`](../../web/src/__tests__/settings-coverage.test.tsx)                                                               | Surfaced/WizardStep settings missing from `Settings.tsx` / `SetupWizard.tsx`                                                                      | `cd web && npx vitest run`                                    |

Skill size ceiling enforced by `make lint-skill-sizes` (≤300 lines).

---

## When to Add a New Setting (Playbook)

1. **Pick a stable lowercase snake_case key**. Group ≈ the Settings UI
   section. If your key is credential-shaped, end it with one of the
   suffixes in
   [`credentials.go:21-30`](../../internal/settings/credentials.go#L21-L30)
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
| Forgetting `make generate-settings-registry` after adding/changing a setting            | `lint-settings-registry-mirror` fails on pre-push; CI blocks the merge                                                                                                              |
| Setting `Sensitivity: SensPublic` on a `*_api_key` / `*_token` / `*_secret` key         | `frozenSettingViolation` rejects via `CredentialSuffixViolation`; the registry refuses the entry at init                                                                            |
| Choosing `Resetable=true` with no `Default` and `Required=false`                        | `Register` panics at init: "Resetable=true with no Default and Required=false"                                                                                                      |
| `Surfaced=true` without rendering in `Settings.tsx` (and without an allowlist entry)    | Vitest `settings-coverage.test.tsx` fails with the missing key                                                                                                                      |
| `KindDependency` with `Resetable=true`                                                  | `Register` panics at init; dep keys are owned by `deps.Manager`, not the generic reset path                                                                                         |
| Using a typed nil pointer for `Default` (e.g. `Default: (*string)(nil)`)                | Reads as non-nil under interface comparison; `FormatDefault` produces a surprising failure. Use untyped `Default: nil`                                                              |
| Persisting a `KindBool` value as `"True"` or `"TRUE"` without calling `Normalize` first | Storage drift between writers; case-sensitive comparisons start to fail downstream                                                                                                  |

| Adding a credential-shaped suffix not in
[`credentials.go`](../../internal/settings/credentials.go) | The heuristic doesn't fire; the new suffix is silently SensPublic-allowed. Extend the slice and document |

---

## Related Skills

- [dependency-autohost](./dependency-autohost.md) — sibling skill for
  `dep.<id>.*` keys specifically; every auto-hosted Manager honors the
  Manager contract AND has its three settings registered here.
- [supervisor-rpc-contract](./supervisor-rpc-contract.md) — the
  socket-side contract that the `dep.calibre.mode=auto` and
  `dep.ollama.mode=auto` paths dispatch to. Settings are the
  surface; the supervisor is the security boundary.
- [metadata-enrichment-ux](./metadata-enrichment-ux.md) — for fields
  rendered as enrichment selectors.
- [ui-empty-error-states](./ui-empty-error-states.md),
  [ui-button-primitives](./ui-button-primitives.md),
  [ui-path-inputs](./ui-path-inputs.md) — for the Settings UI rendering
  rules (path-input fields MUST use `PathInputWithBrowser`, etc.).
- [calibre-integration](./calibre-integration.md) — the canonical
  auto-host consumer; its `dep.calibre.*` keys are registered in
  [`internal/settings/calibre.go`](../../internal/settings/calibre.go)
  and read via the manager wired in
  [`internal/deps/calibre/manager.go`](../../internal/deps/calibre/manager.go).
