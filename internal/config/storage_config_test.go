package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

// isolateDataEnv points DATA_DIR and DB_PATH at throwaway directories. DB_PATH
// matters as much as DATA_DIR here: its default is the RELATIVE path
// "data/lit-ledger.db", and Load creates that directory, so a test that only
// overrides DATA_DIR still leaves an internal/config/data/ directory behind in
// the source tree.
func isolateDataEnv(t *testing.T) string {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "lit-ledger.db"))
	return dataDir
}

// clearStorageEnv unsets every STORAGE_* variable so a test sets only what it
// is exercising and inherits nothing from the developer's shell or a sibling
// test's t.Setenv.
func clearStorageEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"STORAGE_PROVIDER",
		"STORAGE_LOCAL_ROOT",
		"STORAGE_CLAMD_SOCKET",
		"STORAGE_S3_BUCKET",
		"STORAGE_S3_REGION",
		"STORAGE_S3_PREFIX",
		"STORAGE_S3_ENDPOINT",
		"STORAGE_S3_KMS_KEY_ID",
		"STORAGE_PRESIGN_TTL",
		"STORAGE_PRODUCTION",
		"STORAGE_ALLOW_LOCAL_IN_PRODUCTION",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadStorageDefaults(t *testing.T) {
	dataDir := isolateDataEnv(t)
	clearStorageEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Storage.Kind != storage.KindLocal {
		t.Errorf("Storage.Kind = %q, want %q", cfg.Storage.Kind, storage.KindLocal)
	}
	if want := filepath.Join(dataDir, "media"); cfg.Storage.LocalRoot != want {
		t.Errorf("Storage.LocalRoot = %q, want %q", cfg.Storage.LocalRoot, want)
	}
	if cfg.Storage.PresignTTL != storage.DefaultPresignTTL {
		t.Errorf("Storage.PresignTTL = %s, want %s", cfg.Storage.PresignTTL, storage.DefaultPresignTTL)
	}
	if cfg.Storage.Production {
		t.Error("Storage.Production = true, want false by default")
	}
	if cfg.Storage.AllowLocalInProduction {
		t.Error("Storage.AllowLocalInProduction = true, want false by default")
	}
}

