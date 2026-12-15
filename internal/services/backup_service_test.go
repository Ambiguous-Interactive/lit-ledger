package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestGetBackupFilePathAllowsRegularBackupFile(t *testing.T) {
	backupDir := t.TempDir()
	filename := "lit-ledger-backup-20260408-120000.tar.gz"
	backupPath := filepath.Join(backupDir, filename)
	if err := os.WriteFile(backupPath, []byte("backup"), 0o644); err != nil {
		t.Fatalf("writing backup file: %v", err)
	}

	svc := NewBackupService(nil, backup.NewEngine("", backupDir), nil)
	record := &models.BackupRecord{ID: 1, Filename: filename}

	resolved, err := svc.GetBackupFilePath(record)
	if err != nil {
		t.Fatalf("GetBackupFilePath() returned unexpected error: %v", err)
	}
	if resolved != backupPath {
		t.Fatalf("GetBackupFilePath() = %q, want %q", resolved, backupPath)
	}
}

func TestGetBackupFilePathRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatalf("creating backup dir: %v", err)
	}

	target := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
		t.Fatalf("writing outside file: %v", err)
	}

	filename := "lit-ledger-backup-20260408-120001.tar.gz"
	symlinkPath := filepath.Join(backupDir, filename)
	testutil.RequireSymlink(t, target, symlinkPath)

	svc := NewBackupService(nil, backup.NewEngine("", backupDir), nil)
	record := &models.BackupRecord{ID: 42, Filename: filename}

	_, err := svc.GetBackupFilePath(record)
	if err == nil {
		t.Fatal("GetBackupFilePath() expected error for symlink-backed path")
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("GetBackupFilePath() error = %q, want mention of symlink", err.Error())
	}
}

func TestGetBackupFilePathRejectsSiblingDirectoryEscape(t *testing.T) {
	root := t.TempDir()
	backupDir := filepath.Join(root, "backups")
	siblingDir := filepath.Join(root, "backups_extra")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatalf("creating backup dir: %v", err)
	}
	if err := os.MkdirAll(siblingDir, 0o755); err != nil {
		t.Fatalf("creating sibling dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "backup.tar.gz"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("writing sibling file: %v", err)
	}

	svc := NewBackupService(nil, backup.NewEngine("", backupDir), nil)
	record := &models.BackupRecord{ID: 43, Filename: filepath.Join("..", "backups_extra", "backup.tar.gz")}

	_, err := svc.GetBackupFilePath(record)
	if err == nil {
		t.Fatal("GetBackupFilePath() expected error for sibling-directory escape")
	}
	if !strings.Contains(err.Error(), "outside backup directory") {
		t.Fatalf("GetBackupFilePath() error = %q, want outside-directory rejection", err.Error())
	}
}

func TestBackupCreateServiceDBContract(t *testing.T) {
	runServiceDBContract(t, "backup-create", func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		svc := NewBackupService(db.NewBackupRepository(database), backup.NewEngine("", t.TempDir()), database)

		record, err := svc.CreateBackup(ctx, "manual")
		if database.Dialect().Name() == dialect.NamePostgres {
			if !errors.Is(err, ErrDatabaseBackupUnsupported) {
				t.Fatalf("CreateBackup() on Postgres = (%v, %v), want ErrDatabaseBackupUnsupported", record, err)
			}
			if _, total, err := svc.ListBackups(ctx, 10, 0); err != nil || total != 0 {
				t.Fatalf("ListBackups() after refused backup = total %d, err %v; want no history row", total, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("CreateBackup() on SQLite error = %v", err)
		}
		if record.Status != models.BackupStatusCompleted {
			t.Fatalf("CreateBackup() on SQLite status = %q (%s), want %q", record.Status, record.ErrorMessage, models.BackupStatusCompleted)
		}
	})
}
