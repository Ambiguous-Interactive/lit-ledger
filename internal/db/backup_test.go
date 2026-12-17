package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestBackupRepositoryCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBackupRepository(database)
	ctx := context.Background()

	t.Run("create and get", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-120000.tar.gz",
			SizeBytes: 0,
			Type:      "manual",
			Status:    models.BackupStatusRunning,
			StartedAt: now,
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}
		if id <= 0 {
			t.Errorf("Create() returned id = %d, want > 0", id)
		}
		if record.ID != id {
			t.Errorf("record.ID = %d, want %d", record.ID, id)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Filename != record.Filename {
			t.Errorf("got.Filename = %q, want %q", got.Filename, record.Filename)
		}
		if got.Type != "manual" {
			t.Errorf("got.Type = %q, want %q", got.Type, "manual")
		}
		if got.Status != models.BackupStatusRunning {
			t.Errorf("got.Status = %q, want %q", got.Status, models.BackupStatusRunning)
		}
		if got.CompletedAt != nil {
			t.Errorf("got.CompletedAt = %v, want nil", got.CompletedAt)
		}
	})

	t.Run("create defaults empty status to running", func(t *testing.T) {
		t.Parallel()

		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-120100.tar.gz",
			Type:      "manual",
			Status:    "",
			StartedAt: models.Now(),
		}

		if _, err := repo.Create(ctx, record); err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}
		if record.Status != models.BackupStatusRunning {
			t.Fatalf("record.Status after Create() = %q, want %q", record.Status, models.BackupStatusRunning)
		}
	})

	t.Run("create rejects non running initial status", func(t *testing.T) {
		t.Parallel()

		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-120200.tar.gz",
			Type:      "manual",
			Status:    models.BackupStatusCompleted,
			StartedAt: models.Now(),
		}

		if _, err := repo.Create(ctx, record); err == nil {
			t.Fatal("Create() expected error for non-running initial status")
		}
	})

	t.Run("create rejects nil record", func(t *testing.T) {
		t.Parallel()

		if _, err := repo.Create(ctx, nil); err == nil {
			t.Fatal("Create(nil) expected error")
		}
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-130000.tar.gz",
			Type:      "manual",
			Status:    models.BackupStatusRunning,
			StartedAt: now,
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		completedAt := models.Now()
		record.Status = models.BackupStatusCompleted
		record.SizeBytes = 12345
		record.CompletedAt = &completedAt

		if err := repo.Update(ctx, record); err != nil {
			t.Fatalf("Update() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Status != models.BackupStatusCompleted {
			t.Errorf("got.Status = %q, want %q", got.Status, models.BackupStatusCompleted)
		}
		if got.SizeBytes != 12345 {
			t.Errorf("got.SizeBytes = %d, want %d", got.SizeBytes, 12345)
		}
		if got.CompletedAt == nil {
			t.Error("got.CompletedAt is nil, want non-nil")
		}
	})

	t.Run("update not found", func(t *testing.T) {
		t.Parallel()

		record := &models.BackupRecord{
			ID:        99999,
			Filename:  "nonexistent.tar.gz",
			Type:      "manual",
			Status:    models.BackupStatusRunning,
			StartedAt: models.Now(),
		}

		err := repo.Update(ctx, record)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Update() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("list with pagination", func(t *testing.T) {
		t.Parallel()

		// Use a separate database to avoid interference from other subtests.
		listDB := newTestDBWithMigrations(t)
		listRepo := NewBackupRepository(listDB)

		for i := 0; i < 5; i++ {
			record := &models.BackupRecord{
				Filename:  "lit-ledger-backup-20260406-14000" + string(rune('0'+i)) + ".tar.gz",
				Type:      "manual",
				Status:    "",
				StartedAt: models.Now(),
			}
			if _, err := listRepo.Create(ctx, record); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		tests := []struct {
			name      string
			limit     int
			offset    int
			wantCount int
			wantTotal int
		}{
			{
				name:      "all records",
				limit:     10,
				offset:    0,
				wantCount: 5,
				wantTotal: 5,
			},
			{
				name:      "first page",
				limit:     2,
				offset:    0,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "second page",
				limit:     2,
				offset:    2,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "last page",
				limit:     2,
				offset:    4,
				wantCount: 1,
				wantTotal: 5,
			},
			{
				name:      "beyond range",
				limit:     10,
				offset:    10,
				wantCount: 0,
				wantTotal: 5,
			},
		}

		for _, tc := range tests {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				records, total, err := listRepo.List(ctx, tc.limit, tc.offset)
				if err != nil {
					t.Fatalf("List(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
				}
				if len(records) != tc.wantCount {
					t.Errorf("List(%d, %d) returned %d records, want %d", tc.limit, tc.offset, len(records), tc.wantCount)
				}
				if total != tc.wantTotal {
					t.Errorf("List(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
				}
			})
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		// Use a separate database to avoid WAL reader/writer staleness
		// when verifying the row is gone after deletion.
		delDB := newTestDBWithMigrations(t)
		delRepo := NewBackupRepository(delDB)

		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-150000.tar.gz",
			Type:      "manual",
			Status:    "",
			StartedAt: models.Now(),
		}

		id, err := delRepo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		if err := delRepo.Delete(ctx, id); err != nil {
			t.Fatalf("Delete() returned unexpected error: %v", err)
		}

		_, err = delRepo.GetByID(ctx, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() after delete error = %v, want ErrNotFound", err)
		}
	})

	t.Run("delete not found", func(t *testing.T) {
		t.Parallel()

		err := repo.Delete(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Delete() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("get not found", func(t *testing.T) {
		t.Parallel()

		_, err := repo.GetByID(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("error message preserved", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		record := &models.BackupRecord{
			Filename:  "lit-ledger-backup-20260406-160000.tar.gz",
			Type:      "manual",
			Status:    models.BackupStatusRunning,
			StartedAt: now,
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		completedAt := models.Now()
		record.Status = models.BackupStatusFailed
		record.CompletedAt = &completedAt
		record.ErrorMessage = "disk full"
		if err := repo.Update(ctx, record); err != nil {
			t.Fatalf("Update() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.ErrorMessage != "disk full" {
			t.Errorf("got.ErrorMessage = %q, want %q", got.ErrorMessage, "disk full")
		}
		if got.Status != models.BackupStatusFailed {
			t.Errorf("got.Status = %q, want %q", got.Status, models.BackupStatusFailed)
		}
	})

}
