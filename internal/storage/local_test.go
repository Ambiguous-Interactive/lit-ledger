package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func newTestProvider(t *testing.T) *LocalProvider {
	t.Helper()
	return newTestProviderAt(t, t.TempDir())
}

func newTestProviderAt(t *testing.T, dir string) *LocalProvider {
	t.Helper()
	provider, err := NewLocalProvider(dir)
	if err != nil {
		t.Fatalf("NewLocalProvider() error = %v", err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return provider
}

func mustPut(t *testing.T, p *LocalProvider, key, body string) ObjectInfo {
	t.Helper()
	info, err := p.Put(context.Background(), key, strings.NewReader(body), PutOptions{ContentType: "application/epub+zip"})
	if err != nil {
		t.Fatalf("Put(%q) error = %v", key, err)
	}
	return info
}

func readAllOf(t *testing.T, p *LocalProvider, ctx context.Context, key string) string {
	t.Helper()
	reader, err := p.Get(ctx, key)
	return readAll(t, reader, err)
}

func readAll(t *testing.T, r io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Fatalf("open error = %v", err)
	}
	defer func() {
		if closeErr := r.Close(); closeErr != nil {
			t.Errorf("Close() error = %v", closeErr)
		}
	}()
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	return string(data)
}

func TestLocalProviderRoundTrip(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()

	info := mustPut(t, provider, "library/1/book.epub", "hello world")
	if info.Size != int64(len("hello world")) {
		t.Fatalf("Put() size = %d, want %d", info.Size, len("hello world"))
	}
	if info.ContentType != "application/epub+zip" {
		t.Fatalf("Put() content type = %q, want the declared type", info.ContentType)
	}

	if got := readAllOf(t, provider, ctx, "library/1/book.epub"); got != "hello world" {
		t.Fatalf("Get() = %q, want %q", got, "hello world")
	}

	stat, err := provider.Stat(ctx, "library/1/book.epub")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if stat.Size != info.Size {
		t.Fatalf("Stat() size = %d, want %d", stat.Size, info.Size)
	}

	if err := provider.Delete(ctx, "library/1/book.epub"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := provider.Stat(ctx, "library/1/book.epub"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat() after delete error = %v, want ErrNotFound", err)
	}
}

func TestLocalProviderPutReplacesExistingObject(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()

	mustPut(t, provider, "a/b.txt", "first value that is long")
	mustPut(t, provider, "a/b.txt", "second")

	if got := readAllOf(t, provider, ctx, "a/b.txt"); got != "second" {
		t.Fatalf("Get() after replace = %q, want %q", got, "second")
	}
}

func TestLocalProviderDeleteIsIdempotent(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)

	if err := provider.Delete(context.Background(), "never/written.epub"); err != nil {
		t.Fatalf("Delete() of an absent key error = %v, want nil", err)
	}
}

func TestLocalProviderGetMissingReportsNotFound(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)

	_, err := provider.Get(context.Background(), "missing.epub")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatal("Get() leaked os.ErrNotExist; callers must not branch on the local backend's error type")
	}
}

func TestLocalProviderRejectsDirectories(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	mustPut(t, provider, "library/1/book.epub", "body")

	ctx := context.Background()
	if _, err := provider.Stat(ctx, "library/1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat() of a directory error = %v, want ErrNotFound", err)
	}
	if _, err := provider.Get(ctx, "library/1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() of a directory error = %v, want ErrNotFound", err)
	}
	if _, err := provider.ReadRange(ctx, "library/1", 0, -1); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReadRange() of a directory error = %v, want ErrNotFound", err)
	}
	// A directory key holds no object, so Delete is a no-op rather than a
	// recursive removal of everything stored beneath it.
	if err := provider.Delete(ctx, "library/1"); err != nil {
		t.Errorf("Delete() of a directory error = %v, want nil", err)
	}
	if _, err := provider.Stat(ctx, "library/1/book.epub"); err != nil {
		t.Errorf("Delete() of a directory removed the objects inside it: %v", err)
	}
}

