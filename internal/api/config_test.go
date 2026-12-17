package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func TestConfigPutDataDirectoryOverrideAcceptsValidAbsoluteWritableDirectory(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	override := t.TempDir()
	body := fmt.Sprintf(`{"value":%q}`, override)

	rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := repo.Get(context.Background(), config.AppConfigKeyDataDirectoryOverride)
	if err != nil {
		t.Fatalf("Get returned unexpected error: %v", err)
	}
	if stored.Value != override {
		t.Fatalf("stored value = %q, want %q", stored.Value, override)
	}
}

func TestConfigPutDataDirectoryOverrideRejectsInvalidValue(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	tests := []struct {
		name string
		body string
	}{
		{name: "relative path", body: `{"value":"relative/path"}`},
		{name: "non-existent", body: `{"value":"/path/that/does/not/exist/anywhere/please"}`},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			var resp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &resp)
			if resp.Error.Code != http.StatusBadRequest {
				t.Fatalf("response error code = %d, want %d", resp.Error.Code, http.StatusBadRequest)
			}
			if resp.Error.Message == "" {
				t.Fatal("response error message is empty, want structured validation message")
			}
		})
	}
}

func TestConfigPutDataDirectoryOverrideRejectsFileAsDirectory(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	filePath := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	body := fmt.Sprintf(`{"value":%q}`, filePath)
	rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestConfigPutDataDirectoryOverrideEmptyValueClearsOverride(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	// Seed an existing override row so the empty-value PUT has something to
	// clear — this proves "empty means delete" semantics end-to-end.
	seed := t.TempDir()
	seedBody := fmt.Sprintf(`{"value":%q}`, seed)
	if rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, seedBody); rec.Code != http.StatusOK {
		t.Fatalf("seeding override: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, `{"value":""}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Empty-string semantics: the row is deleted, not stored as "". A
	// subsequent Get must return ErrNotFound so the startup peek treats it
	// as "unset".
	if _, err := repo.Get(context.Background(), config.AppConfigKeyDataDirectoryOverride); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Get after clear: expected ErrNotFound, got %v", err)
	}

	// Idempotent: a second clear on an already-missing row is still 204.
	rec2 := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, `{"value":""}`)
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("second clear: expected 204, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestConfigPutDataDirectoryOverrideInvalidValueLeavesExistingRowUnchanged(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	// Seed a valid override so we can assert it's preserved after the
	// rejected PUT — regression guard against overeager mutation on the
	// error path.
	validDir := t.TempDir()
	seedBody := fmt.Sprintf(`{"value":%q}`, validDir)
	if rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, seedBody); rec.Code != http.StatusOK {
		t.Fatalf("seeding override: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, `{"value":"relative/path"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("rejected PUT: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := repo.Get(context.Background(), config.AppConfigKeyDataDirectoryOverride)
	if err != nil {
		t.Fatalf("Get after rejected PUT: %v", err)
	}
	if stored.Value != validDir {
		t.Fatalf("stored value = %q, want unchanged %q", stored.Value, validDir)
	}
}

func TestConfigPutCalibreEnabledValidatesBoolean(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantStored string
	}{
		{name: "true", body: `{"value":"true"}`, wantStatus: http.StatusOK, wantStored: "true"},
		{name: "false", body: `{"value":"false"}`, wantStatus: http.StatusOK, wantStored: "false"},
		{name: "TRUE normalized", body: `{"value":"TRUE"}`, wantStatus: http.StatusOK, wantStored: "true"},
		{name: "FALSE normalized", body: `{"value":"FALSE"}`, wantStatus: http.StatusOK, wantStored: "false"},
		{name: "True mixed case", body: `{"value":"True"}`, wantStatus: http.StatusOK, wantStored: "true"},
		{name: "whitespace trimmed then normalized", body: `{"value":"  TRUE  "}`, wantStatus: http.StatusOK, wantStored: "true"},
		{name: "1 rejected", body: `{"value":"1"}`, wantStatus: http.StatusBadRequest},
		{name: "t rejected", body: `{"value":"t"}`, wantStatus: http.StatusBadRequest},
		{name: "yes rejected", body: `{"value":"yes"}`, wantStatus: http.StatusBadRequest},
		{name: "empty treated as false", body: `{"value":""}`, wantStatus: http.StatusOK, wantStored: ""},
		{name: "garbage", body: `{"value":"not-a-bool"}`, wantStatus: http.StatusBadRequest},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyCalibreEnabled, tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			stored, err := repo.Get(context.Background(), config.AppConfigKeyCalibreEnabled)
			if err != nil {
				t.Fatalf("Get returned unexpected error: %v", err)
			}
			if stored.Value != tc.wantStored {
				t.Fatalf("stored value = %q, want %q", stored.Value, tc.wantStored)
			}
		})
	}
}