func TestLoadStorageEnvironmentContract(t *testing.T) {
	tests := []struct {
		name   string
		env    map[string]string
		verify func(t *testing.T, cfg *Config)
	}{
		{
			name: "private ClamAV socket",
			env:  map[string]string{"STORAGE_CLAMD_SOCKET": filepath.Join(t.TempDir(), "clamd.sock")},
			verify: func(t *testing.T, cfg *Config) {
				if !filepath.IsAbs(cfg.Storage.ClamdSocket) || filepath.Base(cfg.Storage.ClamdSocket) != "clamd.sock" {
					t.Errorf("Storage.ClamdSocket = %q, want configured absolute socket", cfg.Storage.ClamdSocket)
				}
			},
		},
		{
			name: "explicit local root",
			env:  map[string]string{"STORAGE_LOCAL_ROOT": "/srv/lit-ledger/media"},
			verify: func(t *testing.T, cfg *Config) {
				if cfg.Storage.LocalRoot != "/srv/lit-ledger/media" {
					t.Errorf("Storage.LocalRoot = %q, want the configured root", cfg.Storage.LocalRoot)
				}
			},
		},
		{
			name: "s3 provider",
			env: map[string]string{
				"STORAGE_PROVIDER":      "s3",
				"STORAGE_S3_BUCKET":     "lit-ledger-media",
				"STORAGE_S3_REGION":     "us-west-1",
				"STORAGE_S3_PREFIX":     "/media/library/",
				"STORAGE_S3_ENDPOINT":   "http://127.0.0.1:9000",
				"STORAGE_S3_KMS_KEY_ID": "alias/lit-ledger",
				"STORAGE_PRESIGN_TTL":   "45s",
			},
			verify: func(t *testing.T, cfg *Config) {
				if cfg.Storage.Kind != storage.KindS3 {
					t.Errorf("Storage.Kind = %q, want %q", cfg.Storage.Kind, storage.KindS3)
				}
				if cfg.Storage.Bucket != "lit-ledger-media" {
					t.Errorf("Storage.Bucket = %q", cfg.Storage.Bucket)
				}
				if cfg.Storage.Region != "us-west-1" {
					t.Errorf("Storage.Region = %q", cfg.Storage.Region)
				}
				if cfg.Storage.Prefix != "media/library" {
					t.Errorf("Storage.Prefix = %q, want the slash-trimmed prefix", cfg.Storage.Prefix)
				}
				if cfg.Storage.Endpoint != "http://127.0.0.1:9000" {
					t.Errorf("Storage.Endpoint = %q", cfg.Storage.Endpoint)
				}
				if cfg.Storage.KMSKeyID != "alias/lit-ledger" {
					t.Errorf("Storage.KMSKeyID = %q", cfg.Storage.KMSKeyID)
				}
				if cfg.Storage.PresignTTL != 45*time.Second {
					t.Errorf("Storage.PresignTTL = %s, want 45s", cfg.Storage.PresignTTL)
				}
			},
		},
		{
			name: "provider name is case-insensitive",
			env:  map[string]string{"STORAGE_PROVIDER": "LOCAL"},
			verify: func(t *testing.T, cfg *Config) {
				if cfg.Storage.Kind != storage.KindLocal {
					t.Errorf("Storage.Kind = %q, want %q", cfg.Storage.Kind, storage.KindLocal)
				}
			},
		},
		{
			name: "production local behind the escape hatch",
			env: map[string]string{
				"STORAGE_PRODUCTION":                "true",
				"STORAGE_ALLOW_LOCAL_IN_PRODUCTION": "true",
			},
			verify: func(t *testing.T, cfg *Config) {
				if !cfg.Storage.Production || !cfg.Storage.AllowLocalInProduction {
					t.Errorf("Storage production flags = %+v, want both true", cfg.Storage)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateDataEnv(t)
			clearStorageEnv(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			tc.verify(t, cfg)
		})
	}
}

func TestLoadStorageRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		contains string
	}{
		{
			name:     "relative ClamAV socket",
			env:      map[string]string{"STORAGE_CLAMD_SOCKET": "clamd.sock"},
			contains: "STORAGE_CLAMD_SOCKET",
		},
		{
			name: "ClamAV socket with S3 storage",
			env: map[string]string{
				"STORAGE_PROVIDER":     "s3",
				"STORAGE_CLAMD_SOCKET": filepath.Join(t.TempDir(), "clamd.sock"),
				"STORAGE_S3_BUCKET":    "media-test",
				"STORAGE_S3_REGION":    "us-west-1",
			},
			contains: "STORAGE_CLAMD_SOCKET",
		},
		{
			name:     "unknown provider",
			env:      map[string]string{"STORAGE_PROVIDER": "gcs"},
			contains: "unknown kind",
		},
		{
			name:     "s3 without a bucket",
			env:      map[string]string{"STORAGE_PROVIDER": "s3", "STORAGE_S3_REGION": "us-west-1"},
			contains: "bucket",
		},
		{
			name:     "s3 without a region",
			env:      map[string]string{"STORAGE_PROVIDER": "s3", "STORAGE_S3_BUCKET": "b"},
			contains: "region",
		},
		{
			name:     "unparseable presign TTL",
			env:      map[string]string{"STORAGE_PRESIGN_TTL": "forever"},
			contains: "STORAGE_PRESIGN_TTL",
		},
		{
			name:     "unparseable production flag",
			env:      map[string]string{"STORAGE_PRODUCTION": "yes-please"},
			contains: "STORAGE_PRODUCTION",
		},
		{
			name:     "unparseable escape hatch flag",
			env:      map[string]string{"STORAGE_ALLOW_LOCAL_IN_PRODUCTION": "maybe"},
			contains: "STORAGE_ALLOW_LOCAL_IN_PRODUCTION",
		},
		{
			// The load-bearing rule: the managed AWS runtime is disposable, so
			// local media there is silent data loss on every replacement.
			name:     "production local storage without the escape hatch",
			env:      map[string]string{"STORAGE_PRODUCTION": "true"},
			contains: "not durable",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateDataEnv(t)
			clearStorageEnv(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}

			cfg, err := Load()
			if err == nil {
				t.Fatalf("Load() = %+v, want an error", cfg.Storage)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("Load() error = %v, want it to mention %q", err, tc.contains)
			}
		})
	}
}

// A data-directory override must carry the derived media root with it. Leaving
// it behind splits library files away from the active data directory — new
// uploads land beside the old database — which is silent and only shows up as
// missing files later.
func TestApplyDataDirOverrideMovesDerivedStorageRoot(t *testing.T) {
	t.Parallel()

	previous := filepath.Join(string(filepath.Separator), "srv", "old-data")
	override := filepath.Join(string(filepath.Separator), "srv", "new-data")

	tests := []struct {
		name      string
		localRoot string
		want      string
	}{
		{
			name:      "derived default follows the override",
			localRoot: filepath.Join(previous, "media"),
			want:      filepath.Join(override, "media"),
		},
		{
			name:      "nested sub-path is preserved, not rebuilt from the base name",
			localRoot: filepath.Join(previous, "nested", "media"),
			want:      filepath.Join(override, "nested", "media"),
		},
		{
			name:      "a root equal to the data directory follows it",
			localRoot: previous,
			want:      override,
		},
		{
			name:      "an explicitly externalised root is preserved",
			localRoot: filepath.Join(string(filepath.Separator), "mnt", "media"),
			want:      filepath.Join(string(filepath.Separator), "mnt", "media"),
		},
		{
			name:      "an unset root stays unset",
			localRoot: "",
			want:      "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := reanchorStorageRoot(tc.localRoot, previous, override)
			if err != nil {
				t.Fatalf("reanchorStorageRoot() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("reanchorStorageRoot(%q) = %q, want %q", tc.localRoot, got, tc.want)
			}
		})
	}
}

