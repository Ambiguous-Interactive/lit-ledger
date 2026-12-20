package storage

import (
	"context"
	"io"
	"os"

	"github.com/google/uuid"
)

// GeneratedCoverStore is the durable store for the derived cover JPEGs the
// catalog advertises for published EPUBs that carry no usable embedded art.
// Covers follow the configured provider like the published assets they
// decorate: local media on a single host, object storage on a deployment
// whose hosts keep no durable state.
type GeneratedCoverStore interface {
	Provider

	// TryLockGeneratedEPUBCover serializes writes, reads and cleanup for one
	// derived cover. It returns [ErrUploadStageBusy] when another operation
	// holds the lock; a successful lock must be released.
	TryLockGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (func() error, error)

	// WriteGeneratedEPUBCover commits a JPEG atomically before the catalog may
	// advertise it.
	WriteGeneratedEPUBCover(ctx context.Context, id uuid.UUID, r io.Reader) error

	// OpenGeneratedEPUBCover opens the derived JPEG after the caller verifies
	// catalog access. The caller closes the file.
	OpenGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (*os.File, int64, error)

	// RemoveGeneratedEPUBCover durably removes a derived JPEG before
	// forgetting ownership.
	RemoveGeneratedEPUBCover(ctx context.Context, id uuid.UUID) error
}

var (
	_ GeneratedCoverStore = (*LocalProvider)(nil)
)

// generatedEPUBCoverKey names one derived cover object.
func generatedEPUBCoverKey(id uuid.UUID) string {
	return "library-cover-" + id.String() + ".jpg"
}

// generatedEPUBCoverLockKey names the per-cover mutual-exclusion object. It
// shares the cover's UUID namespace but never collides with the JPEG key.
func generatedEPUBCoverLockKey(id uuid.UUID) string {
	return "library-cover-lock-" + id.String()
}
