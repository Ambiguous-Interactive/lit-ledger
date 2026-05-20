package services

import (
	"errors"
	"testing"
)

func TestValidateOIDCProviderIdentity_NormalizesEmail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		in           OIDCProviderIdentity
		wantEmail    string
		wantErr      error
		wantNoValErr bool
	}{
		{
			name: "lowercases email",
			in: OIDCProviderIdentity{
				Issuer:  "https://issuer.test",
				Subject: "sub",
				Nonce:   "n",
				Email:   "User@Example.TEST",
			},
			wantEmail: "user@example.test",
		},
		{
			name: "trims surrounding whitespace",
			in: OIDCProviderIdentity{
				Issuer:  "https://issuer.test",
				Subject: "sub",
				Nonce:   "n",
				Email:   "  user@example.test  ",
			},
			wantEmail: "user@example.test",
		},
		{
			name: "empty email passes through unchanged",
			in: OIDCProviderIdentity{
				Issuer:  "https://issuer.test",
				Subject: "sub",
				Nonce:   "n",
				Email:   "",
			},
			wantEmail: "",
		},
		{
			name: "invalid provider email returns unauthenticated",
			in: OIDCProviderIdentity{
				Issuer:  "https://issuer.test",
				Subject: "sub",
				Nonce:   "n",
				Email:   "not-an-email",
			},
			wantErr:      ErrUnauthenticated,
			wantNoValErr: true,
		},
		{
			name: "missing issuer returns ErrUnauthenticated",
			in: OIDCProviderIdentity{
				Subject: "sub",
				Nonce:   "n",
			},
			wantErr: ErrUnauthenticated,
		},
		{
			name: "missing subject returns ErrUnauthenticated",
			in: OIDCProviderIdentity{
				Issuer: "https://issuer.test",
				Nonce:  "n",
			},
			wantErr: ErrUnauthenticated,
		},
		{
			name: "missing nonce returns ErrUnauthenticated",
			in: OIDCProviderIdentity{
				Issuer:  "https://issuer.test",
				Subject: "sub",
			},
			wantErr: ErrUnauthenticated,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := validateOIDCProviderIdentity(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				if tc.wantNoValErr {
					var verr *ValidationError
					if errors.As(err, &verr) {
						t.Fatalf("error = %v, must not be *ValidationError", err)
					}
				}
				if got != (OIDCProviderIdentity{}) {
					t.Fatalf("identity = %+v, want zero value on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Email != tc.wantEmail {
				t.Fatalf("Email = %q, want %q", got.Email, tc.wantEmail)
			}
			if got.Issuer != tc.in.Issuer || got.Subject != tc.in.Subject || got.Nonce != tc.in.Nonce {
				t.Fatalf("non-email fields mutated: got %+v, want issuer/subject/nonce preserved", got)
			}
		})
	}
}
