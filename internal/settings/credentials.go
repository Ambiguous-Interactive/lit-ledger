package settings

import (
	"fmt"
	"strings"
)

// credentialSuffixesRequiringRedaction lists key-name suffixes whose
// values are sensitive enough that SensPublic is always wrong. Adding
// a new credential-shaped suffix only requires touching this slice and
// the matching skill doc; CredentialSuffixViolation is the single
// enforcement entry point shared by both the in-package review tests
// and the cross-package contract test, so the suffix list cannot drift
// between the two checks.
//
// Match policy: the registry rejects any registration whose Key ends
// in one of these suffixes and whose Sensitivity is below
// SensRedactInList. SensSecret remains the preferred level when the
// value is never displayed even per-key; the violation message in
// validateRegistration steers authors toward that choice.
var credentialSuffixesRequiringRedaction = []string{
	"_api_key",
	"_api_token",
	"_secret",
	"_token",
	"_password",
	"_private_key",
	"_access_key",
	"_signing_key",
}

// CredentialSuffixViolation returns a non-empty diagnostic string when
// s.Key carries a credential-shaped suffix but its Sensitivity is
// below SensRedactInList; returns "" when the registration satisfies
// the rule.
//
// Exported so the cross-package contract test in
// internal/settings/registry_contract_test.go (settings_test package)
// and the in-package review test in registry_review_test.go can share
// the same enforcement function. Without a shared entry point the
// suffix list silently drifts between the two suites.
func CredentialSuffixViolation(s Setting) string {
	for _, suffix := range credentialSuffixesRequiringRedaction {
		if strings.HasSuffix(s.Key, suffix) && s.Sensitivity < SensRedactInList {
			return fmt.Sprintf(
				"setting %q: credential-shaped suffix %q requires Sensitivity >= SensRedactInList; got SensPublic",
				s.Key, suffix,
			)
		}
	}
	return ""
}
