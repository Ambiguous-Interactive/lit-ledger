package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/koreader"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
)

// ErrPublicationBytesChanged asks the uploader to restore the reserved file.
var ErrPublicationBytesChanged = errors.New("staged bytes changed or are missing. Resend the reserved EPUB with the same upload ID")

// PublishEPUB copies the reviewed bytes to a library-owned object and attaches
// them to the selected edition only after the private copy is verified.
func (s *UploadService) PublishEPUB(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID, expected *models.UploadEditionReview) (*models.LibraryEPUBAsset, error) {
	owner, err := s.owner(principal, libraryID)
	if err != nil {
		return nil, err
	}
	session, err := s.sessions.Get(ctx, owner, id.String())
	if err != nil {
		return nil, err
	}
	release, err := s.lockStage(ctx, session.StorageKey)
	if err != nil {
		return nil, err
	}
	defer func() { _ = release() }()

	prepared, err := s.sessions.PrepareEPUBPublication(ctx, owner, id.String(), uuid.NewString(), string(s.assetProvider), expected)
	if err != nil {
		return nil, err
	}
	if prepared.Asset.PublishedAt != nil {
		return prepared.Asset, nil
	}
	document, err := s.copyEPUBForPublication(ctx, &prepared)
	if err != nil {
		return nil, err
	}
	asset, err := s.sessions.FinishEPUBPublication(ctx, owner, prepared, document)
	if err != nil {
		return nil, err
	}
	if prepared.CoverPaths == (db.EPUBCoverPaths{}) {
		s.wakeEPUBCovers()
	}
	s.publishEPUBCatalogChange(ctx)
	return asset, nil
}

func (s *UploadService) publishEPUBCatalogChange(ctx context.Context) {
	if s.bus != nil {
		// The shared topic can refresh catalog views without exposing book or
		// attachment identifiers to subscribers from other libraries.
		s.bus.Publish(ctx, eventbus.MustNewEvent(
			eventbus.TopicBooks,
			eventbus.ActionUpdated,
			eventbus.WithInvalidate([]string{"books"}),
		))
	}
}

