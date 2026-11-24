package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/google/uuid"
)

// OpenLibraryAsset opens a seekable file from the published-asset namespace.
func (p *LocalProvider) OpenLibraryAsset(ctx context.Context, key string) (*os.File, int64, error) {
	if err := validateLibraryAssetKey(key); err != nil {
		return nil, 0, err
	}
	return p.OpenObject(ctx, key)
}

// PutUnpublishedLibraryAsset durably writes a copy reserved in the publication
// ledger. The caller holds the intake guard and keeps the asset private until
// this returns successfully. A failed write leaves the copy eligible for the
// same guarded retry or cleanup as an interrupted publication.
func (p *LocalProvider) PutUnpublishedLibraryAsset(ctx context.Context, key string, r io.Reader) error {
	if err := validateLibraryAssetKey(key); err != nil {
		return err
	}
	if r == nil {
		return errors.New("storage: writing unpublished asset requires a reader")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.unlinkLibraryAsset(key); err != nil {
		return err
	}
	if err := p.writeLibraryAsset(ctx, key, r); err != nil {
		return err
	}
	return p.syncLibraryAssetDirectory()
}

func (p *LocalProvider) writeLibraryAsset(ctx context.Context, key string, r io.Reader) (err error) {
	// Exclusive creation refuses any existing link rather than writing to its
	// target. The ledger tracks this name until the copy is published or gone.
	file, err := p.root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, localFileMode)
	if err != nil {
		return fmt.Errorf("storage: creating unpublished library asset: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("storage: closing unpublished library asset: %w", closeErr))
		}
	}()
	if _, err := io.Copy(file, uploadReader{ctx: ctx, reader: r}); err != nil {
		return fmt.Errorf("storage: writing unpublished library asset: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("storage: syncing unpublished library asset: %w", err)
	}
	return nil
}

// RemoveLibraryAsset removes one unpublished or detached library asset. The
// caller may discard its cleanup record only after this succeeds.
func (p *LocalProvider) RemoveLibraryAsset(ctx context.Context, key string) error {
	if err := validateLibraryAssetKey(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.unlinkLibraryAsset(key); err != nil {
		return err
	}
	// Sync even when absent. A previous cleanup may have unlinked the file
	// but been interrupted before syncing the directory.
	return p.syncLibraryAssetDirectory()
}

func (p *LocalProvider) unlinkLibraryAsset(key string) error {
	if err := p.root.Remove(key); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("storage: removing library asset: %w", err)
	}
	return nil
}

func (p *LocalProvider) syncLibraryAssetDirectory() (err error) {
	if runtime.GOOS == "windows" {
		// Windows FlushFileBuffers requires a writable file handle. The
		// asset's own handle was synced before close. Directory handles
		// opened by os.Root do not provide writable file synchronization.
		return nil
	}
	dir, err := p.root.Open(".")
	if err != nil {
		return fmt.Errorf("storage: opening library asset directory: %w", err)
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("storage: closing library asset directory: %w", closeErr))
		}
	}()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("storage: syncing library asset directory: %w", err)
	}
	return nil
}

func validateLibraryAssetKey(key string) error {
	idText, prefixed := strings.CutPrefix(key, "library-asset-")
	idText, suffixed := strings.CutSuffix(idText, ".epub")
	id, err := uuid.Parse(idText)
	if !prefixed || !suffixed || err != nil || id == uuid.Nil || id.String() != idText {
		return ErrInvalidKey
	}
	return nil
}
