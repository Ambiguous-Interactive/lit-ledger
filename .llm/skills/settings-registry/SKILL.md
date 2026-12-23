---
name: "settings-registry"
description: "Every user-tunable app_config key MUST be registered in internal/settings, mirrored to TS, and surfaced or allowlisted"
metadata:
  trigger: "app_config, settings registry, ConfigRepository, settings.Register, settings.All, generate-settings-registry, settings-registry.ts, SettingField, REGISTRY_BY_KEY, settings-coverage, KindEnum, KindDependency, KindBool, KindURL, KindPath, Sensitivity, SensRedactInList, SensSecret, CredentialSuffixViolation, frozenSettingViolation, Resetable, WizardStep, Surfaced, dep. settings"
  category: "feature"
---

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
secret in plaintext, and will fail CI before merge. Credential
sensitivity + reset semantics carry extra normative text in
[settings-registry-reset-credentials](../settings-registry-reset-credentials/SKILL.md).

1. **Registered**. Every key referenced via
   `*ConfigRepository.Get/Set/Delete/SetMany` (literal OR identifier-
   resolved) is registered in `internal/settings/All()` via a per-feature
   `init()` (one of `internal/settings/{calibre,general,external_apis,
notifications,backups,ollama}.go`). The contract test AST-walks the
   Go sources and rejects unregistered keys.

2. **Defaults closure**. Every entry has a non-nil `Default` OR
   `Required=true`. The `Default` value's Go type matches the declared
   `Kind` (see Kind constants in
   [`internal/settings/registry.go:55-66`](../../../internal/settings/registry.go#L55-L66));
   a wrong Go type panics at `Register` time AND fails the contract test.

3. **Resetable closure**. `Resetable=true` settings have a non-nil
   `Default` OR `Required=true`. `KindDependency` entries CANNOT be
   `Resetable=true` — they are owned by `deps.Manager` (see
   [`registry.go:188-194`](../../../internal/settings/registry.go#L188-L194)).

4. **Sensitivity heuristic**. Keys ending in a credential suffix
   (`_api_key`, `_token`, `_secret`, `_password`, …) MUST have
   `Sensitivity >= SensRedactInList`; credential-suffix keys also
   require `includeSecrets=true` to reset. Full suffix list, the
   `CredentialSuffixViolation` mechanism, and the reset semantics live
   in [settings-registry-reset-credentials](../settings-registry-reset-credentials/SKILL.md).

5. **TS mirror byte-equality**. `web/src/lib/settings-registry.ts` is
   auto-generated from the Go registry by
   `make generate-settings-registry` (which runs
   `cmd/generate-settings-registry`). Pre-push lint
   [`scripts/lint-settings-registry-mirror.sh`](../../../scripts/lint-settings-registry-mirror.sh)
   asserts byte-equality against a fresh generation. A drifted mirror
   means the UI is reading stale schema while the backend has moved on.

6. **TestOnly settings stay invisible**. `Setting{TestOnly: true}`
   entries (e.g., `dep.noop.*` in
   [`internal/settings/noop.go`](../../../internal/settings/noop.go))
   are stripped from `/api/config` list responses and from the TS
   mirror. Production-visible settings MUST leave the field false.

7. **Per-Kind validators**. The `Validate` function in
   [`internal/settings/validate.go`](../../../internal/settings/validate.go)
   enforces type-specific rules: `KindBool` is case-insensitive on input
   but normalized to lowercase via `Normalize`; `KindURL` enforces a
   scheme allowlist of `{http, https}`; `KindEnum` is case-sensitive
   against `Options`. `Normalize` MUST be called before persisting so
   storage stays case-stable.
   - `KindRatio`: stored as string-formatted float in `[0.0, 1.0]`;
     canonical form is two-decimal (`'0.85'`). UI renders as
     Slider+numeric input — see [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md).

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

## Children

| Child                                                                                  | Covers                                                                                      |
| -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| [settings-registry-reset-credentials](../settings-registry-reset-credentials/SKILL.md) | Reset semantics (Fix 4) for redacted/secret keys and the credential-suffix Sensitivity rule |
| [settings-registry-playbook](../settings-registry-playbook/SKILL.md)                   | Enforcement layers, the add-a-new-setting playbook, and the common-mistakes table           |

---

## Related Skills

- [settings-registry-playbook](../settings-registry-playbook/SKILL.md) — how to
  add a setting end-to-end.
- [dependency-autohost](../dependency-autohost/SKILL.md) — sibling skill for
  `dep.<id>.*` keys specifically; every auto-hosted Manager honors the
  Manager contract AND has its three settings registered here.
- [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md) — the
  socket-side contract that the `dep.calibre.mode=auto` and
  `dep.ollama.mode=auto` paths dispatch to.
- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — for fields
  rendered as enrichment selectors.
- [ui-empty-error-states](../ui-empty-error-states/SKILL.md),
  [ui-button-primitives](../ui-button-primitives/SKILL.md),
  [ui-path-inputs](../ui-path-inputs/SKILL.md) — for the Settings UI rendering
  rules (path-input fields MUST use `PathInputWithBrowser`, etc.).
- [calibre-integration](../calibre-integration/SKILL.md) — the canonical
  auto-host consumer; its `dep.calibre.*` keys are registered in
  [`internal/settings/calibre.go`](../../../internal/settings/calibre.go)
  and read via the manager wired in
  [`internal/deps/calibre/manager.go`](../../../internal/deps/calibre/manager.go).
