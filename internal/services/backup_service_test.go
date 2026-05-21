package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/testutil"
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