// End-to-end through the exported entrypoint, so the wiring is covered and not
// just the helper.
func TestApplyDataDirOverrideRewritesStorageRootEndToEnd(t *testing.T) {
	t.Parallel()

	previous := t.TempDir()
	override := t.TempDir()

	cfg := &Config{
		DataDir: previous,
		DBPath:  filepath.Join(previous, "lit-ledger.db"),
		Storage: storage.Config{
			Kind:      storage.KindLocal,
			LocalRoot: filepath.Join(previous, "media"),
		},
	}
	if err := ApplyDataDirOverride(cfg, override); err != nil {
		t.Fatalf("ApplyDataDirOverride() error = %v", err)
	}

	if want := filepath.Join(override, "media"); cfg.Storage.LocalRoot != want {
		t.Errorf("Storage.LocalRoot = %q, want %q", cfg.Storage.LocalRoot, want)
	}
	if cfg.DataDir != override {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, override)
	}
	if want := filepath.Join(override, "lit-ledger.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
}

// Containment (case-folding on Windows/macOS) and suffix extraction must agree.
// When they disagree, a root differing only by case passes containment and then
// produces a "..'-prefixed suffix that rejoins to the OLD location — silently
// defeating the re-anchor the override exists to perform.
func TestReanchorStorageRootHandlesCaseFolding(t *testing.T) {
	t.Parallel()

	previous := filepath.Join(string(filepath.Separator), "srv", "data")
	caseDiffering := filepath.Join(string(filepath.Separator), "srv", "Data", "media")
	override := filepath.Join(string(filepath.Separator), "srv", "new")

	got, err := reanchorStorageRoot(caseDiffering, previous, override)
	if err != nil {
		t.Fatalf("reanchorStorageRoot() error = %v", err)
	}

	if pathutil.HasPathPrefix(caseDiffering, previous) {
		// Case-insensitive filesystem (Windows, macOS): the root IS contained,
		// so it must re-anchor under the override.
		want := filepath.Join(override, "media")
		if got != want {
			t.Fatalf("reanchorStorageRoot() = %q, want %q", got, want)
		}
		return
	}

	// Case-sensitive filesystem (Linux): not contained, so it is preserved.
	if got != caseDiffering {
		t.Fatalf("reanchorStorageRoot() = %q, want it preserved as %q", got, caseDiffering)
	}
}

// Whatever the platform, the result must never land outside the override.
func TestReanchorStorageRootNeverEscapesTheOverride(t *testing.T) {
	t.Parallel()

	previous := filepath.Join(string(filepath.Separator), "srv", "data")
	override := filepath.Join(string(filepath.Separator), "srv", "new")

	roots := []string{
		filepath.Join(previous, "media"),
		filepath.Join(previous, "nested", "media"),
		filepath.Join(string(filepath.Separator), "srv", "Data", "media"),
		filepath.Join(string(filepath.Separator), "srv", "DATA", "deep", "media"),
		previous,
	}

	for _, root := range roots {
		t.Run(root, func(t *testing.T) {
			t.Parallel()
			got, err := reanchorStorageRoot(root, previous, override)
			if err != nil {
				t.Fatalf("reanchorStorageRoot() error = %v", err)
			}
			// Either preserved verbatim (not contained) or nested under the
			// override — never a third thing, and never back under `previous`.
			if got == root {
				return
			}
			if !pathutil.HasPathPrefix(got, override) {
				t.Fatalf("reanchorStorageRoot(%q) = %q, which is outside %q", root, got, override)
			}
		})
	}
}

func TestPathSegments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
		want []string
	}{
		{name: "root", path: string(filepath.Separator), want: nil},
		{name: "single segment", path: filepath.Join(string(filepath.Separator), "srv"), want: []string{"srv"}},
		{
			name: "nested",
			path: filepath.Join(string(filepath.Separator), "srv", "data", "media"),
			want: []string{"srv", "data", "media"},
		},
		{
			name: "trailing separator is ignored",
			path: filepath.Join(string(filepath.Separator), "srv", "data") + string(filepath.Separator),
			want: []string{"srv", "data"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := pathSegments(tc.path)
			if len(got) != len(tc.want) {
				t.Fatalf("pathSegments(%q) = %v, want %v", tc.path, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("pathSegments(%q) = %v, want %v", tc.path, got, tc.want)
				}
			}
		})
	}
}
