package api

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// Test-only re-exports of unexported config value validators so the external
// api_test package can assert on their ValidationError shape directly without
// spinning up the full HTTP stack. Keeping these in an _test.go file ensures
// they never leak into the production surface.

// ExportValidateDataDirectoryOverrideValue exposes
// validateDataDirectoryOverrideValue to the external api_test package.
func ExportValidateDataDirectoryOverrideValue(value string) error {
	return validateDataDirectoryOverrideValue(value)
}

// ExportValidateCalibreEnabledValue exposes validateCalibreEnabledValue to
// the external api_test package.
func ExportValidateCalibreEnabledValue(value string) error {
	return validateCalibreEnabledValue(value)
}

// ExportNewCalibreScheduleHandlerWithReader permits a test to pause the
// handler after reading the schedule from the real repository.
func ExportNewCalibreScheduleHandlerWithReader(scheduler *services.SchedulerService, repo calibreScheduleReader) *CalibreScheduleHandler {
	return &CalibreScheduleHandler{scheduler: scheduler, repo: repo}
}

// ExportRegisteredServerRoutes returns the "METHOD /path" routes that the
// contract tests' AST walker finds in RegisterRoutes and cmd/server/main.go.
func ExportRegisteredServerRoutes(t *testing.T) map[string]struct{} {
	t.Helper()

	routes := map[string]struct{}{}
	for key := range registeredServerRoutes(t, repositoryRoot(t)) {
		routes[formatRouteContractKey(key)] = struct{}{}
	}
	return routes
}
