package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCalibreBackupCancellationDuringManifestWrite(t *testing.T) {
	t.Parallel()
	dbConn := newTestIdentityDB(t)
	repo := db.NewMegaBackupRepository(dbConn)
	svc := NewMegaBackupService(repo, backup.NewMegaLibraryEngine(), db.NewConfigRepository(dbConn))
	cfg := &models.MegaBackupConfig{SourcePath: t.TempDir()}
	const filename = "Book.epub"
	const content = "canceled manifest but copied bytes"
	if err := os.WriteFile(filepath.Join(cfg.SourcePath, filename), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	record := &models.MegaBackupRecord{
		SourcePath: cfg.SourcePath, DestinationPath: filepath.Join(t.TempDir(), "snapshot"),
		BackupType: "scheduled", Status: "running", StartedAt: models.Now(),
	}
	id, err := repo.CreateHistory(t.Context(), record)
	if err != nil {
		t.Fatal(err)
	}

	// Copying the ebook uses no catalog connection. Reserve the single
	// writer connection so the first pool wait occurs when saving the manifest.
	writer := dbConn.Writer()
	conn, err := writer.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	waitCount := writer.Stats().WaitCount

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := svc.runSnapshot(ctx, record, cfg, nil)
		done <- err
	}()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for writer.Stats().WaitCount == waitCount {
		select {
		case err := <-done:
			t.Fatalf("backup returned before reaching the blocked manifest write: %v", err)
		case <-deadline.C:
			t.Fatal("manifest write never waited for the catalog connection")
		case <-ticker.C:
		}
	}
	cancel()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("scheduled backup result = %v, want cancellation", err)
		}
	case <-deadline.C:
		t.Fatal("canceled backup did not finish")
	}

	stored, err := repo.GetHistory(t.Context(), id)
	if err != nil || stored.Status != "failed" || stored.CompletedAt == nil || !strings.Contains(stored.ErrorMessage, "manifest") {
		t.Fatalf("canceled backup history = %+v, %v, want terminal manifest failure", stored, err)
	}
	got, err := os.ReadFile(filepath.Join(stored.DestinationPath, filename))
	if err != nil || string(got) != content {
		t.Fatalf("raw snapshot EPUB = %q, %v", got, err)
	}
}

func TestCalibreRetentionContinuesAfterSnapshotRemovalError(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := newTestIdentityDB(t)
	repo := db.NewMegaBackupRepository(database)
	svc := NewMegaBackupService(repo, backup.NewMegaLibraryEngine(), db.NewConfigRepository(database))
	invalid := filepath.Join(t.TempDir(), strings.Repeat("x", 5000))
	if err := os.RemoveAll(invalid); err == nil {
		t.Skip("filesystem reports an oversized path component as already absent")
	}
	paths := []string{t.TempDir(), invalid, t.TempDir()}
	for _, path := range []string{paths[0], paths[2]} {
		if err := os.WriteFile(filepath.Join(path, "metadata.db"), []byte("metadata present"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	for i, path := range paths {
		id, err := repo.CreateHistory(ctx, &models.MegaBackupRecord{
			SourcePath: path, DestinationPath: path, BackupType: "scheduled", Status: "completed",
			MetadataDBBackedUp: true, StartedAt: models.FromUnixMilli(1_700_000_000_000 + int64(i)),
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}

	if err := svc.applyRetention(ctx, 1); err == nil {
		t.Fatal("retention did not report the failed removal")
	}
	if _, err := repo.GetHistory(ctx, ids[1]); err != nil {
		t.Errorf("retention lost history for the failed removal: %v", err)
	}
	if _, err := repo.GetHistory(ctx, ids[0]); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("independent expired history remained after removal error: %v", err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Errorf("independent expired directory remained after removal error: %v", err)
	}
	if _, err := os.Stat(paths[2]); err != nil {
		t.Errorf("newest snapshot was removed: %v", err)
	}
}
