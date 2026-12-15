package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestImportHistoryRepositoryCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewImportHistoryRepository(database)
	ctx := context.Background()

	t.Run("create and get", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			Source:      "csv",
			Filename:    "books.csv",
			RecordCount: 0,
			ImportedAt:  models.Now(),
			Status:      "running",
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
		if got.Source != "csv" {
			t.Errorf("got.Source = %q, want %q", got.Source, "csv")
		}
		if got.Filename != "books.csv" {
			t.Errorf("got.Filename = %q, want %q", got.Filename, "books.csv")
		}
		if got.Status != "running" {
			t.Errorf("got.Status = %q, want %q", got.Status, "running")
		}
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			Source:     "librarything",
			Filename:   "export.tsv",
			ImportedAt: models.Now(),
			Status:     "running",
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		record.Status = "completed"
		record.RecordCount = 42
		record.Errors = `["row 5: missing title"]`

		if err := repo.Update(ctx, record); err != nil {
			t.Fatalf("Update() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Status != "completed" {
			t.Errorf("got.Status = %q, want %q", got.Status, "completed")
		}
		if got.RecordCount != 42 {
			t.Errorf("got.RecordCount = %d, want %d", got.RecordCount, 42)
		}
		if got.Errors != `["row 5: missing title"]` {
			t.Errorf("got.Errors = %q, want %q", got.Errors, `["row 5: missing title"]`)
		}
	})

	t.Run("update not found", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			ID:         99999,
			Source:     "csv",
			ImportedAt: models.Now(),
			Status:     "running",
		}

		err := repo.Update(ctx, record)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Update() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("list with pagination", func(t *testing.T) {
		t.Parallel()

		listDB := newTestDBWithMigrations(t)
		listRepo := NewImportHistoryRepository(listDB)

		for i := 0; i < 5; i++ {
			record := &models.ImportHistory{
				Source:      "csv",
				Filename:    "batch-" + string(rune('0'+i)) + ".csv",
				RecordCount: i * 10,
				ImportedAt:  models.Now(),
				Status:      "completed",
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

		delDB := newTestDBWithMigrations(t)
		delRepo := NewImportHistoryRepository(delDB)

		record := &models.ImportHistory{
			Source:     "json",
			Filename:   "library.json",
			ImportedAt: models.Now(),
			Status:     "completed",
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

	t.Run("optional fields empty", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			Source:     "csv",
			ImportedAt: models.Now(),
			Status:     "running",
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Filename != "" {
			t.Errorf("got.Filename = %q, want empty", got.Filename)
		}
		if got.RecordCount != 0 {
			t.Errorf("got.RecordCount = %d, want 0", got.RecordCount)
		}
		if got.Errors != "" {
			t.Errorf("got.Errors = %q, want empty", got.Errors)
		}
	})

	t.Run("record_count zero persists as explicit zero", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			Source:      "csv",
			Filename:    "empty.csv",
			RecordCount: 0,
			ImportedAt:  models.Now(),
			Status:      "completed",
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		var raw sql.NullInt64
		if err := database.Reader().QueryRowContext(ctx,
			`SELECT record_count FROM import_history WHERE id = ?`,
			id,
		).Scan(&raw); err != nil {
			t.Fatalf("raw record_count query failed: %v", err)
		}
		if !raw.Valid {
			t.Fatal("record_count stored as NULL, want explicit 0")
		}
		if raw.Int64 != 0 {
			t.Errorf("record_count raw value = %d, want 0", raw.Int64)
		}
	})

	t.Run("legacy null record_count scans as zero", func(t *testing.T) {
		t.Parallel()

		result, err := database.Writer().ExecContext(ctx,
			`INSERT INTO import_history (source, filename, record_count, imported_at, status, errors)
			 VALUES (?, ?, NULL, ?, ?, ?)`,
			"csv",
			"legacy.csv",
			models.Now(),
			"completed",
			"",
		)
		if err != nil {
			t.Fatalf("legacy insert failed: %v", err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatalf("LastInsertId failed: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.RecordCount != 0 {
			t.Errorf("GetByID().RecordCount = %d, want 0 for legacy NULL", got.RecordCount)
		}

		rows, _, err := repo.List(ctx, 100, 0)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		seen := false
		for i := range rows {
			if rows[i].ID == id {
				seen = true
				if rows[i].RecordCount != 0 {
					t.Errorf("List().RecordCount = %d, want 0 for legacy NULL", rows[i].RecordCount)
				}
				break
			}
		}
		if !seen {
			t.Fatalf("List() missing legacy row id=%d", id)
		}
	})

	t.Run("errors preserved", func(t *testing.T) {
		t.Parallel()

		record := &models.ImportHistory{
			Source:      "csv",
			Filename:    "bad.csv",
			RecordCount: 0,
			ImportedAt:  models.Now(),
			Status:      "failed",
			Errors:      `["row 1: missing title","row 2: invalid page count"]`,
		}

		id, err := repo.Create(ctx, record)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Errors != record.Errors {
			t.Errorf("got.Errors = %q, want %q", got.Errors, record.Errors)
		}
		if got.Status != "failed" {
			t.Errorf("got.Status = %q, want %q", got.Status, "failed")
		}
	})
}
