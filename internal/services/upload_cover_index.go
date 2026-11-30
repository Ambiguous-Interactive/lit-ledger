package services

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/wallstop/lit-ledger/internal/db"
)

func (s *UploadService) indexPendingEPUBCovers(ctx context.Context) error {
	return processUploadQueue(ctx, s.sessions.PendingEPUBCoverIDs, s.indexPublishedEPUBCover)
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
	coverPath, err := s.readLegacyEPUBCover(ctx, media)
	if err != nil {
		return err
	}
	return s.sessions.FinishEPUBCoverIndex(ctx, id, media, coverPath)
}

func (s *UploadService) readLegacyEPUBCover(ctx context.Context, media db.PublishedEPUBMedia) (string, error) {
	file, media, err := s.openPublishedEPUBMedia(ctx, media, nil)
	if err != nil {
		return "", fmt.Errorf("opening library EPUB: %w", err)
	}
	defer func() { _ = file.Close() }()
	if err := verifyPublishedEPUB(ctx, file, media, io.Discard); err != nil {
		return "", err
	}
	if err := s.coverWork.Acquire(ctx, 1); err != nil {
		return "", err
	}
	defer s.coverWork.Release(1)
	coverPath, err := publishedEPUBCoverPath(ctx, file, media.SizeBytes)
	if err != nil {
		return "", fmt.Errorf("reading embedded cover: %w", err)
	}
	return coverPath, nil
}
