package services_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

func newCalibreBackupFixture(t *testing.T) (*services.MegaBackupService, *db.MegaBackupRepository, *db.DB, *models.MegaBackupConfig, *eventbus.Bus) {
	t.Helper()
	database := setupTestDB(t)
	repo := db.NewMegaBackupRepository(database)
	bus := eventbus.New()
	svc := services.NewMegaBackupService(repo, backup.NewMegaLibraryEngine(), db.NewConfigRepository(database), services.WithBus(bus))
	cfg := &models.MegaBackupConfig{
		SourcePath: createTestCalibreDB(t, t.TempDir()), DestinationPath: t.TempDir(),
		VerifyAfterBackup: true, RetentionCount: 1,
	}
	if err := svc.SaveConfig(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	return svc, repo, database, cfg, bus
}

func TestCalibreBackupManifestWriteFailurePreservesRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		manual bool
		skip   bool
	}{
		{name: "manual", manual: true},
		{name: "scheduled"},
		{name: "silent insert skip with verification disabled", skip: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc, repo, database, cfg, bus := newCalibreBackupFixture(t)
			const ebookName = "Book.epub"
			const ebookBytes = "ebook contents"
			if err := os.WriteFile(filepath.Join(cfg.SourcePath, ebookName), []byte(ebookBytes), 0o600); err != nil {
				t.Fatal(err)
			}
			good, err := svc.RunBackup(ctx, "scheduled")
			if err != nil || good.Status != "completed" || good.VerificationStatus != "passed" {
				t.Fatalf("initial backup = %+v, %v", good, err)
			}
			trigger := `
				CREATE TRIGGER reject_backup_manifest BEFORE INSERT ON mega_backup_manifest
				BEGIN SELECT RAISE(ABORT, 'injected manifest persistence failure'); END;
			`
			if tc.skip {
				trigger = `
					CREATE TRIGGER reject_backup_manifest BEFORE INSERT ON mega_backup_manifest
					BEGIN SELECT RAISE(IGNORE); END;
				`
				cfg.VerifyAfterBackup = false
				if err := svc.SaveConfig(ctx, cfg); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := database.Writer().ExecContext(ctx, trigger); err != nil {
				t.Fatal(err)
			}

			var badID int64
			if tc.manual {
				_, events, cancel := bus.Subscribe([]string{eventbus.TopicJobs}, 4)
				defer cancel()
				record, err := svc.StartBackup(ctx, "manual")
				if err != nil {
					t.Fatal(err)
				}
				badID = record.ID
				deadline := time.NewTimer(20 * time.Second)
				defer deadline.Stop()
				event := awaitBackupStatus(t, events, deadline.C)
				if event.Resource.ID != fmt.Sprint(badID) {
					t.Fatalf("unexpected terminal event for backup %+v", event)
				}
			} else if _, err := svc.RunBackup(ctx, "scheduled"); err == nil {
				t.Error("scheduled caller got success after manifest persistence failed")
			}
			history, _, err := repo.ListHistory(ctx, 10, 0)
			if err != nil || len(history) == 0 {
				t.Fatalf("backup history = %+v, %v", history, err)
			}
			bad := history[0]
			if bad.ID == good.ID || (badID != 0 && bad.ID != badID) || bad.Status != "failed" ||
				bad.VerificationStatus == "passed" || !strings.Contains(bad.ErrorMessage, "manifest") ||
				bad.CompletedAt == nil || bad.TotalFiles != 1 {
				t.Errorf("failed backup history = %+v, want terminal failure with manifest error and one copied file", bad)
			}
			for _, record := range []models.MegaBackupRecord{*good, bad} {
				path := filepath.Join(record.DestinationPath, ebookName)
				got, err := os.ReadFile(path)
				if err != nil || string(got) != ebookBytes {
					t.Errorf("snapshot %d EPUB = %q, %v", record.ID, got, err)
				}
			}
			target := filepath.Join(t.TempDir(), "restore")
			result, err := svc.Restore(ctx, &models.MegaBackupRestoreRequest{BackupID: good.ID, TargetPath: target, RestoreDB: true})
			if err != nil || result.FilesRestored != 1 || !result.DBRestored || len(result.Errors) != 0 {
				t.Fatalf("restore of prior usable backup = %+v, %v", result, err)
			}
			got, err := os.ReadFile(filepath.Join(target, ebookName))
			if err != nil || string(got) != ebookBytes {
				t.Fatalf("restored EPUB = %q, %v", got, err)
			}

			if _, err := database.Writer().ExecContext(ctx, "DROP TRIGGER reject_backup_manifest"); err != nil {
				t.Fatal(err)
			}
			retry, err := svc.RunBackup(ctx, "scheduled")
			if err != nil || retry.Status != "completed" || retry.TotalFiles != 1 {
				t.Fatalf("retry backup = %+v, %v", retry, err)
			}
			if _, err := repo.GetHistory(ctx, good.ID); !errors.Is(err, db.ErrNotFound) {
				t.Errorf("retention kept superseded usable backup: %v", err)
			}
			if _, err := os.Stat(good.DestinationPath); !os.IsNotExist(err) {
				t.Errorf("retention kept superseded snapshot directory: %v", err)
			}
			if _, err := os.Stat(filepath.Join(bad.DestinationPath, ebookName)); err != nil {
				t.Errorf("retention removed recovery files from failed backup: %v", err)
			}
		})
	}
}

