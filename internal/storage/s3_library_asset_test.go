package storage

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A malformed asset key must be refused before any backend round trip, so a
// caller bug cannot address an arbitrary object in the bucket.
func TestS3LibraryAssetStoreRejectsInvalidKeysWithoutTouchingTheBackend(t *testing.T) {
	t.Parallel()

	store := NewS3LibraryAssetStore(&S3Provider{bucket: "fixture"})
	ctx := t.Context()
	body := strings.NewReader("published epub bytes")
	for _, tc := range []struct {
		name string
		key  string
	}{
		{name: "empty key", key: ""},
		{name: "missing prefix", key: "reading/35c30da6-a377-48f2-815a-f068afe03ac9.epub"},
		{name: "missing suffix", key: "library-asset-35c30da6-a377-48f2-815a-f068afe03ac9"},
		{name: "not an uuid", key: "library-asset-not-an-uuid.epub"},
		{name: "traversal", key: "library-asset-../../etc/passwd.epub"},
		{name: "non canonical uuid", key: "library-asset-35C30DA6-A377-48F2-815A-F068AFE03AC9.epub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := store.PutUnpublishedLibraryAsset(ctx, tc.key, body); err == nil {
				t.Fatalf("PutUnpublishedLibraryAsset(%q) succeeded, want it refused", tc.key)
			}
			if _, _, err := store.OpenLibraryAsset(ctx, tc.key); err == nil {
				t.Fatalf("OpenLibraryAsset(%q) succeeded, want ErrInvalidKey", tc.key)
			}
			if err := store.RemoveLibraryAsset(ctx, tc.key); err == nil {
				t.Fatalf("RemoveLibraryAsset(%q) succeeded, want ErrInvalidKey", tc.key)
			}
		})
	}
}

func TestS3LibraryAssetStorePutRequiresAReader(t *testing.T) {
	t.Parallel()

	store := NewS3LibraryAssetStore(&S3Provider{bucket: "fixture"})
	const key = "library-asset-35c30da6-a377-48f2-815a-f068afe03ac9.epub"
	if err := store.PutUnpublishedLibraryAsset(t.Context(), key, nil); err == nil {
		t.Fatal("PutUnpublishedLibraryAsset without a reader succeeded")
	}
}

// openLibraryAssetScratch must hand back a readable handle. On POSIX the name
// is dropped while the handle stays live, so the bytes vanish on Close;
// Windows keeps the name until the next open sweeps it.
func TestOpenLibraryAssetScratchServesBytesAndCleansUp(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	name := filepath.Join(dir, "litledger-s3-asset-live")
	const want = "published epub bytes"
	if err := os.WriteFile(name, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := openLibraryAssetScratch(name)
	if err != nil {
		t.Fatalf("openLibraryAssetScratch() error = %v", err)
	}
	defer func() { _ = file.Close() }()

	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("reading the reopened scratch file: %v", err)
	}
	if string(got) != want {
		t.Fatalf("reopened scratch bytes = %q, want %q", got, want)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("the scratch handle is not seekable: %v", err)
	}
	if _, err := file.ReadAt(make([]byte, 4), 0); err != nil {
		t.Fatalf("the scratch handle is not readable at offset: %v", err)
	}

	if runtime.GOOS != "windows" {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("scratch name %q survived the open, want it unlinked: %v", name, err)
		}
	}
}

func TestSweepLibraryAssetScratchRemovesOnlyExpiredNames(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	stale := filepath.Join(dir, "litledger-s3-asset-stale")
	fresh := filepath.Join(dir, "litledger-s3-asset-fresh")
	foreign := filepath.Join(dir, "unrelated-file")
	for _, name := range []string{stale, fresh, foreign} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expired := time.Now().Add(-2 * libraryAssetScratchTTL)
	if err := os.Chtimes(stale, expired, expired); err != nil {
		t.Fatal(err)
	}

	sweepLibraryAssetScratch(dir)

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expired scratch name survived the sweep: %v", err)
	}
	for _, kept := range []string{fresh, foreign} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("sweep removed %q: %v", kept, err)
		}
	}
}

// A download interrupted by a replaced process leaves its scratch name
// behind with no live handle to unlink it; claiming scratch for the next
// download is what bounds that leftover's retention.
func TestNewLibraryAssetScratchSweepsExpiredLeftoversFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("TMPDIR redirection is a POSIX convention; the sweep helper itself is covered cross-platform")
	}
	t.Setenv("TMPDIR", t.TempDir())

	plant := func(name string, age time.Duration) {
		t.Helper()
		path := filepath.Join(os.TempDir(), name)
		if err := os.WriteFile(path, []byte("abandoned"), 0o600); err != nil {
			t.Fatal(err)
		}
		expired := time.Now().Add(-age)
		if err := os.Chtimes(path, expired, expired); err != nil {
			t.Fatal(err)
		}
	}
	plant("litledger-s3-asset-expired", 2*libraryAssetScratchTTL)
	plant("litledger-s3-asset-live", 0)

	scratch, err := newLibraryAssetScratch()
	if err != nil {
		t.Fatalf("newLibraryAssetScratch() error = %v", err)
	}
	_ = scratch.Close()
	_ = os.Remove(scratch.Name())
	if _, err := os.Stat(scratch.Name()); runtime.GOOS != "windows" && !os.IsNotExist(err) {
		t.Fatalf("the fresh scratch name survived on a POSIX host: %v", err)
	}

	if _, err := os.Stat(filepath.Join(os.TempDir(), "litledger-s3-asset-expired")); !os.IsNotExist(err) {
		t.Fatalf("the expired leftover survived the pre-open sweep: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.TempDir(), "litledger-s3-asset-live")); err != nil {
		t.Fatalf("the sweep removed a live download's scratch: %v", err)
	}
}
