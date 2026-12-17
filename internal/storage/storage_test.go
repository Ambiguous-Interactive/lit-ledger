package storage

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestValidateKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		key     string
		wantErr bool
	}{
		{name: "simple key", key: "book.epub"},
		{name: "nested key", key: "library/1/assets/book.epub"},
		{name: "dots inside a segment", key: "library/my.book.v2.epub"},
		{name: "leading dot filename", key: "library/.hidden"},
		{name: "double dot inside a segment", key: "library/a..b"},
		{name: "unicode segment", key: "library/日本語.epub"},
		{name: "space in segment", key: "library/my book.epub"},
		{name: "at the length limit", key: strings.Repeat("a", MaxKeyLength)},

		{name: "empty", key: "", wantErr: true},
		{name: "over the length limit", key: strings.Repeat("a", MaxKeyLength+1), wantErr: true},
		{name: "absolute", key: "/library/book.epub", wantErr: true},
		{name: "parent traversal", key: "../etc/passwd", wantErr: true},
		{name: "embedded parent traversal", key: "library/../../etc/passwd", wantErr: true},
		{name: "current directory segment", key: "library/./book.epub", wantErr: true},
		{name: "trailing slash", key: "library/", wantErr: true},
		{name: "double slash", key: "library//book.epub", wantErr: true},
		{name: "backslash separator", key: `library\book.epub`, wantErr: true},
		{name: "windows traversal", key: `..\..\windows`, wantErr: true},
		{name: "null byte", key: "library/book\x00.epub", wantErr: true},
		{name: "newline", key: "library/book\n.epub", wantErr: true},
		{name: "delete control character", key: "library/book\x7f.epub", wantErr: true},
		{name: "invalid utf-8", key: "library/\xff.epub", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateKey(tc.key)
			if tc.wantErr && err == nil {
				t.Fatalf("ValidateKey(%q) = nil, want an error", tc.key)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateKey(%q) = %v, want nil", tc.key, err)
			}
		})
	}
}

func TestInvalidKeyWrapsErrInvalidKey(t *testing.T) {
	t.Parallel()

	err := invalidKey(errors.New("because"))
	if !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("invalidKey() = %v, want it to match ErrInvalidKey", err)
	}
	if !strings.Contains(err.Error(), "because") {
		t.Fatalf("invalidKey() = %v, want it to retain the underlying reason", err)
	}
}

// LocalProvider must not accidentally grow capabilities it cannot honour:
// declaring MultipartProvider without a real backend would let a caller start
// an upload it can never complete.
func TestLocalProviderDoesNotClaimOptionalCapabilities(t *testing.T) {
	t.Parallel()

	var provider Provider = &LocalProvider{}
	if _, ok := provider.(MultipartProvider); ok {
		t.Error("LocalProvider implements MultipartProvider; it has no multipart backend")
	}
	if _, ok := provider.(PresignProvider); ok {
		t.Error("LocalProvider implements PresignProvider; it cannot mint signed URLs")
	}
}

// Config is operator-facing application configuration. The S3 backend takes
// credentials from the AWS SDK default chain — environment, shared config, or
// the instance/task role — so a deployment hands the runtime a role instead of
// baking long-lived keys into app config. If a credential field ever shows up
// here, the deployment story regresses from "assume a role" to "store a
// secret in the environment contract", so this test fails first.
func TestConfigCarriesNoCredentials(t *testing.T) {
	t.Parallel()

	configType := reflect.TypeFor[Config]()
	banned := []string{"accesskey", "secret", "credential", "token", "apikey"}
	for field := range configType.Fields() {
		name := strings.ToLower(field.Name)
		for _, fragment := range banned {
			if strings.Contains(name, fragment) {
				t.Errorf("Config.%s looks like a credential field; credentials come from the AWS SDK default chain, not app config", field.Name)
			}
		}
	}
}
