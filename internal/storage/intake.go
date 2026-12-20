package storage

import (
	"context"
	"io"
	"os"
)

// UploadStager is the host-local staging half of the EPUB intake. Reserved
// uploads land here as ephemeral scratch while validation and malware
// scanning run, and every operation on one stage serializes through its
// per-stage lock.
//
// Scratch is not durable storage: staged bytes are copies on their way to a
// [LibraryAssetStore] or back to the uploader. Validation inspects seekable
// files and an interrupted stage must leave no billed object behind, so
// staging has no remote counterpart and stays on the host running the intake.
type UploadStager interface {
	Provider

	// OpenObject opens a staged object as a seekable file and reports its
	// size. The caller closes the file.
	OpenObject(ctx context.Context, key string) (*os.File, int64, error)

	// ClearUploadScratch removes partial scratch left by an interrupted
	// transfer of the stage. Absent scratch is not an error.
	ClearUploadScratch(ctx context.Context, key string) error

	// RemoveUploadStage removes the stage's object and scratch.
	RemoveUploadStage(ctx context.Context, key string) error

	// TryLockUploadStage coordinates operations for one stage across servers
	// sharing the local root. It returns [ErrUploadStageBusy] when another
	// operation holds the lock; a successful lock must be released.
	TryLockUploadStage(ctx context.Context, key string) (func() error, error)

	// CleanupUploadLocks removes unused lock files left by interrupted
	// processes. Active locks stay in place.
	CleanupUploadLocks(ctx context.Context) error
}

// LibraryAssetStore is the durable store for published library assets: the
// EPUB copies readers download, verified during publication and addressed by
// their catalog storage key. Unlike staging, these bytes must survive process
// replacement, so the store is whatever the configured [Provider] holds —
// local media for a single-host server, object storage for a deployment
// whose hosts keep no durable state.
type LibraryAssetStore interface {
	Provider

	// PutUnpublishedLibraryAsset durably writes a copy reserved in the
	// publication ledger. The caller holds the intake guard and keeps the
	// asset private until this returns successfully. A failed write leaves
	// the copy eligible for the same guarded retry or cleanup as an
	// interrupted publication.
	PutUnpublishedLibraryAsset(ctx context.Context, key string, r io.Reader) error

	// OpenLibraryAsset opens a published asset as a seekable file and
	// reports its size. The caller closes the file.
	OpenLibraryAsset(ctx context.Context, key string) (*os.File, int64, error)

	// RemoveLibraryAsset removes one unpublished or detached library asset.
	// The caller may discard its cleanup record only after this succeeds.
	RemoveLibraryAsset(ctx context.Context, key string) error
}

var (
	_ UploadStager      = (*LocalProvider)(nil)
	_ LibraryAssetStore = (*LocalProvider)(nil)
)
