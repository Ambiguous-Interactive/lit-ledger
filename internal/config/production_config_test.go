package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clearProductionEnv isolates the durable-storage surfaces the production
// guard inspects and unsets every selector the guard reads, so a test
// inherits nothing from the developer's shell.
func clearProductionEnv(t *testing.T) {
	t.Helper()
	isolateDataEnv(t)
	for _, key := range []string{
		"DEPLOYMENT_ENV", "DB_DIALECT", "DATABASE_URL", "PGOPTIONS",
		"STORAGE_PROVIDER", "STORAGE_LOCAL_ROOT", "STORAGE_S3_BUCKET",
		"STORAGE_S3_REGION", "STORAGE_PRODUCTION", "STORAGE_ALLOW_LOCAL_IN_PRODUCTION",
	} {
		t.Setenv(key, "")
	}
}

// setProductionPostgres configures the database half of a valid production
// environment so a table case only has to vary the storage half.
func setProductionPostgres(t *testing.T) {
	t.Helper()
	t.Setenv("DEPLOYMENT_ENV", "production")
	t.Setenv("DB_DIALECT", "postgres")
	t.Setenv("DATABASE_URL", "postgres://lit_ledger:secret@db.internal:5432/lit_ledger?sslmode=require")
}

func TestLoadProductionDurabilityGuard(t *testing.T) {
	// The cases mutate process environment via t.Setenv, so the table runs
	// serially.
	cases := []struct {
		name      string
		configure func(t *testing.T)
		wantErr   []string // substrings the error must carry; empty means Load must succeed
		wantProd  bool     // cfg.Production when Load succeeds
		wantStgPr bool     // cfg.Storage.Production when Load succeeds
	}{
		{
			name: "production on the SQLite dialect refuses to boot",
			configure: func(t *testing.T) {
				t.Setenv("DEPLOYMENT_ENV", "production")
				t.Setenv("STORAGE_PROVIDER", "s3")
				t.Setenv("STORAGE_S3_BUCKET", "lit-ledger-library")
				t.Setenv("STORAGE_S3_REGION", "us-west-1")
			},
			wantErr: []string{"DEPLOYMENT_ENV", "DB_DIALECT", "postgres"},
		},
		{
			name: "production with the default local provider refuses to boot",
			configure: func(t *testing.T) {
				// No STORAGE_PROVIDER: the default local provider must be
				// refused in production even though STORAGE_PRODUCTION was
				// never set — the deployment mode, not the storage
				// variable, drives the guard.
				setProductionPostgres(t)
			},
			wantErr: []string{"s3", "STORAGE_ALLOW_LOCAL_IN_PRODUCTION"},
		},
		{
			name: "production with s3 storage boots with both guards armed",
			configure: func(t *testing.T) {
				setProductionPostgres(t)
				t.Setenv("STORAGE_PROVIDER", "s3")
				t.Setenv("STORAGE_S3_BUCKET", "lit-ledger-library")
				t.Setenv("STORAGE_S3_REGION", "us-west-1")
			},
			wantProd:  true,
			wantStgPr: true,
		},
		{
			name: "the explicit durable-disk escape hatch boots production on local storage",
			configure: func(t *testing.T) {
				setProductionPostgres(t)
				t.Setenv("STORAGE_PROVIDER", "local")
				t.Setenv("STORAGE_ALLOW_LOCAL_IN_PRODUCTION", "true")
			},
			wantProd:  true,
			wantStgPr: true,
		},
		{
			name: "an unknown deployment mode is a configuration error",
			configure: func(t *testing.T) {
				t.Setenv("DEPLOYMENT_ENV", "staging")
			},
			wantErr: []string{"DEPLOYMENT_ENV", "development", "production"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearProductionEnv(t)
			tc.configure(t)

			cfg, err := Load()
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatalf("Load() succeeded, want a boot refusal mentioning %v", tc.wantErr)
				}
				for _, want := range tc.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("Load() error %q does not mention %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() returned error: %v", err)
			}
			if cfg.Production != tc.wantProd {
				t.Errorf("cfg.Production = %v, want %v", cfg.Production, tc.wantProd)
			}
			if cfg.Storage.Production != tc.wantStgPr {
				t.Errorf("cfg.Storage.Production = %v, want %v", cfg.Storage.Production, tc.wantStgPr)
			}
		})
	}
}

func TestLoadDevelopmentKeepsLocalSQLiteDefaults(t *testing.T) {
	clearProductionEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() with no deployment mode returned error: %v", err)
	}
	if cfg.Production {
		t.Error("cfg.Production = true without DEPLOYMENT_ENV=production, want false")
	}
	if cfg.DBDialect != DBDialectSQLite {
		t.Errorf("DBDialect = %q, want the SQLite default for development", cfg.DBDialect)
	}
	if cfg.Storage.Production {
		t.Error("cfg.Storage.Production = true in development, want false")
	}
}

func TestLoadProductionDataDirStillValidated(t *testing.T) {
	clearProductionEnv(t)
	setProductionPostgres(t)
	t.Setenv("STORAGE_PROVIDER", "s3")
	t.Setenv("STORAGE_S3_BUCKET", "lit-ledger-library")
	t.Setenv("STORAGE_S3_REGION", "us-west-1")

	base := t.TempDir()
	blocked := filepath.Join(base, "occupied")
	// A regular file occupies the DATA_DIR path so the directory validation
	// cannot create it. DATA_DIR validation is unchanged by production mode:
	// the mode guards durable placement, not writability.
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatalf("creating the blocking file: %v", err)
	}
	t.Setenv("DATA_DIR", blocked)

	if _, err := Load(); err == nil {
		t.Fatal("Load() with an occupied DATA_DIR in production succeeded, want the directory error")
	}
}
