package services

import "testing"

// TestValidationErrorErrorOmitsDetail pins the security contract: the
// operator-only Detail field must never appear in the string returned by
// Error(). Callers that accidentally propagate err.Error() to an HTTP
// response should get the sanitized "Field: Message" shape and nothing
// more — the raw underlying error, attempted value, or filesystem path
// lives in Detail and is surfaced only to server-side logs.
func TestValidationErrorErrorOmitsDetail(t *testing.T) {
	t.Parallel()
	err := &ValidationError{
		Field:   "value",
		Message: "safe client-facing reason",
		Detail:  "raw /secret/filesystem/path rejected as non-existent",
	}
	got := err.Error()
	want := "value: safe client-facing reason"
	if got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if got == err.Detail || len(got) > len(want) {
		t.Fatalf("Error() must not include Detail, got %q", got)
	}
}
