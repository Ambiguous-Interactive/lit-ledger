package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// libraryAssetContentType is the media type every published library asset
// carries. The publication ledger's content_type CHECK admits only this
// value.
const libraryAssetContentType = "application/epub+zip"

// S3LibraryAssetStore serves the durable published-asset contract from S3.
// Writes stream straight through the provider's Put; reads download the
// object to a task-local scratch file so EPUB parsing and the download
// response keep the seekable-file contract the intake was built on.
//
// Scratch bytes are copies on their way to a reader, never the durable
// original: the object in the bucket is authoritative, and a discarded
// scratch file costs only a re-download.
type S3LibraryAssetStore struct {
	*S3Provider
}

var _ LibraryAssetStore = (*S3LibraryAssetStore)(nil)

// NewS3LibraryAssetStore adapts the given S3 provider to
// [LibraryAssetStore].
func NewS3LibraryAssetStore(provider *S3Provider) *S3LibraryAssetStore {
	return &S3LibraryAssetStore{S3Provider: provider}
}

// PutUnpublishedLibraryAsset durably writes a copy reserved in the publication
// ledger. The caller holds the intake guard and keeps the asset private until
// this returns successfully. S3's completed Put is the single visible version
// of the key, so a guarded retry replaces a partial copy the same way the
// local provider reaches by unlinking first.
func (s *S3LibraryAssetStore) PutUnpublishedLibraryAsset(ctx context.Context, key string, r io.Reader) error {
	if err := validateLibraryAssetKey(key); err != nil {
		return err
	}
	if r == nil {
		return errors.New("storage: writing unpublished asset requires a reader")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.S3Provider.Put(ctx, key, r, PutOptions{ContentType: libraryAssetContentType})
	return err
}

// OpenLibraryAsset downloads the published asset to a task-local scratch file
// and opens it for reading. The caller closes the file.
func (s *S3LibraryAssetStore) OpenLibraryAsset(ctx context.Context, key string) (*os.File, int64, error) {
	if err := validateLibraryAssetKey(key); err != nil {
		return nil, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	body, err := s.S3Provider.Get(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = body.Close() }()

	scratch, err := newLibraryAssetScratch()
	if err != nil {
		return nil, 0, fmt.Errorf("storage: creating asset scratch file: %w", err)
	}
	size, copyErr := io.Copy(scratch, body)
	closeErr := scratch.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(scratch.Name())
		return nil, 0, fmt.Errorf("storage: receiving published asset: %w", errors.Join(copyErr, closeErr))
	}
	file, err := openLibraryAssetScratch(scratch.Name())
	if err != nil {
		_ = os.Remove(scratch.Name())
		return nil, 0, err
	}
	return file, size, nil
}

// RemoveLibraryAsset removes the published asset. The caller may discard its
// cleanup record only after this succeeds.
func (s *S3LibraryAssetStore) RemoveLibraryAsset(ctx context.Context, key string) error {
	if err := validateLibraryAssetKey(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.S3Provider.Delete(ctx, key)
}

// libraryAssetScratchPattern names downloaded-asset scratch files in the
// process temporary directory.
const libraryAssetScratchPattern = "litledger-s3-asset-*"

// libraryAssetScratchTTL bounds how long a scratch name may outlive its read.
// A published asset is at most 50 MiB, so a live download finishes in minutes;
// an older name belongs to a reader whose unlink the platform refused.
const libraryAssetScratchTTL = time.Hour

// newLibraryAssetScratch claims scratch for one download, first reaping
// leftovers from downloads a replaced process never finished, so retention is
// bounded by the TTL on every platform rather than by whether this host
// happens to refuse unlinks.
func newLibraryAssetScratch() (*os.File, error) {
	sweepLibraryAssetScratch(os.TempDir())
	return os.CreateTemp("", libraryAssetScratchPattern)
}

// openLibraryAssetScratch reopens a finished scratch file for reading and
// drops its name where the platform allows. POSIX unlinks an open file, so
// the bytes vanish when the caller closes the handle. Windows refuses to
// unlink an open file, so the name survives until the sweep that runs before
// the next open reaps expired leftovers.
func openLibraryAssetScratch(name string) (*os.File, error) {
	// name is the os.CreateTemp path this call chain just wrote; it never
	// carries caller input.
	file, err := os.Open(name) //#nosec G304 -- task-local scratch path from os.CreateTemp, not user input
	if err != nil {
		return nil, fmt.Errorf("storage: reopening asset scratch file: %w", err)
	}
	if err := os.Remove(name); err != nil {
		sweepLibraryAssetScratch(filepath.Dir(name))
	}
	return file, nil
}

// sweepLibraryAssetScratch removes leftover asset scratch names older than
// [libraryAssetScratchTTL]. Best effort: a missed leftover is reaped by a
// later sweep, and a task replacement clears the directory outright.
func sweepLibraryAssetScratch(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := strings.TrimSuffix(libraryAssetScratchPattern, "*")
	cutoff := time.Now().Add(-libraryAssetScratchTTL)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, entry.Name()))
	}
}
