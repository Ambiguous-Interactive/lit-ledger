package storage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalUploadStageLockIsSharedAcrossProviders(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	first, err := NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	const key = "intake/41/42/24242424-2424-4242-8242-242424242424/ebook"
	release, err := first.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if unexpectedRelease, err := second.TryLockUploadStage(t.Context(), key); !errors.Is(err, ErrUploadStageBusy) {
		if unexpectedRelease != nil {
			_ = unexpectedRelease()
		}
		_ = release()
		t.Fatalf("second provider lock error = %v, want stage busy", err)
	}
	otherKey := "intake/41/42/35353535-3535-4535-8535-353535353535/ebook"
	otherRelease, err := second.TryLockUploadStage(t.Context(), otherKey)
	if err != nil {
		_ = release()
		t.Fatalf("locking an unrelated stage: %v", err)
	}
	for _, name := range []string{
		uploadLockRegistry,
		fmt.Sprintf("%x", sha256.Sum256([]byte(key))),
		fmt.Sprintf("%x", sha256.Sum256([]byte(otherKey))),
	} {
		info, err := os.Stat(filepath.Join(root, uploadLocksDirectory, name))
		if err != nil || !info.Mode().IsRegular() {
			_ = otherRelease()
			_ = release()
			t.Fatalf("expected a regular lock file %q while both stages are locked: %v", name, err)
		}
	}
	if err := otherRelease(); err != nil {
		_ = release()
		t.Fatal(err)
	}
	if err := checkAbandonedUploadLock(t, root, second, otherKey); err != nil {
		_ = release()
		t.Fatal(err)
	}
	if unexpectedRelease, err := second.TryLockUploadStage(t.Context(), key); !errors.Is(err, ErrUploadStageBusy) {
		if unexpectedRelease != nil {
			_ = unexpectedRelease()
		}
		_ = release()
		t.Fatalf("cleanup removed an active lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatalf("repeating release: %v", err)
	}
	release, err = second.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatalf("lock after first release: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(root, uploadLocksDirectory))
	if err != nil || len(entries) != 1 || entries[0].Name() != uploadLockRegistry {
		t.Fatalf("only the lock registry should remain after release: %v, err=%v", entries, err)
	}
}

func checkAbandonedUploadLock(t *testing.T, root string, provider *LocalProvider, key string) error {
	t.Helper()
	digest := sha256.Sum256([]byte(key))
	path := filepath.Join(root, uploadLocksDirectory, fmt.Sprintf("%x", digest))
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return err
	}
	if err := provider.CleanupUploadLocks(t.Context()); err != nil {
		return err
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("abandoned upload lock still exists: %v", err)
	}
	return nil
}

func TestLocalUploadStageCleanup(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	provider, err := NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := t.Context()
	const stage = "intake/1/2/12345678-1234-4234-8234-123456789abc/ebook"
	const neighbor = "intake/1/2/12345678-1234-4234-8234-123456789abd/ebook"
	const scratch = ".upload-cafebabe01234567"
	for _, key := range []string{stage, neighbor} {
		if _, err := provider.Put(ctx, key, strings.NewReader("book"), PutOptions{}); err != nil {
			t.Fatal(err)
		}
		tempPath := filepath.Join(root, filepath.Dir(filepath.FromSlash(key)), scratch)
		if err := os.WriteFile(tempPath, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, filepath.Dir(filepath.FromSlash(stage)))
	if err := provider.ClearUploadScratch(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, scratch)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("scratch error = %v, want not exist", err)
	}
	object, err := provider.Get(ctx, stage)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := io.ReadAll(object)
	if err := errors.Join(err, object.Close()); err != nil || string(contents) != "book" {
		t.Fatalf("staged book after scratch cleanup = %q, %v", contents, err)
	}

	for _, key := range []string{"intake/1/2", "intake/1/2/12345678-1234-4234-8234-123456789abc/other"} {
		if err := provider.RemoveUploadStage(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("RemoveUploadStage(%q) = %v, want invalid key", key, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, scratch), []byte("crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := provider.RemoveUploadStage(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if err := provider.RemoveUploadStage(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed directory error = %v, want not exist", err)
	}
	if _, err := provider.Stat(ctx, neighbor); err != nil {
		t.Fatalf("neighboring stage must stay intact: %v", err)
	}
	neighborScratch := filepath.Join(root, filepath.Dir(filepath.FromSlash(neighbor)), scratch)
	if _, err := os.Stat(neighborScratch); err != nil {
		t.Fatalf("neighboring scratch must stay intact: %v", err)
	}
}
