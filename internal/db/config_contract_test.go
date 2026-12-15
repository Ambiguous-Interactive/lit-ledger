package db

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	configContractSlug      = "config"
	configContractKeyPrefix = "contract.config."
)

func TestConfigRepositoryContract(t *testing.T) {
	runRepositoryContract(t, configContractSlug, func(t *testing.T, database *DB) {
		cleanConfigContractTables(t, database)
		runConfigRepositoryContract(t, database)
	})
}

func cleanConfigContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, configContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM app_config WHERE key LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract key pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, configContractKeyPrefix+"%"); err != nil {
		t.Fatalf("cleaning config contract table with %q: %v", query, err)
	}
}

func runConfigRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewConfigRepository(database)

	assertConfigNotFound(t, repo, configContractKeyPrefix+"missing")

	setKey := configContractKeyPrefix + "set"
	if err := repo.Set(ctx, setKey, "first"); err != nil {
		t.Fatalf("Set(insert) returned error: %v", err)
	}
	assertConfigValue(t, repo, setKey, "first")

	if err := repo.Set(ctx, setKey, "second"); err != nil {
		t.Fatalf("Set(update) returned error: %v", err)
	}
	assertConfigValue(t, repo, setKey, "second")

	if err := repo.SetMany(ctx, map[string]string{}); err != nil {
		t.Fatalf("SetMany(empty) returned error: %v", err)
	}
	assertConfigValue(t, repo, setKey, "second")

	entries := map[string]string{
		configContractKeyPrefix + "gamma": "gamma-1",
		configContractKeyPrefix + "alpha": "alpha-1",
		configContractKeyPrefix + "beta":  "beta-1",
	}
	if err := repo.SetMany(ctx, entries); err != nil {
		t.Fatalf("SetMany(insert) returned error: %v", err)
	}
	if err := repo.SetMany(ctx, map[string]string{
		configContractKeyPrefix + "beta":  "beta-2",
		configContractKeyPrefix + "delta": "delta-1",
		configContractKeyPrefix + "alpha": "alpha-2",
	}); err != nil {
		t.Fatalf("SetMany(upsert) returned error: %v", err)
	}

	want := []models.AppConfig{
		{Key: configContractKeyPrefix + "alpha", Value: "alpha-2"},
		{Key: configContractKeyPrefix + "beta", Value: "beta-2"},
		{Key: configContractKeyPrefix + "delta", Value: "delta-1"},
		{Key: configContractKeyPrefix + "gamma", Value: "gamma-1"},
		{Key: setKey, Value: "second"},
	}
	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	if err := repo.Set(ctx, "seed.decoy.config", "decoy"); err != nil {
		t.Fatalf("Set(decoy) returned error: %v", err)
	}

	configs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	if got := filterConfigContractRows(configs); !reflect.DeepEqual(got, want) {
		t.Fatalf("List() contract rows = %+v, want %+v", got, want)
	}

	if err := repo.Delete(ctx, configContractKeyPrefix+"beta"); err != nil {
		t.Fatalf("Delete(existing) returned error: %v", err)
	}
	assertConfigNotFound(t, repo, configContractKeyPrefix+"beta")
	if err := repo.Delete(ctx, configContractKeyPrefix+"beta"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
}

func filterConfigContractRows(configs []models.AppConfig) []models.AppConfig {
	var contractConfigs []models.AppConfig
	for _, config := range configs {
		if strings.HasPrefix(config.Key, configContractKeyPrefix) {
			contractConfigs = append(contractConfigs, config)
		}
	}
	return contractConfigs
}

func assertConfigValue(t *testing.T, repo *ConfigRepository, key, want string) {
	t.Helper()

	got, err := repo.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("Get(%q) returned error: %v", key, err)
	}
	if got.Value != want {
		t.Fatalf("Get(%q).Value = %q, want %q", key, got.Value, want)
	}
}

func assertConfigNotFound(t *testing.T, repo *ConfigRepository, key string) {
	t.Helper()

	got, err := repo.Get(context.Background(), key)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(%q) error = %v, want ErrNotFound", key, err)
	}
	if got != nil {
		t.Fatalf("Get(%q) config = %+v, want nil", key, got)
	}
}
