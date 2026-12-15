package calibre

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

var hashFormat = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestHasherHashReaderKnownVectors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "empty",
			input: "",
			want:  "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		},
		{
			name:  "abc",
			input: "abc",
			want:  "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		},
		{
			name: "long",
			input: "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq" +
				"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
			want: "59f109d9533b2b70e7c3b814a2bd218f78ea5d3714455bc67987cf0d664399cf",
		},
	}

	h := NewHasher()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := h.HashReader(context.Background(), strings.NewReader(tc.input))
			if err != nil {
				t.Fatalf("HashReader error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("digest mismatch:\n got: %s\nwant: %s", got, tc.want)
			}
			if !hashFormat.MatchString(got) {
				t.Fatalf("digest %q does not match ^[0-9a-f]{64}$", got)
			}
		})
	}
}

func TestHasherHashReaderLargeInput(t *testing.T) {
	t.Parallel()

	// Exercise the multi-read path: exceeds the 64 KiB internal buffer.
	payload := bytes.Repeat([]byte("lit-ledger"), 200_000)
	h := NewHasher()
	got, err := h.HashReader(context.Background(), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("HashReader error: %v", err)
	}
	if !hashFormat.MatchString(got) {
		t.Fatalf("digest %q does not match format", got)
	}
}

func TestHasherHashReaderIdempotent(t *testing.T) {
	t.Parallel()

	payload := []byte("hashing should be deterministic for the same bytes")
	h := NewHasher()

	a, err := h.HashReader(context.Background(), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("first HashReader: %v", err)
	}
	b, err := h.HashReader(context.Background(), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("second HashReader: %v", err)
	}
	if a != b {
		t.Fatalf("idempotence broken: %s != %s", a, b)
	}
}

func TestHasherHashReaderCancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// A large payload guarantees at least one context check before EOF.
	payload := bytes.Repeat([]byte{0xAB}, hasherBufferSize*4)

	h := NewHasher()
	_, err := h.HashReader(ctx, bytes.NewReader(payload))
	if err == nil {
		t.Fatalf("expected error from cancelled context, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestHasherHashReaderNilReader(t *testing.T) {
	t.Parallel()

	h := NewHasher()
	_, err := h.HashReader(context.Background(), nil)
	if err == nil {
		t.Fatalf("expected error for nil reader, got nil")
	}
}

func TestHasherHashReaderPropagatesReadError(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	h := NewHasher()
	_, err := h.HashReader(context.Background(), errReader{err: boom})
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("expected wrapped %v, got %v", boom, err)
	}
}

func TestHasherHashReaderBufferBoundary(t *testing.T) {
	t.Parallel()

	sizes := []int{
		0,
		1,
		hasherBufferSize - 1,
		hasherBufferSize,
		hasherBufferSize + 1,
		hasherBufferSize * 2,
		hasherBufferSize*2 + 7,
	}

	h := NewHasher()
	for _, n := range sizes {
		n := n
		t.Run(fmt.Sprintf("size=%d", n), func(t *testing.T) {
			t.Parallel()
			//#nosec G115 -- test fixture: n is bounded by the sizes table; truncation to byte is intentional payload-fill
			payload := bytes.Repeat([]byte{byte(n)}, n)
			got, err := h.HashReader(context.Background(), bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("HashReader error: %v", err)
			}
			want := sha256.Sum256(payload)
			wantHex := hex.EncodeToString(want[:])
			if got != wantHex {
				t.Fatalf("digest mismatch for size %d:\n got: %s\nwant: %s", n, got, wantHex)
			}
		})
	}
}

func TestHasherHashFileKnownFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	h := NewHasher()
	got, err := h.HashFile(context.Background(), path)
	if err != nil {
		t.Fatalf("HashFile error: %v", err)
	}
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Fatalf("digest mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestHasherHashFileMissingPath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist")

	h := NewHasher()
	_, err := h.HashFile(context.Background(), missing)
	if err == nil {
		t.Fatalf("expected error for missing file, got nil")
	}
	if !strings.Contains(err.Error(), "calibre: hash file") {
		t.Fatalf("error missing wrapping prefix: %v", err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestHasherHashFileDirectoryPath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	h := NewHasher()
	_, err := h.HashFile(context.Background(), dir)
	if err == nil {
		t.Fatalf("expected error when hashing a directory, got nil")
	}
	if !strings.Contains(err.Error(), "calibre: hash file") {
		t.Fatalf("error missing wrapping prefix: %v", err)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrong error class: %v", err)
	}
}

func TestHasherHashReadCloserCloseError(t *testing.T) {
	t.Parallel()

	h := NewHasher()
	closeSentinel := errors.New("close-boom")

	rc := &stubReadCloser{
		reader:   bytes.NewReader([]byte("abc")),
		closeErr: closeSentinel,
	}
	_, err := h.hashReadCloser(context.Background(), rc)
	if err == nil {
		t.Fatalf("expected error when Close fails, got nil")
	}
	if !errors.Is(err, closeSentinel) {
		t.Fatalf("expected close sentinel in joined error, got %v", err)
	}
}

func TestHasherHashReadCloserReadAndCloseError(t *testing.T) {
	t.Parallel()

	h := NewHasher()
	readSentinel := errors.New("read-boom")
	closeSentinel := errors.New("close-boom")

	rc := &stubReadCloser{
		reader:   errReader{err: readSentinel},
		closeErr: closeSentinel,
	}
	_, err := h.hashReadCloser(context.Background(), rc)
	if err == nil {
		t.Fatalf("expected joined error, got nil")
	}
	if !errors.Is(err, readSentinel) {
		t.Fatalf("expected read sentinel in joined error, got %v", err)
	}
	if !errors.Is(err, closeSentinel) {
		t.Fatalf("expected close sentinel in joined error, got %v", err)
	}
}

func TestHasherConcurrent(t *testing.T) {
	t.Parallel()

	const workers = 10
	h := NewHasher()

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	results := make([]string, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			//#nosec G115 -- test fixture: idx is the worker index (0..workers-1); truncation to byte is intentional payload-fill
			payload := bytes.Repeat([]byte{byte(idx)}, 1024*(idx+1))
			want := sha256.Sum256(payload)
			wantHex := hex.EncodeToString(want[:])

			sum, err := h.HashReader(context.Background(), bytes.NewReader(payload))
			if err != nil {
				errs <- err
				return
			}
			if !hashFormat.MatchString(sum) {
				errs <- errors.New("bad format: " + sum)
				return
			}
			if sum != wantHex {
				errs <- fmt.Errorf("worker %d digest mismatch: got %s want %s", idx, sum, wantHex)
				return
			}
			results[idx] = sum
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent hashing error: %v", err)
	}

	seen := make(map[string]int, workers)
	for i, s := range results {
		if prev, ok := seen[s]; ok {
			t.Fatalf("distinct inputs collided: worker %d and %d both hashed to %s", prev, i, s)
		}
		seen[s] = i
	}
}

func BenchmarkHasherHashReader(b *testing.B) {
	payload := bytes.Repeat([]byte{0xA5}, 1<<20)
	h := NewHasher()
	r := bytes.NewReader(payload)
	ctx := context.Background()

	b.SetBytes(1 << 20)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Reset(payload)
		if _, err := h.HashReader(ctx, r); err != nil {
			b.Fatalf("HashReader error: %v", err)
		}
	}
}