func (s *UploadService) copyEPUBForPublication(ctx context.Context, prepared *db.EPUBPublication) (string, error) {
	file, size, err := s.staging.OpenObject(ctx, prepared.Upload.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return "", ErrPublicationBytesChanged
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	if size != prepared.Upload.SizeBytes || size > db.MaxStagedUploadBytes {
		return "", ErrPublicationBytesChanged
	}
	verified := &verifiedUploadBody{
		source: io.LimitedReader{R: file, N: size + 1},
		digest: sha256.New(), expected: prepared.Upload.SHA256,
	}
	sampler := koreader.NewDocumentSampler()
	if err := s.assets.PutUnpublishedLibraryAsset(ctx, prepared.Asset.StorageKey, io.TeeReader(verified, sampler)); err != nil {
		var mismatch *ValidationError
		if errors.As(err, &mismatch) {
			return "", ErrPublicationBytesChanged
		}
		return "", fmt.Errorf("copying library EPUB: %w", err)
	}
	if err := s.coverWork.Acquire(ctx, 1); err != nil {
		return "", err
	}
	defer s.coverWork.Release(1)
	coverSource, coverSize, err := s.assets.OpenLibraryAsset(ctx, prepared.Asset.StorageKey)
	if err != nil {
		return "", fmt.Errorf("opening verified library EPUB: %w", err)
	}
	defer func() { _ = coverSource.Close() }()
	if coverSize != size {
		return "", ErrPublicationBytesChanged
	}
	paths, art, err := publishedEPUBCoverArt(ctx, coverSource, coverSize)
	if err != nil {
		return "", fmt.Errorf("reading library EPUB cover: %w", err)
	}
	prepared.CoverPaths = paths
	prepared.CoverSHA256 = servedCoverDigest(art)
	if err != nil {
		return "", fmt.Errorf("reading library EPUB cover: %w", err)
	}
	return sampler.Digest(), nil
}

// ListPublishedEPUBs lists attachments of an authorized book.
func (s *UploadService) ListPublishedEPUBs(ctx context.Context, principal *AuthPrincipal, bookID int64) ([]models.LibraryEPUBAsset, error) {
	if principal == nil {
		return nil, ErrUnauthenticated
	}
	return s.sessions.ListPublishedEPUBs(ctx, bookID, principal.User.ID)
}

// RemovePublishedEPUB removes a copy from the catalog for all library readers.
func (s *UploadService) RemovePublishedEPUB(ctx context.Context, principal *AuthPrincipal, id uuid.UUID) error {
	if principal == nil {
		return ErrUnauthenticated
	}
	if err := s.sessions.RemovePublishedEPUB(ctx, id.String(), principal.User.ID, principal.Session.ID); err != nil {
		return err
	}
	s.wakeEPUBCovers()
	s.publishEPUBCatalogChange(ctx)
	return nil
}

// OpenPublishedEPUB opens a clean library asset after checking current reader access.
// The caller closes the returned file.
func (s *UploadService) OpenPublishedEPUB(ctx context.Context, principal *AuthPrincipal, id uuid.UUID) (*os.File, db.PublishedEPUBMedia, error) {
	if principal == nil {
		return nil, db.PublishedEPUBMedia{}, ErrUnauthenticated
	}
	media, err := s.sessions.GetPublishedEPUBMedia(ctx, id.String(), principal.User.ID)
	return s.openPublishedEPUBMedia(ctx, media, err)
}

// OpenOPDSEPUB opens a published copy within the credential's library scope.
func (s *UploadService) OpenOPDSEPUB(ctx context.Context, access db.OPDSAccess, id uuid.UUID) (*os.File, db.PublishedEPUBMedia, error) {
	media, err := s.sessions.GetOPDSPublishedEPUBMedia(ctx, id.String(), access)
	return s.openPublishedEPUBMedia(ctx, media, err)
}

func (s *UploadService) openPublishedEPUBMedia(ctx context.Context, media db.PublishedEPUBMedia, err error) (*os.File, db.PublishedEPUBMedia, error) {
	if err != nil {
		return nil, db.PublishedEPUBMedia{}, err
	}
	if s.assets == nil {
		return nil, db.PublishedEPUBMedia{}, ErrUploadUnavailable
	}
	file, size, err := s.assets.OpenLibraryAsset(ctx, media.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, db.PublishedEPUBMedia{}, db.ErrNotFound
	}
	if err != nil {
		return nil, db.PublishedEPUBMedia{}, err
	}
	if size != media.SizeBytes {
		_ = file.Close()
		return nil, db.PublishedEPUBMedia{}, db.ErrNotFound
	}
	return file, media, nil
}

// VerifiedKOReaderDocument samples an opened legacy EPUB while verifying its
// size and SHA-256 against the catalog. The file's read position is unchanged.
func VerifiedKOReaderDocument(ctx context.Context, file io.ReaderAt, media db.PublishedEPUBMedia) (string, error) {
	sampler := koreader.NewDocumentSampler()
	if err := verifyPublishedEPUB(ctx, file, media, sampler); err != nil {
		return "", err
	}
	return sampler.Digest(), nil
}

func verifyPublishedEPUB(ctx context.Context, file io.ReaderAt, media db.PublishedEPUBMedia, dest io.Writer) error {
	if media.SizeBytes <= 0 || media.SizeBytes > db.MaxStagedUploadBytes {
		return db.ErrNotFound
	}
	limit := media.SizeBytes + 1
	verified := &verifiedUploadBody{
		source: io.LimitedReader{
			R: uploadChecksumReader{ctx: ctx, reader: io.NewSectionReader(file, 0, limit)},
			N: limit,
		},
		digest: sha256.New(), expected: media.SHA256,
	}
	if _, err := io.Copy(dest, verified); err != nil {
		var mismatch *ValidationError
		if errors.As(err, &mismatch) {
			return fmt.Errorf("published EPUB byte verification failed: %w", db.ErrNotFound)
		}
		return fmt.Errorf("verifying published EPUB checksum: %w", err)
	}
	return nil
}

func (s *UploadService) indexPendingKOReaderEPUBs(ctx context.Context) error {
	return processUploadQueue(ctx, s.sessions.UnindexedKOReaderEPUBIDs, s.indexPublishedKOReaderEPUB)
}

func (s *UploadService) indexPublishedKOReaderEPUB(ctx context.Context, id string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("indexing legacy EPUB %s: %w", id, err)
		}
	}()
	media, err := s.sessions.GetUnindexedKOReaderEPUB(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	file, media, err := s.openPublishedEPUBMedia(ctx, media, nil)
	if err != nil {
		return fmt.Errorf("opening unindexed library EPUB: %w", err)
	}
	defer func() { _ = file.Close() }()
	document, err := VerifiedKOReaderDocument(ctx, file, media)
	if err != nil {
		return err
	}
	return s.sessions.IndexKOReaderEPUB(ctx, id, media, document)
}

func (s *UploadService) cleanupEPUBAsset(ctx context.Context, id string) (bool, error) {
	asset, err := s.sessions.GetCleanupEPUBAsset(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if asset.IntakeKey != "" {
		release, err := s.lockStage(ctx, asset.IntakeKey)
		if errors.Is(err, ErrUploadInProgress) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		defer func() { _ = release() }()
		asset, err = s.sessions.GetCleanupEPUBAsset(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	if err := s.assets.RemoveLibraryAsset(ctx, asset.StorageKey); err != nil {
		return false, err
	}
	if err := s.sessions.FinishCleanupEPUBAsset(ctx, id); err != nil {
		return false, err
	}
	return true, nil
}
