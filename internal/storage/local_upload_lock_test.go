//go:build unix && !aix

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTryLockUploadStageRepairsRemovedLockDirectory(t *testing.T) {
	provider, err := NewLocalProvider(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	var probes, removals int
	uploadLockAcquireProbe = func(*LocalProvider) {
		probes++
		if removals > 0 {
			return
		}
		removals++
		if err := os.RemoveAll(filepath.Join(provider.Root(), uploadLocksDirectory)); err != nil {
			t.Errorf("removing the lock directory in the acquire window: %v", err)
		}
	}
	t.Cleanup(func() { uploadLockAcquireProbe = nil })
	const key = "intake/7/8/7b65c262-3549-4b53-a26a-b126a35cfb4e/ebook"
	release, err := provider.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatalf("acquiring a stage lock whose directory was removed mid-acquire: %v", err)
	}
	if probes != 2 || removals != 1 {
		t.Fatalf("probes = %d, removals = %d, want one removed directory repaired on the next attempt", probes, removals)
	}
	if err := release(); err != nil {
		t.Fatalf("releasing the repaired lock: %v", err)
	}
	release, err = provider.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatalf("re-acquiring the stage lock: %v", err)
	}
	if removals != 1 {
		t.Fatalf("removals = %d after the re-acquire, want no further removal", removals)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestTryLockUploadStageReportsExhaustedRepairs(t *testing.T) {
	provider, err := NewLocalProvider(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	var probes int
	uploadLockAcquireProbe = func(*LocalProvider) {
		probes++
		if err := os.RemoveAll(filepath.Join(provider.Root(), uploadLocksDirectory)); err != nil {
			t.Errorf("removing the lock directory in the acquire window: %v", err)
		}
	}
	t.Cleanup(func() { uploadLockAcquireProbe = nil })
	const key = "intake/9/10/9e5b7c58-9d70-4f47-a1c8-2a4b1e6e91d2/ebook"
	release, err := provider.TryLockUploadStage(t.Context(), key)
	if err != nil && release != nil {
		if releaseErr := release(); releaseErr != nil {
			t.Errorf("releasing after the failed acquire: %v", releaseErr)
		}
	}
	if err == nil {
		if releaseErr := release(); releaseErr != nil {
			t.Errorf("releasing the unexpectedly acquired lock: %v", releaseErr)
		}
		t.Fatal("locking a stage whose lock directory keeps vanishing = nil error, want exhaustion")
	}
	if probes != uploadLockAcquireAttempts {
		t.Fatalf("acquire probes = %d, want %d", probes, uploadLockAcquireAttempts)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("exhausted acquire error = %v, want not exist", err)
	}
	if !strings.Contains(err.Error(), "opening stage lock") {
		t.Fatalf("exhausted acquire error = %v, want the original opening stage lock symptom", err)
	}
	if !strings.Contains(err.Error(), "re-established") {
		t.Fatalf("exhausted acquire error = %v, want the repair attempts note", err)
	}
}

func TestTryLockUploadStageBusyUntilRelease(t *testing.T) {
	t.Parallel()
	provider, err := NewLocalProvider(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	const key = "intake/41/42/24242424-2424-4242-8242-242424242424/ebook"
	release, err := provider.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if contender, contenderErr := provider.TryLockUploadStage(t.Context(), key); !errors.Is(contenderErr, ErrUploadStageBusy) {
		if contender != nil {
			if contenderErr := contender(); contenderErr != nil {
				t.Errorf("releasing the unexpectedly acquired contender lock: %v", contenderErr)
			}
		}
		if releaseErr := release(); releaseErr != nil {
			t.Errorf("releasing the held lock: %v", releaseErr)
		}
		t.Fatalf("contending lock error = %v, want stage busy", contenderErr)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release, err = provider.TryLockUploadStage(t.Context(), key)
	if err != nil {
		t.Fatalf("re-acquiring after release: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
