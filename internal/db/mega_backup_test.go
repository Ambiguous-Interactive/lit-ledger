package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestMegaBackupRepositoryHistoryCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMegaBackupRepository(database)
	ctx := context.Background()

	t.Run("create and get", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		record := &models.MegaBackupRecord{
			SourcePath:      "/source/library",
			DestinationPath: "/backup/library",
			BackupType:      "manual",
			Status:          "running",
			StartedAt:       now,
		}

		id, err := repo.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}
		if id <= 0 {
			t.Errorf("CreateHistory() returned id = %d, want > 0", id)
		}
		if record.ID != id {
			t.Errorf("record.ID = %d, want %d", record.ID, id)
		}

		got, err := repo.GetHistory(ctx, id)
		if err != nil {
			t.Fatalf("GetHistory() returned unexpected error: %v", err)
		}
		if got.SourcePath != "/source/library" {
			t.Errorf("got.SourcePath = %q, want %q", got.SourcePath, "/source/library")
		}
		if got.DestinationPath != "/backup/library" {
			t.Errorf("got.DestinationPath = %q, want %q", got.DestinationPath, "/backup/library")
		}
		if got.BackupType != "manual" {
			t.Errorf("got.BackupType = %q, want %q", got.BackupType, "manual")
		}
		if got.Status != "running" {
			t.Errorf("got.Status = %q, want %q", got.Status, "running")
		}
		if got.CompletedAt != nil {
			t.Errorf("got.CompletedAt = %v, want nil", got.CompletedAt)
		}
		if got.MetadataDBBackedUp {
			t.Error("got.MetadataDBBackedUp = true, want false")
		}
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		record := &models.MegaBackupRecord{
			SourcePath:      "/source/library",
			DestinationPath: "/backup/library",
			BackupType:      "manual",
			Status:          "running",
			StartedAt:       now,
		}

		id, err := repo.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		completedAt := models.Now()
		record.Status = "completed"
		record.TotalFiles = 100
		record.TotalSize = 1024000
		record.FilesCopied = 50
		record.BytesCopied = 512000
		record.FilesSkipped = 50
		record.MetadataDBBackedUp = true
		record.VerificationStatus = "passed"
		record.VerificationDetails = "all checks passed"
		record.CompletedAt = &completedAt
		record.DurationMs = 5000

		if err := repo.UpdateHistory(ctx, record); err != nil {
			t.Fatalf("UpdateHistory() returned unexpected error: %v", err)
		}

		got, err := repo.GetHistory(ctx, id)
		if err != nil {
			t.Fatalf("GetHistory() returned unexpected error: %v", err)
		}
		if got.Status != "completed" {
			t.Errorf("got.Status = %q, want %q", got.Status, "completed")
		}
		if got.TotalFiles != 100 {
			t.Errorf("got.TotalFiles = %d, want 100", got.TotalFiles)
		}
		if got.TotalSize != 1024000 {
			t.Errorf("got.TotalSize = %d, want 1024000", got.TotalSize)
		}
		if got.FilesCopied != 50 {
			t.Errorf("got.FilesCopied = %d, want 50", got.FilesCopied)
		}
		if got.BytesCopied != 512000 {
			t.Errorf("got.BytesCopied = %d, want 512000", got.BytesCopied)
		}
		if got.FilesSkipped != 50 {
			t.Errorf("got.FilesSkipped = %d, want 50", got.FilesSkipped)
		}
		if !got.MetadataDBBackedUp {
			t.Error("got.MetadataDBBackedUp = false, want true")
		}
		if got.VerificationStatus != "passed" {
			t.Errorf("got.VerificationStatus = %q, want %q", got.VerificationStatus, "passed")
		}
		if got.CompletedAt == nil {
			t.Error("got.CompletedAt is nil, want non-nil")
		}
		if got.DurationMs != 5000 {
			t.Errorf("got.DurationMs = %d, want 5000", got.DurationMs)
		}
	})

	t.Run("update not found", func(t *testing.T) {
		t.Parallel()

		record := &models.MegaBackupRecord{
			ID:              99999,
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "running",
			StartedAt:       models.Now(),
		}

		err := repo.UpdateHistory(ctx, record)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateHistory() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("list with pagination", func(t *testing.T) {
		t.Parallel()

		listDB := newTestDBWithMigrations(t)
		listRepo := NewMegaBackupRepository(listDB)

		for i := 0; i < 5; i++ {
			record := &models.MegaBackupRecord{
				SourcePath:      "/source",
				DestinationPath: "/dest",
				BackupType:      "manual",
				Status:          "completed",
				StartedAt:       models.Now(),
			}
			if _, err := listRepo.CreateHistory(ctx, record); err != nil {
				t.Fatalf("CreateHistory() #%d returned unexpected error: %v", i, err)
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

				records, total, err := listRepo.ListHistory(ctx, tc.limit, tc.offset)
				if err != nil {
					t.Fatalf("ListHistory(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
				}
				if len(records) != tc.wantCount {
					t.Errorf("ListHistory(%d, %d) returned %d records, want %d", tc.limit, tc.offset, len(records), tc.wantCount)
				}
				if total != tc.wantTotal {
					t.Errorf("ListHistory(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
				}
			})
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		delDB := newTestDBWithMigrations(t)
		delRepo := NewMegaBackupRepository(delDB)

		record := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.Now(),
		}

		id, err := delRepo.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		if err := delRepo.DeleteHistory(ctx, id); err != nil {
			t.Fatalf("DeleteHistory() returned unexpected error: %v", err)
		}

		_, err = delRepo.GetHistory(ctx, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetHistory() after delete error = %v, want ErrNotFound", err)
		}
	})

	t.Run("delete not found", func(t *testing.T) {
		t.Parallel()

		err := repo.DeleteHistory(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteHistory() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("get not found", func(t *testing.T) {
		t.Parallel()

		_, err := repo.GetHistory(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetHistory() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("error message preserved", func(t *testing.T) {
		t.Parallel()

		now := models.Now()
		completedAt := models.Now()
		record := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "failed",
			ErrorMessage:    "disk full",
			StartedAt:       now,
			CompletedAt:     &completedAt,
		}

		id, err := repo.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		got, err := repo.GetHistory(ctx, id)
		if err != nil {
			t.Fatalf("GetHistory() returned unexpected error: %v", err)
		}
		if got.ErrorMessage != "disk full" {
			t.Errorf("got.ErrorMessage = %q, want %q", got.ErrorMessage, "disk full")
		}
		if got.Status != "failed" {
			t.Errorf("got.Status = %q, want %q", got.Status, "failed")
		}
	})
}

func TestMegaBackupRepositoryManifest(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMegaBackupRepository(database)
	ctx := context.Background()

	t.Run("create and get manifest entries", func(t *testing.T) {
		t.Parallel()

		db := newTestDBWithMigrations(t)
		r := NewMegaBackupRepository(db)

		// Create a history record first.
		record := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.Now(),
		}
		backupID, err := r.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		// Create single entry.
		entry := &models.MegaBackupManifestEntry{
			BackupID:     backupID,
			FilePath:     "/source/Author/Book/book.epub",
			RelativePath: "Author/Book/book.epub",
			FileSize:     12345,
			ModTime:      models.Now(),
			SHA256Hash:   "abc123",
		}
		entryID, err := r.CreateManifestEntry(ctx, entry)
		if err != nil {
			t.Fatalf("CreateManifestEntry() returned unexpected error: %v", err)
		}
		if entryID <= 0 {
			t.Errorf("CreateManifestEntry() returned id = %d, want > 0", entryID)
		}

		entries, err := r.GetManifestEntries(ctx, backupID)
		if err != nil {
			t.Fatalf("GetManifestEntries() returned unexpected error: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("GetManifestEntries() returned %d entries, want 1", len(entries))
		}
		if entries[0].RelativePath != "Author/Book/book.epub" {
			t.Errorf("entries[0].RelativePath = %q, want %q", entries[0].RelativePath, "Author/Book/book.epub")
		}
		if entries[0].FileSize != 12345 {
			t.Errorf("entries[0].FileSize = %d, want 12345", entries[0].FileSize)
		}
		if entries[0].SHA256Hash != "abc123" {
			t.Errorf("entries[0].SHA256Hash = %q, want %q", entries[0].SHA256Hash, "abc123")
		}
	})

	t.Run("batch create manifest entries", func(t *testing.T) {
		t.Parallel()

		db := newTestDBWithMigrations(t)
		r := NewMegaBackupRepository(db)

		record := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.Now(),
		}
		backupID, err := r.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		entries := []models.MegaBackupManifestEntry{
			{
				FilePath:     "/source/Author/Book A/book.epub",
				RelativePath: "Author/Book A/book.epub",
				FileSize:     100,
				ModTime:      models.Now(),
			},
			{
				FilePath:     "/source/Author/Book B/book.pdf",
				RelativePath: "Author/Book B/book.pdf",
				FileSize:     200,
				ModTime:      models.Now(),
			},
			{
				FilePath:     "/source/Author/Book C/book.txt",
				RelativePath: "Author/Book C/book.txt",
				FileSize:     300,
				ModTime:      models.Now(),
			},
		}

		if err := r.CreateManifestEntries(ctx, backupID, entries); err != nil {
			t.Fatalf("CreateManifestEntries() returned unexpected error: %v", err)
		}

		got, err := r.GetManifestEntries(ctx, backupID)
		if err != nil {
			t.Fatalf("GetManifestEntries() returned unexpected error: %v", err)
		}
		if len(got) != 3 {
			t.Fatalf("GetManifestEntries() returned %d entries, want 3", len(got))
		}

		// Entries should be ordered by relative_path.
		if got[0].RelativePath != "Author/Book A/book.epub" {
			t.Errorf("got[0].RelativePath = %q, want %q", got[0].RelativePath, "Author/Book A/book.epub")
		}
		if got[1].RelativePath != "Author/Book B/book.pdf" {
			t.Errorf("got[1].RelativePath = %q, want %q", got[1].RelativePath, "Author/Book B/book.pdf")
		}
		if got[2].RelativePath != "Author/Book C/book.txt" {
			t.Errorf("got[2].RelativePath = %q, want %q", got[2].RelativePath, "Author/Book C/book.txt")
		}
	})

	t.Run("batch create empty list", func(t *testing.T) {
		t.Parallel()

		if err := repo.CreateManifestEntries(ctx, 1, nil); err != nil {
			t.Fatalf("CreateManifestEntries(nil) returned unexpected error: %v", err)
		}
		if err := repo.CreateManifestEntries(ctx, 1, []models.MegaBackupManifestEntry{}); err != nil {
			t.Fatalf("CreateManifestEntries([]) returned unexpected error: %v", err)
		}
	})

	t.Run("get latest manifest", func(t *testing.T) {
		t.Parallel()

		db := newTestDBWithMigrations(t)
		r := NewMegaBackupRepository(db)

		// No backups yet - should return nil.
		manifest, err := r.GetLatestManifest(ctx)
		if err != nil {
			t.Fatalf("GetLatestManifest() returned unexpected error: %v", err)
		}
		if manifest != nil {
			t.Errorf("GetLatestManifest() = %v, want nil", manifest)
		}

		// Create a completed backup with manifest.
		record1 := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.FromUnixMilli(1000),
		}
		id1, err := r.CreateHistory(ctx, record1)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		entries1 := []models.MegaBackupManifestEntry{
			{
				FilePath:     "/source/old.epub",
				RelativePath: "old.epub",
				FileSize:     100,
				ModTime:      models.Now(),
			},
		}
		if err := r.CreateManifestEntries(ctx, id1, entries1); err != nil {
			t.Fatalf("CreateManifestEntries() returned unexpected error: %v", err)
		}

		// Create a second (newer) completed backup.
		record2 := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.FromUnixMilli(2000),
		}
		id2, err := r.CreateHistory(ctx, record2)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		entries2 := []models.MegaBackupManifestEntry{
			{
				FilePath:     "/source/new.epub",
				RelativePath: "new.epub",
				FileSize:     200,
				ModTime:      models.Now(),
			},
			{
				FilePath:     "/source/new2.pdf",
				RelativePath: "new2.pdf",
				FileSize:     300,
				ModTime:      models.Now(),
			},
		}
		if err := r.CreateManifestEntries(ctx, id2, entries2); err != nil {
			t.Fatalf("CreateManifestEntries() returned unexpected error: %v", err)
		}

		// Latest manifest should be from the second backup.
		manifest, err = r.GetLatestManifest(ctx)
		if err != nil {
			t.Fatalf("GetLatestManifest() returned unexpected error: %v", err)
		}
		if len(manifest) != 2 {
			t.Fatalf("GetLatestManifest() returned %d entries, want 2", len(manifest))
		}
		if manifest[0].BackupID != id2 {
			t.Errorf("manifest[0].BackupID = %d, want %d", manifest[0].BackupID, id2)
		}
	})

	t.Run("delete cascades to manifest", func(t *testing.T) {
		t.Parallel()

		db := newTestDBWithMigrations(t)
		r := NewMegaBackupRepository(db)

		record := &models.MegaBackupRecord{
			SourcePath:      "/source",
			DestinationPath: "/dest",
			BackupType:      "manual",
			Status:          "completed",
			StartedAt:       models.Now(),
		}
		backupID, err := r.CreateHistory(ctx, record)
		if err != nil {
			t.Fatalf("CreateHistory() returned unexpected error: %v", err)
		}

		entries := []models.MegaBackupManifestEntry{
			{
				FilePath:     "/source/book.epub",
				RelativePath: "book.epub",
				FileSize:     100,
				ModTime:      models.Now(),
			},
		}
		if err := r.CreateManifestEntries(ctx, backupID, entries); err != nil {
			t.Fatalf("CreateManifestEntries() returned unexpected error: %v", err)
		}

		// Delete the history record.
		if err := r.DeleteHistory(ctx, backupID); err != nil {
			t.Fatalf("DeleteHistory() returned unexpected error: %v", err)
		}

		// Manifest entries should be gone due to CASCADE.
		got, err := r.GetManifestEntries(ctx, backupID)
		if err != nil {
			t.Fatalf("GetManifestEntries() returned unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("GetManifestEntries() after cascade delete returned %d entries, want 0", len(got))
		}
	})
}
