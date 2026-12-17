package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func signWebhookPayload(message []byte, secret string, withPrefix bool) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(message)
	sig := hex.EncodeToString(mac.Sum(nil))
	if withPrefix {
		return "sha256=" + sig
	}
	return sig
}

func TestVerifyHMAC(t *testing.T) {
	t.Parallel()

	message := []byte(`{"title":"Dune"}`)
	secret := "top-secret"
	validPrefixed := signWebhookPayload(message, secret, true)
	validBare := signWebhookPayload(message, secret, false)

	tests := []struct {
		name       string
		signature  string
		secret     string
		wantOK     bool
		wantReason string
	}{
		{
			name:      "valid prefixed signature",
			signature: validPrefixed,
			secret:    secret,
			wantOK:    true,
		},
		{
			name:      "valid bare hex signature",
			signature: validBare,
			secret:    secret,
			wantOK:    true,
		},
		{
			name:       "invalid short hex length",
			signature:  "sha256=deadbeef",
			secret:     secret,
			wantReason: hmacFailureInvalidHexLength,
		},
		{
			name:       "invalid non hex digest",
			signature:  "sha256=gggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggg",
			secret:     secret,
			wantReason: hmacFailureInvalidHex,
		},
		{
			name:       "valid shape but wrong secret",
			signature:  validPrefixed,
			secret:     "wrong-secret",
			wantReason: hmacFailureMACMismatch,
		},
		{
			name:       "signature with whitespace",
			signature:  "  " + validPrefixed + "  ",
			secret:     secret,
			wantOK:     true,
			wantReason: "",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ok, reason := verifyHMAC(message, tc.signature, tc.secret)
			if ok != tc.wantOK {
				t.Fatalf("verifyHMAC() ok = %v, want %v (reason=%q)", ok, tc.wantOK, reason)
			}
			if reason != tc.wantReason {
				t.Fatalf("verifyHMAC() reason = %q, want %q", reason, tc.wantReason)
			}
		})
	}
}

func TestValidateHMACSignatureHeader(t *testing.T) {
	t.Parallel()

	validSignature := signWebhookPayload([]byte(`{"ok":true}`), "top-secret", true)

	tests := []struct {
		name       string
		signature  string
		wantOK     bool
		wantReason string
	}{
		{name: "valid prefixed", signature: validSignature, wantOK: true},
		{name: "valid bare hex", signature: strings.TrimPrefix(validSignature, "sha256="), wantOK: true},
		{name: "oversized header", signature: strings.Repeat("a", maxWebhookSignatureHeaderBytes+1), wantReason: hmacFailureHeaderTooLarge},
		{name: "invalid short", signature: "sha256=deadbeef", wantReason: hmacFailureInvalidHexLength},
		{name: "invalid non-hex", signature: "sha256=zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", wantReason: hmacFailureInvalidHex},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ok, reason := validateHMACSignatureHeader(tc.signature)
			if ok != tc.wantOK {
				t.Fatalf("validateHMACSignatureHeader() ok = %v, want %v (reason=%q)", ok, tc.wantOK, reason)
			}
			if reason != tc.wantReason {
				t.Fatalf("validateHMACSignatureHeader() reason = %q, want %q", reason, tc.wantReason)
			}
		})
	}
}

func TestReadWebhookBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		bodySize  int64
		wantError bool
	}{
		{name: "accepts body at max minus one byte", bodySize: maxWebhookBodyBytes - 1},
		{name: "accepts body at max size", bodySize: maxWebhookBodyBytes},
		{name: "rejects body above max size", bodySize: maxWebhookBodyBytes + 1, wantError: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			body := strings.Repeat("x", int(tc.bodySize))
			raw, err := readWebhookBody(strings.NewReader(body))
			if tc.wantError {
				if !errors.Is(err, errWebhookBodyTooLarge) {
					t.Fatalf("readWebhookBody() error = %v, want %v", err, errWebhookBodyTooLarge)
				}
				return
			}

			if err != nil {
				t.Fatalf("readWebhookBody() error = %v, want nil", err)
			}
			if int64(len(raw)) != tc.bodySize {
				t.Fatalf("readWebhookBody() size = %d, want %d", len(raw), tc.bodySize)
			}
		})
	}
}

func TestExtractWebhookConfigID(t *testing.T) {
	t.Parallel()

	t.Run("extracts configId", func(t *testing.T) {
		t.Parallel()

		configID, err := extractWebhookConfigID([]byte(`{"configId":42,"title":"Dune"}`))
		if err != nil {
			t.Fatalf("extractWebhookConfigID() error = %v, want nil", err)
		}
		if configID != 42 {
			t.Fatalf("extractWebhookConfigID() = %d, want 42", configID)
		}
	})

	t.Run("extracts first configId when duplicate keys are present", func(t *testing.T) {
		t.Parallel()

		configID, err := extractWebhookConfigID([]byte(`{"configId":42,"title":"Dune","configId":7}`))
		if err != nil {
			t.Fatalf("extractWebhookConfigID() error = %v, want nil", err)
		}
		if configID != 42 {
			t.Fatalf("extractWebhookConfigID() = %d, want 42", configID)
		}
	})

	t.Run("rejects malformed body", func(t *testing.T) {
		t.Parallel()

		_, err := extractWebhookConfigID(bytes.Repeat([]byte{'{'}, 1))
		if err == nil {
			t.Fatal("extractWebhookConfigID() error = nil, want non-nil")
		}
	})
}

func TestIsJSONContentType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contentType string
		want        bool
	}{
		{name: "exact json", contentType: "application/json", want: true},
		{name: "json with charset", contentType: "application/json; charset=utf-8", want: true},
		{name: "text plain", contentType: "text/plain", want: false},
		{name: "empty", contentType: "", want: false},
		{name: "invalid", contentType: "%%%", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isJSONContentType(tc.contentType); got != tc.want {
				t.Fatalf("isJSONContentType(%q) = %v, want %v", tc.contentType, got, tc.want)
			}
		})
	}
}
