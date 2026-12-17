package storage

import (
	"context"
	"io"
	"os"

	"github.com/google/uuid"
)

func generatedEPUBCoverKey(id uuid.UUID) string {
	return "library-cover-" + id.String() + ".jpg"
}

// TryLockGeneratedEPUBCover serializes writes and cleanup for one derived cover.
func (p *LocalProvider) TryLockGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (func() error, error) {
	return p.tryLockUploadObject(ctx, generatedEPUBCoverKey(id))
}

// WriteGeneratedEPUBCover commits a JPEG atomically before the catalog may advertise it.
func (p *LocalProvider) WriteGeneratedEPUBCover(ctx context.Context, id uuid.UUID, r io.Reader) error {
	if _, err := p.Put(ctx, generatedEPUBCoverKey(id), r, PutOptions{ContentType: "image/jpeg"}); err != nil {
		return err
	}
	return p.syncLibraryAssetDirectory()
}

// OpenGeneratedEPUBCover opens the derived JPEG after the caller verifies catalog access.
func (p *LocalProvider) OpenGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (*os.File, int64, error) {
	return p.OpenObject(ctx, generatedEPUBCoverKey(id))
}

// RemoveGeneratedEPUBCover durably unlinks a derived JPEG before forgetting ownership.
func (p *LocalProvider) RemoveGeneratedEPUBCover(ctx context.Context, id uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.unlinkLibraryAsset(generatedEPUBCoverKey(id)); err != nil {
		return err
	}
	return p.syncLibraryAssetDirectory()
}
