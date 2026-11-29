package calibre

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// hasherBufferSize bounds per-read memory use. 64 KiB balances syscall amortization
// against keeping the hasher's working set inside L1/L2 cache on typical hosts.
const hasherBufferSize = 64 * 1024

// Hasher computes SHA-256 digests over byte streams. It reuses bounded read
// buffers via an internal sync.Pool so repeated or concurrent HashReader /
// HashFile calls allocate near-zero per-call memory for the read path.
type Hasher struct {
	pool sync.Pool
}

// NewHasher returns a Hasher ready for concurrent use. The zero value is also
// safe to use.
func NewHasher() *Hasher {
	return &Hasher{}
}

// getBuf borrows a buffer from the pool, lazily allocating on first use.
//
// We deliberately store `*[]byte` (pointer to slice) in the sync.Pool
// rather than the slice itself. Storing a bare `[]byte` passes a slice
// header by value into sync.Pool's interface{} parameter, which forces
// an allocation of a new slice header every Put and defeats the point
// of the pool. staticcheck flags this as SA6002. Keep the pointer.
func (h *Hasher) getBuf() *[]byte {
	if v := h.pool.Get(); v != nil {
		return v.(*[]byte)
	}
	b := make([]byte, hasherBufferSize)
	return &b
}

// HashReader streams bytes from r through SHA-256 and returns the lowercase
// hex-encoded 64-character digest. Checks ctx.Err() before each Read syscall.
// Blocking readers mid-Read will not be interrupted.
func (h *Hasher) HashReader(ctx context.Context, r io.Reader) (string, error) {
	if h == nil {
		return "", fmt.Errorf("calibre: hash reader: nil *Hasher receiver")
	}
	if r == nil {
		return "", fmt.Errorf("calibre: hash reader: nil reader")
	}

	digest := sha256.New()
	bufPtr := h.getBuf()
	defer h.pool.Put(bufPtr)
	buf := *bufPtr

	for {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("calibre: hash reader: %w", err)
		}

		n, readErr := r.Read(buf)
		if n > 0 {
			// sha256.Hash.Write is documented never to return an error.
			_, _ = digest.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("calibre: hash reader: %w", readErr)
		}
	}

	return hex.EncodeToString(digest.Sum(nil)), nil
}

// HashFile opens path and returns the lowercase hex-encoded SHA-256 digest of
// its contents. Close failures are joined with any read error so a silent
// close-time failure cannot mask a successful-looking hash. The absolute file
// path may appear in wrapped errors; callers must redact before exposing to
// untrusted consumers if required.
func (h *Hasher) HashFile(ctx context.Context, path string) (string, error) {
	if h == nil {
		return "", fmt.Errorf("calibre: hash file %q: nil *Hasher receiver", path)
	}
	//#nosec G304 -- callers (calibre_sync_service.hashFormatsForBook) construct the absolute path as filepath.Join(libraryPath, rel, name+"."+ext) where libraryPath is operator-controlled, `rel` is the Calibre books.path validated by calibre.SafeRelativeLibraryPath, and `name` is the Calibre format.name validated as a single segment by calibre.SafeFilenameSegment (CRITICAL-2 in PR-C2 review). Both validators reject parent-traversal, NUL bytes, absolute shapes, and (for the segment validator) reserved Win32 device basenames.
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("calibre: hash file %q: %w", path, err)
	}
	sum, err := h.hashReadCloser(ctx, f)
	if err != nil {
		return "", fmt.Errorf("calibre: hash file %q: %w", path, err)
	}
	return sum, nil
}

// hashReadCloser hashes rc and always closes it, joining any read error with
// any close error into a single returned error.
func (h *Hasher) hashReadCloser(ctx context.Context, rc io.ReadCloser) (string, error) {
	sum, hashErr := h.HashReader(ctx, rc)
	closeErr := rc.Close()
	if hashErr != nil || closeErr != nil {
		return "", errors.Join(hashErr, closeErr)
	}
	return sum, nil
}

// HashLibraryFile hashes a regular file confined to the configured library.
func (h *Hasher) HashLibraryFile(ctx context.Context, root *os.Root, path string) (string, error) {
	hash, _, err := h.HashLibraryFileWithInfo(ctx, root, path)
	return hash, err
}

// HashLibraryFileWithInfo also records the identity of the opened file
// before reading it, so callers can check that the hash still applies.
func (h *Hasher) HashLibraryFileWithInfo(ctx context.Context, root *os.Root, path string) (string, os.FileInfo, error) {
	f, err := OpenLibraryFile(root, path)
	if err != nil {
		return "", nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("calibre file %q is not a regular file", path)
	}
	if err != nil {
		return "", nil, errors.Join(err, f.Close())
	}
	hash, err := h.hashReadCloser(ctx, f)
	return hash, info, err
}