// TestConfigValidatorFieldIsValueNotKey asserts that
// validateDataDirectoryOverrideValue and validateCalibreEnabledValue
// return ValidationError.Field == "value" — matching the JSON body field
// name on setConfigRequest — rather than the URL path's config key. Clients
// use the Field value to bind the error back to the request form; using the
// key name broke that binding because "value" is what the body actually
// carries. The config key is still surfaced via the Message so operators
// can see which key failed.
func TestConfigValidatorFieldIsValueNotKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		validate    func() error
		wantKeyHint string
	}{
		{
			name: "data_directory_override non-absolute",
			validate: func() error {
				return api.ExportValidateDataDirectoryOverrideValue("relative/path")
			},
			wantKeyHint: string(config.AppConfigKeyDataDirectoryOverride),
		},
		{
			name: "data_directory_override not writable",
			validate: func() error {
				return api.ExportValidateDataDirectoryOverrideValue("/path/that/does/not/exist/anywhere/please")
			},
			wantKeyHint: string(config.AppConfigKeyDataDirectoryOverride),
		},
		{
			name: "calibre_enabled non-boolean",
			validate: func() error {
				return api.ExportValidateCalibreEnabledValue("maybe")
			},
			wantKeyHint: string(config.AppConfigKeyCalibreEnabled),
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.validate()
			if err == nil {
				t.Fatal("expected ValidationError, got nil")
			}
			var valErr *services.ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected *services.ValidationError, got %T: %v", err, err)
			}
			if valErr.Field != "value" {
				t.Errorf("ValidationError.Field = %q, want %q", valErr.Field, "value")
			}
			if !strings.Contains(valErr.Message, tc.wantKeyHint) {
				t.Errorf("ValidationError.Message = %q, want substring %q", valErr.Message, tc.wantKeyHint)
			}
		})
	}
}

// TestConfigPutDataDirectoryOverrideNeverLeaksAttemptedPath asserts that for
// every failure mode of data_directory_override, the HTTP response body does
// not contain the raw attempted path value. Since /api/config has no auth
// middleware, leaking path text into the error message aids server-side
// filesystem reconnaissance — the regression this test pins is that
// validateDataDirectoryOverrideValue routes the raw path into
// ValidationError.Detail (server-side log only) and never into Message (the
// only field handleError serializes to the client).
func TestConfigPutDataDirectoryOverrideNeverLeaksAttemptedPath(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	// Use recognisable sentinel substrings that would never appear in a
	// generic validation message. If any show up in the response body,
	// the validator leaked the raw path.
	filePath := filepath.Join(t.TempDir(), "this-sentinel-path-is-a-file")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	tests := []struct {
		name     string
		value    string
		leakBits []string
	}{
		{
			name:     "relative path",
			value:    "secret-relative-path-sentinel/sub",
			leakBits: []string{"secret-relative-path-sentinel"},
		},
		{
			name:     "non-existent absolute path",
			value:    "/this/secret/absolute/path/sentinel/does/not/exist",
			leakBits: []string{"/this/secret/absolute/path/sentinel"},
		},
		{
			name:     "file posing as directory",
			value:    filePath,
			leakBits: []string{filePath, "this-sentinel-path-is-a-file"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := fmt.Sprintf(`{"value":%q}`, tc.value)
			rec := doRequest(t, e, http.MethodPut, "/api/config/"+config.AppConfigKeyDataDirectoryOverride, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			responseBody := rec.Body.String()
			for _, leak := range tc.leakBits {
				if strings.Contains(responseBody, leak) {
					t.Fatalf("response body leaks attempted path substring %q; body=%s", leak, responseBody)
				}
			}

			// Positive check: response still names the config key so clients
			// know which setting failed.
			if !strings.Contains(responseBody, config.AppConfigKeyDataDirectoryOverride) {
				t.Fatalf("response body missing config key hint: %s", responseBody)
			}
		})
	}
}

func TestConfigPutUnknownKeyBypassesValidation(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	// Any value, including nonsensical-for-a-path or nonsensical-for-a-bool, must be accepted.
	rec := doRequest(t, e, http.MethodPut, "/api/config/arbitrary_unknown_key", `{"value":"anything goes -- //// weird"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := repo.Get(context.Background(), "arbitrary_unknown_key")
	if err != nil {
		t.Fatalf("Get returned unexpected error: %v", err)
	}
	if stored.Value != "anything goes -- //// weird" {
		t.Fatalf("stored value = %q, want unchanged pass-through", stored.Value)
	}
}
