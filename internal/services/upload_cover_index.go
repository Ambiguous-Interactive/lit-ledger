package services

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func (s *UploadService) indexPendingEPUBCovers(ctx context.Context) error {
	return errors.Join(
		processUploadQueue(ctx, s.sessions.PendingEPUBCoverIDs, s.indexPublishedEPUBCover),
		processUploadQueue(ctx, s.sessions.PendingGeneratedEPUBCoverIDs, s.generateEPUBCover),
		processUploadQueue(ctx, s.sessions.OrphanedGeneratedEPUBCoverIDs, s.cleanupGeneratedEPUBCover),
	)
}

func (s *UploadService) wakeEPUBCovers() {
	select {
	case s.coverWake <- struct{}{}:
	default:
	}
}

func (s *UploadService) indexPublishedEPUBCover(ctx context.Context, id string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("indexing cover for legacy EPUB %s: %w", id, err)
		}
	}()
	media, err := s.sessions.GetPendingEPUBCover(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	coverPaths, err := s.readLegacyEPUBCover(ctx, media)
	if err != nil {
		return err
	}
	return s.sessions.FinishEPUBCoverIndex(ctx, id, media, coverPaths)
}

func (s *UploadService) readLegacyEPUBCover(ctx context.Context, media db.PublishedEPUBMedia) (db.EPUBCoverPaths, error) {
	file, media, err := s.openPublishedEPUBMedia(ctx, media, nil)
	if err != nil {
		return db.EPUBCoverPaths{}, fmt.Errorf("opening library EPUB: %w", err)
	}
	defer func() { _ = file.Close() }()
	if err := verifyPublishedEPUB(ctx, file, media, io.Discard); err != nil {
		return db.EPUBCoverPaths{}, err
	}
	if err := s.coverWork.Acquire(ctx, 1); err != nil {
		return db.EPUBCoverPaths{}, err
	}
	defer s.coverWork.Release(1)
	coverPaths, err := publishedEPUBCoverPaths(ctx, file, media.SizeBytes)
	if err != nil {
		return db.EPUBCoverPaths{}, fmt.Errorf("reading embedded cover: %w", err)
	}
	return coverPaths, nil
}