func FuzzHasherOutputFormat(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("abc"))
	f.Add([]byte("The quick brown fox jumps over the lazy dog"))
	f.Add(bytes.Repeat([]byte{0xFF}, hasherBufferSize*3+7))
	f.Add([]byte{0})
	f.Add(bytes.Repeat([]byte{0}, hasherBufferSize))
	f.Add(bytes.Repeat([]byte{0x80}, hasherBufferSize+1))
	f.Add(bytes.Repeat([]byte{0xFF}, 1))

	h := NewHasher()
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, input []byte) {
		sum1, err := h.HashReader(ctx, bytes.NewReader(input))
		if err != nil {
			t.Fatalf("HashReader error: %v", err)
		}
		if len(sum1) != 64 {
			t.Fatalf("expected 64-char digest, got %d: %q", len(sum1), sum1)
		}
		for i, c := range sum1 {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				t.Fatalf("non-hex character %q at index %d in %q", c, i, sum1)
			}
		}

		want := sha256.Sum256(input)
		wantHex := hex.EncodeToString(want[:])
		if sum1 != wantHex {
			t.Fatalf("digest mismatch:\n got: %s\nwant: %s", sum1, wantHex)
		}

		sum2, err := h.HashReader(ctx, bytes.NewReader(input))
		if err != nil {
			t.Fatalf("HashReader second pass error: %v", err)
		}
		if sum1 != sum2 {
			t.Fatalf("reflexivity broken: %s != %s", sum1, sum2)
		}
	})
}

type errReader struct {
	err error
}

func (e errReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

// compile-time assertion that errReader implements io.Reader
var _ io.Reader = errReader{}

// stubReadCloser delegates Read to an embedded reader and returns a configured
// error from Close, allowing tests to drive the close-error join path.
type stubReadCloser struct {
	reader   io.Reader
	closeErr error
}

func (s *stubReadCloser) Read(p []byte) (int, error) {
	return s.reader.Read(p)
}

func (s *stubReadCloser) Close() error {
	return s.closeErr
}

var _ io.ReadCloser = (*stubReadCloser)(nil)

func TestHashLibraryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cover := []byte("format bytes")
	if err := os.WriteFile(filepath.Join(dir, "book.epub"), cover, 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	expected := sha256.Sum256(cover)
	hasher := NewHasher()

	t.Run("regular file", func(t *testing.T) {
		got, err := hasher.HashLibraryFile(t.Context(), root, "book.epub")
		if err != nil || got != hex.EncodeToString(expected[:]) {
			t.Fatalf("hash = %q, err = %v", got, err)
		}
	})
	t.Run("invalid paths", func(t *testing.T) {
		for _, path := range []string{"", ".", "../book.epub", "missing.epub"} {
			if _, err := hasher.HashLibraryFile(t.Context(), root, path); err == nil {
				t.Errorf("hashing %q succeeded", path)
			}
		}
	})
	t.Run("absolute symlinks", func(t *testing.T) {
		inside := filepath.Join(dir, "inside.epub")
		testutil.RequireSymlink(t, filepath.Join(dir, "book.epub"), inside)
		outside := filepath.Join(t.TempDir(), "outer.epub")
		if err := os.WriteFile(outside, cover, 0o600); err != nil {
			t.Fatal(err)
		}
		testutil.RequireSymlink(t, outside, filepath.Join(dir, "outside.epub"))
		if got, err := hasher.HashLibraryFile(t.Context(), root, "inside.epub"); err != nil || got != hex.EncodeToString(expected[:]) {
			t.Fatalf("hash for in-root link = %q, err = %v", got, err)
		}
		if _, err := hasher.HashLibraryFile(t.Context(), root, "outside.epub"); err == nil {
			t.Fatal("hashing a link outside the library succeeded")
		}
	})
}