func TestLocalProviderReadRange(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()
	const body = "0123456789"
	mustPut(t, provider, "ranged.bin", body)

	tests := []struct {
		name    string
		offset  int64
		length  int64
		want    string
		wantErr error
	}{
		{name: "whole object", offset: 0, length: -1, want: body},
		{name: "prefix", offset: 0, length: 4, want: "0123"},
		{name: "middle", offset: 3, length: 4, want: "3456"},
		{name: "suffix to end", offset: 7, length: -1, want: "789"},
		{name: "length past the end truncates", offset: 8, length: 100, want: "89"},
		{name: "zero length", offset: 5, length: 0, want: ""},
		{name: "offset at the exact end", offset: 10, length: -1, want: ""},
		{name: "negative offset", offset: -1, length: 1, wantErr: ErrInvalidRange},
		{name: "offset past the end", offset: 11, length: 1, wantErr: ErrInvalidRange},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader, err := provider.ReadRange(ctx, "ranged.bin", tc.offset, tc.length)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ReadRange() error = %v, want %v", err, tc.wantErr)
				}
				if reader != nil {
					t.Fatal("ReadRange() returned a reader alongside an error")
				}
				return
			}
			if got := readAll(t, reader, err); got != tc.want {
				t.Fatalf("ReadRange(%d, %d) = %q, want %q", tc.offset, tc.length, got, tc.want)
			}
		})
	}
}

// The provider is the boundary that must refuse traversal, independent of
// whatever the caller believes it validated upstream.
func TestLocalProviderRejectsEscapingKeys(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()

	escaping := []string{
		"../escaped.txt",
		"library/../../escaped.txt",
		"/etc/passwd",
		`..\escaped.txt`,
		"",
		"library/",
		".",
		"..",
	}

	for _, key := range escaping {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			if _, err := provider.Put(ctx, key, strings.NewReader("x"), PutOptions{}); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Put(%q) error = %v, want ErrInvalidKey", key, err)
			}
			if _, err := provider.Get(ctx, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Get(%q) error = %v, want ErrInvalidKey", key, err)
			}
			if _, err := provider.Stat(ctx, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Stat(%q) error = %v, want ErrInvalidKey", key, err)
			}
			if err := provider.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Delete(%q) error = %v, want ErrInvalidKey", key, err)
			}
			if _, err := provider.ReadRange(ctx, key, 0, -1); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("ReadRange(%q) error = %v, want ErrInvalidKey", key, err)
			}
		})
	}
}

func TestLocalProviderRejectedKeyWritesNothingOutsideRoot(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	provider := newTestProviderAt(t, filepath.Join(base, "objects"))

	if _, err := provider.Put(context.Background(), "../escaped.txt", strings.NewReader("payload"), PutOptions{}); err == nil {
		t.Fatal("Put() with a traversal key succeeded")
	}
	if _, err := os.Stat(filepath.Join(base, "escaped.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file was created outside the storage root: %v", err)
	}
}

func TestLocalProviderPutLeavesNoTemporaryFileOnReaderFailure(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)

	failing := io.MultiReader(strings.NewReader("partial"), errorReader{})
	if _, err := provider.Put(context.Background(), "library/broken.epub", failing, PutOptions{}); err == nil {
		t.Fatal("Put() with a failing reader succeeded")
	}

	entries, err := os.ReadDir(filepath.Join(provider.Root(), "library"))
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	for _, entry := range entries {
		t.Errorf("Put() left %q behind after a failed write", entry.Name())
	}
}

func TestLocalProviderPutRejectsMissingReader(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)

	if _, err := provider.Put(t.Context(), "library/book.epub", nil, PutOptions{}); err == nil {
		t.Fatal("Put() with a missing reader succeeded")
	}
	if _, err := os.Stat(filepath.Join(provider.Root(), "library")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat() after rejecting the missing reader = %v, want os.ErrNotExist", err)
	}
}

