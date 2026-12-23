---
name: "settings-registry-reset-credentials"
description: "Reset semantics and credential sensitivity for the settings registry: resetting any Sensitivity >= SensRedactInList key (SensRedactInList AND SensSecret) requires includeSecrets=true on bulk and per-key reset endpoints, the wire-format fence (?includeSecrets=true only, no JSON body flag), the credential-suffix list in credentials.go as the single Sensitivity source of truth, and the contract tests that lock it in. Use when touching reset endpoints, credential-shaped keys, or the Sensitivity heuristic."
metadata:
  trigger: "reset semantics, includeSecrets, SensRedactInList, SensSecret, CredentialSuffixViolation, frozenSettingViolation, credentials.go, credential suffix, api key reset, ResetAll, ResetKey, config_reset"
  category: "feature"
---

# Skill: Settings Registry — Reset & Credentials

Child of [settings-registry](SKILL.md); invariants 1-9 and the Why
live in the parent.

## Reset semantics (Fix 4)

Reset of any `Sensitivity >= SensRedactInList`
key (i.e. SensRedactInList AND SensSecret) requires `includeSecrets=true`
on both the bulk and per-key endpoints. The user-aligned rule is
"credentials persist across reset unless the user explicitly opts in" —
an API key tagged `SensRedactInList` is a secret from the user's
perspective just like a `SensSecret` value is, so a routine "reset to
defaults" must never wipe it. Enforced in
[`internal/settings/registry.go`](../../../internal/settings/registry.go)
(`Defaults(includeSecrets)`) and
[`internal/api/config_reset.go`](../../../internal/api/config_reset.go)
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
[`internal/api/config_reset_test.go`](../../../internal/api/config_reset_test.go)
plus the parent-state-lift Vitest in
[`web/src/pages/__tests__/Settings.reset-dialog.test.tsx`](../../../web/src/pages/__tests__/Settings.reset-dialog.test.tsx)
and the controlled-dialog test in
[`web/src/components/__tests__/ResetConfirmDialog.test.tsx`](../../../web/src/components/__tests__/ResetConfirmDialog.test.tsx).

## Credential-suffix Sensitivity heuristic

Keys ending in `_api_key`, `_api_token`,
`_secret`, `_token`, `_password`, `_private_key`, `_access_key`, or
`_signing_key` MUST have `Sensitivity >= SensRedactInList`. Enforced
by `frozenSettingViolation` via `settings.CredentialSuffixViolation`
([`internal/settings/credentials.go`](../../../internal/settings/credentials.go)).
The single suffix slice in `credentials.go` is the source of truth
shared by the in-package review test and the cross-package contract
test — extending the heuristic only requires touching that slice and
this skill. A credential-shaped suffix not in that slice is silently
SensPublic-allowed: extend the slice and document it.

## Related Skills

- [settings-registry](SKILL.md) — parent skill: invariants 1-9.
- [settings-registry-playbook](../settings-registry-playbook/SKILL.md) —
  the playbook and common-mistakes rows for credential-shaped keys.
