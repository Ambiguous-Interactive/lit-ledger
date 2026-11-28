package api

import "github.com/wallstop/lit-ledger/internal/services"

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