func TestLocalProviderCreatesOwnerOnlyPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Go does not map Unix mode bits onto Windows ACLs: Perm() reports
		// 0777 for directories and 0666 for files regardless of what was
		// requested. Matches requireReadonlyDirSemantics in internal/config.
		t.Skip("Unix permission bits are not meaningful on Windows; skipping permission-specific test")
	}
	if os.Getuid() == 0 {
		t.Skip("running as root; permission bits are not enforced")
	}
	t.Parallel()
	provider := newTestProvider(t)
	mustPut(t, provider, "library/1/book.epub", "body")

	dirInfo, err := os.Stat(filepath.Join(provider.Root(), "library", "1"))
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != localDirMode {
		t.Errorf("object directory mode = %o, want %o", perm, localDirMode)
	}

	fileInfo, err := os.Stat(filepath.Join(provider.Root(), "library", "1", "book.epub"))
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != localFileMode {
		t.Errorf("object mode = %o, want %o", perm, localFileMode)
	}
}

func TestLocalProviderHonoursContextCancellation(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	mustPut(t, provider, "book.epub", "body")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := provider.Put(ctx, "book.epub", strings.NewReader("x"), PutOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("Put() error = %v, want context.Canceled", err)
	}
	if _, err := provider.Get(ctx, "book.epub"); !errors.Is(err, context.Canceled) {
		t.Errorf("Get() error = %v, want context.Canceled", err)
	}
	if _, err := provider.Stat(ctx, "book.epub"); !errors.Is(err, context.Canceled) {
		t.Errorf("Stat() error = %v, want context.Canceled", err)
	}
	if err := provider.Delete(ctx, "book.epub"); !errors.Is(err, context.Canceled) {
		t.Errorf("Delete() error = %v, want context.Canceled", err)
	}
	if _, err := provider.ReadRange(ctx, "book.epub", 0, -1); !errors.Is(err, context.Canceled) {
		t.Errorf("ReadRange() error = %v, want context.Canceled", err)
	}
}

func TestLocalProviderPutCancelsDuringRead(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		final  error
		exists bool
	}{
		{name: "interrupted new object"},
		{name: "interrupted replacement at EOF", final: io.EOF, exists: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := newTestProvider(t)
			const key = "library/book.epub"
			if tc.exists {
				mustPut(t, provider, key, "original")
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			body := uploadReaderFunc(func(p []byte) (int, error) {
				reads++
				switch reads {
				case 1:
					return copy(p, "first chunk"), nil
				case 2:
					cancel()
					return copy(p, "second chunk"), tc.final
				default:
					return 0, io.EOF
				}
			})

			if _, err := provider.Put(ctx, key, body, PutOptions{}); !errors.Is(err, context.Canceled) {
				t.Errorf("Put() error = %v, want context.Canceled", err)
			}
			if reads != 2 {
				t.Errorf("reader called %d times, want 2", reads)
			}
			if tc.exists {
				if got := readAllOf(t, provider, t.Context(), key); got != "original" {
					t.Errorf("Get() after cancellation = %q, want original", got)
				}
			} else if _, err := provider.Stat(t.Context(), key); !errors.Is(err, ErrNotFound) {
				t.Errorf("Stat() after cancellation = %v, want ErrNotFound", err)
			}
			entries, err := os.ReadDir(filepath.Join(provider.Root(), "library"))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if !tc.exists || entry.Name() != "book.epub" {
					t.Errorf("Put() left %q behind after cancellation", entry.Name())
				}
			}

			mustPut(t, provider, key, "retried upload")
			if got := readAllOf(t, provider, t.Context(), key); got != "retried upload" {
				t.Errorf("Get() after retry = %q, want retried upload", got)
			}
		})
	}
}

type uploadReaderFunc func([]byte) (int, error)

func (f uploadReaderFunc) Read(p []byte) (int, error) { return f(p) }