func awaitBackupStatus(t *testing.T, events <-chan eventbus.Event, deadline <-chan time.Time) eventbus.Event {
	t.Helper()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("backup event subscription closed")
			}
			if event.Action == eventbus.ActionStatus {
				return event
			}
		case <-deadline:
			t.Fatal("timed out waiting for backup status")
			return eventbus.Event{}
		}
	}
}

func TestCalibreBackupRejectsLegacyIncompleteManifest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{name: "missing manifest"},
		{name: "partial manifest", files: []string{"Book.epub"}},
		{name: "duplicate entries hide a missing file", files: []string{"Book.epub", "Book.epub"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc, repo, _, cfg, _ := newCalibreBackupFixture(t)
			snapshot := createTestCalibreDB(t, t.TempDir())
			for _, name := range []string{"Book.epub", "Other.epub"} {
				if err := os.WriteFile(filepath.Join(snapshot, name), []byte("ebook"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			record := &models.MegaBackupRecord{
				SourcePath: cfg.SourcePath, DestinationPath: snapshot, BackupType: "manual",
				Status: "completed", VerificationStatus: "passed", TotalFiles: 2,
				MetadataDBBackedUp: true, StartedAt: models.FromUnixMilli(time.Now().Add(time.Hour).UnixMilli()),
			}
			id, err := repo.CreateHistory(ctx, record)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.files {
				entry := &models.MegaBackupManifestEntry{
					BackupID: id, RelativePath: name, FilePath: filepath.Join(snapshot, name),
					FileSize: 5, ModTime: models.Now(),
				}
				if _, err := repo.CreateManifestEntry(ctx, entry); err != nil {
					t.Fatal(err)
				}
			}
			// Run retention before anyone re-verifies the falsely passed legacy row.
			good, err := svc.RunBackup(ctx, "scheduled")
			if err != nil || good.Status != "completed" || good.VerificationStatus != "passed" {
				t.Fatalf("legitimately empty backup = %+v, %v", good, err)
			}
			if _, err := os.Stat(filepath.Join(good.DestinationPath, "metadata.db")); err != nil {
				t.Errorf("incomplete legacy record displaced the usable backup: %v", err)
			}
			if _, err := os.Stat(filepath.Join(snapshot, "Other.epub")); err != nil {
				t.Errorf("legacy snapshot was removed: %v", err)
			}

			verified, err := svc.Verify(ctx, id)
			if err != nil || verified.Status != "failed" || verified.FileCountMatch || !strings.Contains(verified.Details, "manifest") {
				t.Errorf("legacy verify = %+v, %v", verified, err)
			}
			persisted, err := repo.GetHistory(ctx, id)
			if err != nil || persisted.VerificationStatus != "failed" {
				t.Errorf("legacy verification status not corrected: %+v, %v", persisted, err)
			}
			for _, dry := range []bool{true, false} {
				target := filepath.Join(t.TempDir(), "untouched")
				result, err := svc.Restore(ctx, &models.MegaBackupRestoreRequest{BackupID: id, TargetPath: target, RestoreDB: true, DryRun: dry, PathPattern: "Book"})
				var validation *services.ValidationError
				if result != nil || !errors.As(err, &validation) || !strings.Contains(err.Error(), "manifest") {
					t.Errorf("legacy restore (dry=%t) = %+v, %v", dry, result, err)
				}
				if _, err := os.Stat(target); !os.IsNotExist(err) {
					t.Errorf("legacy restore (dry=%t) touched target: %v", dry, err)
				}
			}

			// A metadata-only Calibre library legitimately has zero manifest entries.
			target := filepath.Join(t.TempDir(), "empty-library")
			restored, err := svc.Restore(ctx, &models.MegaBackupRestoreRequest{BackupID: good.ID, TargetPath: target, RestoreDB: true})
			if err != nil || !restored.DBRestored || restored.FilesRestored != 0 || len(restored.Errors) != 0 {
				t.Fatalf("metadata-only restore = %+v, %v", restored, err)
			}
		})
	}
}

func TestCalibreBackupRetentionProtectsTheMetadataDatabase(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, _, cfg, _ := newCalibreBackupFixture(t)
	const filename = "Book.epub"
	ebook := filepath.Join(cfg.SourcePath, filename)
	if err := os.WriteFile(ebook, []byte("EPUB"), 0o600); err != nil {
		t.Fatal(err)
	}
	full, err := svc.RunBackup(ctx, "scheduled")
	if err != nil || !full.MetadataDBBackedUp || full.VerificationStatus != "passed" {
		t.Fatalf("full backup = %+v, %v", full, err)
	}
	if err := os.Remove(filepath.Join(cfg.SourcePath, "metadata.db")); err != nil {
		t.Fatal(err)
	}
	filesOnly, err := svc.RunBackup(ctx, "scheduled")
	if err != nil || filesOnly.Status != "completed" || filesOnly.MetadataDBBackedUp || filesOnly.TotalFiles != 1 {
		t.Fatalf("files-only backup = %+v, %v", filesOnly, err)
	}
	fullMetadata := filepath.Join(full.DestinationPath, "metadata.db")
	if _, err := os.Stat(fullMetadata); err != nil {
		t.Errorf("files-only backup retired the metadata snapshot: %v", err)
	}
	if err := os.Remove(ebook); err != nil {
		t.Fatal(err)
	}
	empty, err := svc.RunBackup(ctx, "scheduled")
	if err == nil || empty == nil || empty.Status != "failed" {
		t.Errorf("empty mount result = %+v, %v, want failed backup", empty, err)
	}
	if _, err := os.Stat(filepath.Join(filesOnly.DestinationPath, filename)); err != nil {
		t.Errorf("empty mount retired a usable backup: %v", err)
	}

	if err := os.Remove(fullMetadata); err != nil {
		t.Fatalf("removing metadata from the retained snapshot for verification: %v", err)
	}
	verified, err := svc.Verify(ctx, full.ID)
	if err != nil || verified.Status != "failed" || verified.MetadataDBOK {
		t.Fatalf("verify after losing saved metadata.db = %+v, %v", verified, err)
	}
	record, err := repo.GetHistory(ctx, full.ID)
	if err != nil || record.VerificationStatus != "failed" {
		t.Fatalf("persisted verification after losing metadata.db = %+v, %v", record, err)
	}
}

func TestCalibreBackupStartFailureFinishesHistory(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"manual", "scheduled"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			svc, repo, _, cfg, _ := newCalibreBackupFixture(t)
			cfg.DestinationPath = filepath.Join(t.TempDir(), "regular-file")
			if err := os.WriteFile(cfg.DestinationPath, []byte("file in the way"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := svc.SaveConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			run := svc.RunBackup
			if mode == "manual" {
				run = svc.StartBackup
			}
			if _, err := run(ctx, mode); err == nil {
				t.Fatal("backup accepted a file as the destination parent")
			}
			got, _, err := repo.ListHistory(ctx, 10, 0)
			if err != nil || len(got) != 1 || got[0].Status != "failed" || got[0].CompletedAt == nil ||
				!strings.Contains(got[0].ErrorMessage, "creating snapshot directory") {
				t.Fatalf("failed startup history = %+v, %v", got, err)
			}
		})
	}
}

