package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/models"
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
	if err := os.Symlink(target, symlinkPath); err != nil {
		t.Fatalf("creating symlink: %v", err)
	}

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
