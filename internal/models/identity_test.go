package models

import (
	"strings"
	"testing"
)

func TestNormalizeLibraryIDForRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   int64
		want int64
	}{
		{name: "legacy zero maps to default", id: 0, want: DefaultLibraryID},
		{name: "positive id preserved", id: 42, want: 42},
		{name: "negative id preserved for caller validation", id: -1, want: -1},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := NormalizeLibraryIDForRead(tt.id); got != tt.want {
				t.Fatalf("NormalizeLibraryIDForRead(%d) = %d, want %d", tt.id, got, tt.want)
			}
		})
	}
}

func TestIdentityTokenHashCanonicalFormat(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		hash        func(string) (string, error)
		canonical   func(string) bool
		prefix      string
		hashLength  int
		hexLength   int
		emptyErr    string
		invalidHash string
	}{
		{
			name:        "session",
			hash:        HashSessionToken,
			canonical:   IsCanonicalSessionTokenHash,
			prefix:      SessionTokenHashPrefix,
			hashLength:  SessionTokenHashLength,
			hexLength:   SessionTokenHashHexLength,
			emptyErr:    "session token is empty",
			invalidHash: SessionTokenHashPrefix + strings.Repeat("a", SessionTokenHashHexLength-1) + "g",
		},
		{
			name:        "invitation",
			hash:        HashInvitationToken,
			canonical:   IsCanonicalInvitationTokenHash,
			prefix:      InvitationTokenHashPrefix,
			hashLength:  InvitationTokenHashLength,
			hexLength:   InvitationTokenHashHexLength,
			emptyErr:    "invitation token is empty",
			invalidHash: InvitationTokenHashPrefix + strings.Repeat("a", InvitationTokenHashHexLength-1) + "g",
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tokenHash, err := tc.hash("raw-" + tc.name + "-token")
			if err != nil {
				t.Fatalf("hash returned error: %v", err)
			}
			if !strings.HasPrefix(tokenHash, tc.prefix) {
				t.Fatalf("hash = %q, want prefix %q", tokenHash, tc.prefix)
			}
			if len(tokenHash) != tc.hashLength {
				t.Fatalf("hash length = %d, want %d", len(tokenHash), tc.hashLength)
			}
			if len(strings.TrimPrefix(tokenHash, tc.prefix)) != tc.hexLength {
				t.Fatalf("hash hex length = %d, want %d", len(strings.TrimPrefix(tokenHash, tc.prefix)), tc.hexLength)
			}
			if !tc.canonical(tokenHash) {
				t.Fatalf("canonical(%q) = false, want true", tokenHash)
			}

			if _, err := tc.hash(""); err == nil || err.Error() != tc.emptyErr {
				t.Fatalf("hash(empty) error = %v, want %q", err, tc.emptyErr)
			}
			for _, invalid := range []string{
				"",
				tc.prefix + strings.Repeat("a", tc.hexLength-1),
				strings.ToUpper(tc.prefix + strings.Repeat("a", tc.hexLength)),
				"md5:" + strings.Repeat("a", tc.hexLength),
				tc.invalidHash,
			} {
				if tc.canonical(invalid) {
					t.Fatalf("canonical(%q) = true, want false", invalid)
				}
			}
		})
	}
}