func TestCalibreScheduledBackupReturnsCopyFailure(t *testing.T) {
	t.Parallel()
	svc, repo, _, cfg, _ := newCalibreBackupFixture(t)
	if err := os.WriteFile(filepath.Join(cfg.SourcePath, "metadata.db"), []byte("not a valid SQLite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := svc.RunBackup(t.Context(), "scheduled")
	if err == nil || result == nil || result.Status != "failed" {
		t.Errorf("scheduled backup result = %+v, %v, wanted a failed record and an error", result, err)
	}
	got, _, err := repo.ListHistory(t.Context(), 10, 0)
	if err != nil || len(got) != 1 || got[0].Status != "failed" || !strings.Contains(got[0].ErrorMessage, "metadata.db") {
		t.Fatalf("copy failure history = %+v, %v", got, err)
	}
}

func TestCalibreBackupRetentionIgnoresUnavailableSnapshots(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                     string
		lostFile, unreadableFile string
		filesOnly                bool
	}{
		{name: "snapshot directory unavailable"},
		{name: "saved metadata missing", lostFile: "metadata.db"},
		{name: "empty files-only snapshot", lostFile: "Book.epub", filesOnly: true},
		{name: "metadata unreadable", unreadableFile: "metadata.db"},
		{name: "listed EPUB unreadable", unreadableFile: "Book.epub", filesOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc, repo, _, cfg, _ := newCalibreBackupFixture(t)
			cfg.RetentionCount = 2
			if err := svc.SaveConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			const ebook = "Book.epub"
			const contents = "readable EPUB"
			if err := os.WriteFile(filepath.Join(cfg.SourcePath, ebook), []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.filesOnly {
				if err := os.Remove(filepath.Join(cfg.SourcePath, "metadata.db")); err != nil {
					t.Fatal(err)
				}
			}
			run := func() *models.MegaBackupRecord {
				t.Helper()
				got, err := svc.RunBackup(ctx, "scheduled")
				if err != nil || got.Status != "completed" || got.VerificationStatus != "passed" {
					t.Fatalf("backup = %+v, %v", got, err)
				}
				return got
			}
			older := run()
			unavailable := run()
			if tc.unreadableFile != "" {
				unreadable := filepath.Join(unavailable.DestinationPath, tc.unreadableFile)
				if err := os.Chmod(unreadable, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })
				check, err := os.Open(unreadable)
				if err == nil {
					_ = check.Close()
					t.Skip("runtime can read a file with its permissions removed")
				}
				if !errors.Is(err, os.ErrPermission) {
					t.Fatalf("reading the restricted file: %v", err)
				}
			} else if tc.lostFile == "" {
				if err := os.Rename(unavailable.DestinationPath, filepath.Join(t.TempDir(), "offline")); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(filepath.Join(unavailable.DestinationPath, tc.lostFile)); err != nil {
				t.Fatal(err)
			}
			run()

			if _, err := repo.GetHistory(ctx, unavailable.ID); err != nil {
				t.Errorf("history was removed for the unavailable snapshot: %v", err)
			}
			target := filepath.Join(t.TempDir(), "recovery")
			result, err := svc.Restore(ctx, &models.MegaBackupRestoreRequest{BackupID: older.ID, TargetPath: target, RestoreDB: !tc.filesOnly})
			if err != nil || result.FilesRestored != 1 || len(result.Errors) != 0 {
				t.Fatalf("older usable backup was displaced: restore = %+v, %v", result, err)
			}
			got, err := os.ReadFile(filepath.Join(target, ebook))
			if err != nil || string(got) != contents {
				t.Fatalf("restored EPUB = %q, %v", got, err)
			}
		})
	}
}
