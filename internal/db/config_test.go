package db

import (
	"context"
	"errors"
	"testing"
)

func TestConfigRepositorySetMany(t *testing.T) {
	t.Parallel()

	t.Run("writes multiple keys atomically", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewConfigRepository(database)

		ctx := context.Background()
		updates := map[string]string{
			"wizard_state":     `{"currentStep":"complete","completed":true}`,
			"wizard_completed": "true",
		}

		if err := repo.SetMany(ctx, updates); err != nil {
			t.Fatalf("SetMany() returned unexpected error: %v", err)
		}

		for key, want := range updates {
			got, err := repo.Get(ctx, key)
			if err != nil {
				t.Fatalf("Get(%q) returned unexpected error: %v", key, err)
			}
			if got.Value != want {
				t.Fatalf("Get(%q).Value = %q, want %q", key, got.Value, want)
			}
		}
	})

	t.Run("empty input is a no-op", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewConfigRepository(database)

		if err := repo.SetMany(context.Background(), map[string]string{}); err != nil {
			t.Fatalf("SetMany() returned unexpected error: %v", err)
		}

		configs, err := repo.List(context.Background())
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if len(configs) != 0 {
			t.Fatalf("List() returned %d rows, want 0", len(configs))
		}
	})

	t.Run("rejects empty key without partial writes", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewConfigRepository(database)

		err := repo.SetMany(context.Background(), map[string]string{
			"":                 "bad",
			"wizard_completed": "true",
		})
		if err == nil {
			t.Fatal("SetMany() error = nil, want error")
		}

		_, getErr := repo.Get(context.Background(), "wizard_completed")
		if !errors.Is(getErr, ErrNotFound) {
			t.Fatalf("Get(%q) error = %v, want ErrNotFound", "wizard_completed", getErr)
		}
	})
}