// Concurrent writers to one key must never expose a partially written object:
// atomic rename is the property that makes a reader's view all-or-nothing.
func TestLocalProviderConcurrentPutsNeverExposePartialObjects(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()

	const key = "contended.bin"
	bodies := []string{
		strings.Repeat("a", 4096),
		strings.Repeat("b", 4096),
		strings.Repeat("c", 4096),
	}
	mustPut(t, provider, key, bodies[0])

	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			if _, err := provider.Put(ctx, key, strings.NewReader(bodies[i%len(bodies)]), PutOptions{}); err != nil {
				t.Errorf("Put() error = %v", err)
			}
		}(i)
		go func() {
			defer wg.Done()
			reader, err := provider.Get(ctx, key)
			if err != nil {
				t.Errorf("Get() error = %v", err)
				return
			}
			data, readErr := io.ReadAll(reader)
			if closeErr := reader.Close(); closeErr != nil {
				t.Errorf("Close() error = %v", closeErr)
			}
			if readErr != nil {
				t.Errorf("ReadAll() error = %v", readErr)
				return
			}
			for _, body := range bodies {
				if bytes.Equal(data, []byte(body)) {
					return
				}
			}
			t.Errorf("Get() observed a partial object of %d bytes", len(data))
		}()
	}
	wg.Wait()
}

func TestNewLocalProviderRejectsEmptyRoot(t *testing.T) {
	t.Parallel()
	if _, err := NewLocalProvider(""); err == nil {
		t.Fatal("NewLocalProvider(\"\") = nil error, want an error")
	}
}

func TestNewLocalProviderCreatesMissingRoot(t *testing.T) {
	t.Parallel()
	provider := newTestProviderAt(t, filepath.Join(t.TempDir(), "nested", "objects"))

	info, err := os.Stat(provider.Root())
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if !info.IsDir() {
		t.Fatal("NewLocalProvider() did not create a directory")
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("reader failed") }

// A symlink planted inside the tree points outside it without the key ever
// containing "..", so lexical key validation cannot catch it. os.Root resolves
// each component against an open directory handle and refuses the escape.
func TestLocalProviderRefusesSymlinkEscape(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	root := filepath.Join(base, "objects")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	testutil.RequireSymlink(t, outside, filepath.Join(root, "escape"))
	provider := newTestProviderAt(t, root)
	ctx := context.Background()

	if _, err := provider.Get(ctx, "escape/secret.txt"); err == nil {
		t.Error("Get() through an escaping symlink succeeded")
	}
	if _, err := provider.Stat(ctx, "escape/secret.txt"); err == nil {
		t.Error("Stat() through an escaping symlink succeeded")
	}
	if _, err := provider.Put(ctx, "escape/planted.txt", strings.NewReader("payload"), PutOptions{}); err == nil {
		t.Error("Put() through an escaping symlink succeeded")
	}
	if _, err := os.Stat(filepath.Join(outside, "planted.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Put() wrote outside the storage root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Errorf("the file outside the root was disturbed: %v", err)
	}
}

// A symlink that stays inside the root is legitimate and must keep working, so
// the escape guard is not a blanket "no symlinks" rule.
func TestLocalProviderFollowsSymlinksInsideTheRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	testutil.RequireSymlink(t, "real", filepath.Join(root, "alias"))
	provider := newTestProviderAt(t, root)
	ctx := context.Background()

	if _, err := provider.Put(ctx, "real/book.epub", strings.NewReader("body"), PutOptions{}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if got := readAllOf(t, provider, ctx, "alias/book.epub"); got != "body" {
		t.Fatalf("Get() through an in-root symlink = %q, want %q", got, "body")
	}
}

// Put echoes the declared content type; the filesystem has nowhere to persist
// it, so Stat must not pretend otherwise.
func TestLocalProviderDoesNotPersistContentType(t *testing.T) {
	t.Parallel()
	provider := newTestProvider(t)
	ctx := context.Background()

	info := mustPut(t, provider, "book.epub", "body")
	if info.ContentType != "application/epub+zip" {
		t.Fatalf("Put() content type = %q, want the declared type echoed back", info.ContentType)
	}
	stat, err := provider.Stat(ctx, "book.epub")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if stat.ContentType != "" {
		t.Fatalf("Stat() content type = %q, want empty; the local backend does not persist it", stat.ContentType)
	}
}
