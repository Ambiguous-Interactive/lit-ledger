package storage

import (
	"strings"
	"testing"
	"time"
)

func validS3Config() Config {
	return Config{
		Kind:       KindS3,
		Bucket:     "lit-ledger-media",
		Region:     "us-west-1",
		PresignTTL: DefaultPresignTTL,
	}
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		config   Config
		wantErr  bool
		contains string
	}{
		{
			name:   "local in development",
			config: Config{Kind: KindLocal, LocalRoot: "data/media"},
		},
		{
			name:   "s3 in production",
			config: Config{Kind: KindS3, Bucket: "b", Region: "us-west-1", PresignTTL: DefaultPresignTTL, Production: true},
		},
		{
			name:   "s3 with a prefix and KMS key",
			config: Config{Kind: KindS3, Bucket: "b", Region: "us-west-1", Prefix: "media/library", KMSKeyID: "alias/lit", PresignTTL: time.Minute},
		},
		{
			name:   "local in production behind the explicit escape hatch",
			config: Config{Kind: KindLocal, LocalRoot: "/srv/media", Production: true, AllowLocalInProduction: true},
		},

		{
			name:     "local in production is refused by default",
			config:   Config{Kind: KindLocal, LocalRoot: "/srv/media", Production: true},
			wantErr:  true,
			contains: "not durable",
		},
		{
			name:     "local without a root",
			config:   Config{Kind: KindLocal},
			wantErr:  true,
			contains: "root directory",
		},
		{
			name:     "local with a whitespace-only root",
			config:   Config{Kind: KindLocal, LocalRoot: "   "},
			wantErr:  true,
			contains: "root directory",
		},
		{
			name:     "unset kind",
			config:   Config{},
			wantErr:  true,
			contains: "kind must be set",
		},
		{
			name:     "unknown kind",
			config:   Config{Kind: "gcs"},
			wantErr:  true,
			contains: "unknown kind",
		},
		{
			name:     "s3 without a bucket",
			config:   Config{Kind: KindS3, Region: "us-west-1", PresignTTL: DefaultPresignTTL},
			wantErr:  true,
			contains: "bucket",
		},
		{
			name:     "s3 without a region",
			config:   Config{Kind: KindS3, Bucket: "b", PresignTTL: DefaultPresignTTL},
			wantErr:  true,
			contains: "region",
		},
		{
			name:     "s3 with a zero presign TTL",
			config:   Config{Kind: KindS3, Bucket: "b", Region: "us-west-1"},
			wantErr:  true,
			contains: "presign TTL must be positive",
		},
		{
			name:     "s3 with a negative presign TTL",
			config:   Config{Kind: KindS3, Bucket: "b", Region: "us-west-1", PresignTTL: -time.Second},
			wantErr:  true,
			contains: "presign TTL must be positive",
		},
		{
			name:     "s3 with a presign TTL past the signing ceiling",
			config:   Config{Kind: KindS3, Bucket: "b", Region: "us-west-1", PresignTTL: maxPresignTTL + time.Second},
			wantErr:  true,
			contains: "must not exceed",
		},
		{
			name:     "s3 with a traversal prefix",
			config:   Config{Kind: KindS3, Bucket: "b", Region: "us-west-1", Prefix: "../escape", PresignTTL: DefaultPresignTTL},
			wantErr:  true,
			contains: "invalid key prefix",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.config.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Validate() = nil, want an error")
				}
				if tc.contains != "" && !strings.Contains(err.Error(), tc.contains) {
					t.Fatalf("Validate() = %v, want it to mention %q", err, tc.contains)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

// The escape hatch must be opt-in per deployment, not something a stray
// production flag can satisfy on its own.
func TestConfigProductionLocalRequiresBothSignals(t *testing.T) {
	t.Parallel()

	base := Config{Kind: KindLocal, LocalRoot: "/srv/media"}

	allowedOutsideProduction := base
	allowedOutsideProduction.AllowLocalInProduction = true
	if err := allowedOutsideProduction.Validate(); err != nil {
		t.Errorf("the escape hatch outside production = %v, want nil", err)
	}

	production := base
	production.Production = true
	if err := production.Validate(); err == nil {
		t.Error("production local storage without the escape hatch = nil, want an error")
	}
}

// The production rule guards durability, not the backend name: an S3 config
// must stay valid in production without any escape hatch.
func TestConfigS3IsUnaffectedByTheLocalEscapeHatch(t *testing.T) {
	t.Parallel()

	config := validS3Config()
	config.Production = true
	if err := config.Validate(); err != nil {
		t.Fatalf("production s3 Validate() = %v, want nil", err)
	}
}

func TestNormalizePrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{in: "", want: ""},
		{in: "media", want: "media"},
		{in: "/media", want: "media"},
		{in: "media/", want: "media"},
		{in: "/media/library/", want: "media/library"},
		{in: "  /media/  ", want: "media"},
		{in: "///", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := NormalizePrefix(tc.in); got != tc.want {
				t.Fatalf("NormalizePrefix(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestScopeKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		prefix string
		key    string
		want   string
	}{
		{name: "no prefix", prefix: "", key: "a/b.epub", want: "a/b.epub"},
		{name: "plain prefix", prefix: "media", key: "a/b.epub", want: "media/a/b.epub"},
		{name: "slashy prefix", prefix: "/media/", key: "a/b.epub", want: "media/a/b.epub"},
		{name: "slash-only prefix", prefix: "///", key: "a/b.epub", want: "a/b.epub"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ScopeKey(tc.prefix, tc.key)
			if got != tc.want {
				t.Fatalf("ScopeKey(%q, %q) = %q, want %q", tc.prefix, tc.key, got, tc.want)
			}
			// A scoped key must remain a legal storage key, or the prefix
			// would push otherwise-valid uploads into a rejected shape.
			if err := ValidateKey(got); err != nil {
				t.Fatalf("ValidateKey(ScopeKey(...)) = %v, want nil", err)
			}
		})
	}
}

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("local", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		provider, err := New(Config{Kind: KindLocal, LocalRoot: root})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		local, ok := provider.(*LocalProvider)
		if !ok {
			t.Fatalf("New() returned %T, want *LocalProvider", provider)
		}
		t.Cleanup(func() {
			if err := local.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		if local.Root() == "" {
			t.Error("New() returned a provider with no root")
		}
	})

	t.Run("s3", func(t *testing.T) {
		t.Parallel()
		provider, err := New(validS3Config())
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if _, ok := provider.(*S3Provider); !ok {
			t.Fatalf("New() returned %T, want *S3Provider", provider)
		}
		// Construction resolves no credentials and touches no network; the
		// default chain is consulted when an operation signs.
	})

	t.Run("s3 claims multipart and presign capabilities", func(t *testing.T) {
		t.Parallel()
		provider, err := New(validS3Config())
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if _, ok := provider.(MultipartProvider); !ok {
			t.Error("S3Provider does not implement MultipartProvider; large uploads need it")
		}
		if _, ok := provider.(PresignProvider); !ok {
			t.Error("S3Provider does not implement PresignProvider; large transfers bypass the server data path through it")
		}
	})

	t.Run("invalid configuration is rejected before construction", func(t *testing.T) {
		t.Parallel()
		provider, err := New(Config{Kind: KindLocal, LocalRoot: "/srv/media", Production: true})
		if err == nil {
			t.Fatal("New() with production local storage succeeded")
		}
		if provider != nil {
			t.Fatal("New() returned a provider alongside an error")
		}
	})
}
