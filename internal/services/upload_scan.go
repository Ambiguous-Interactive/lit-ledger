package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

// WithClamAV enables scans through the configured local clamd socket.
// Configure it before serving requests or starting the workers.
func (s *UploadService) WithClamAV(socket string) *UploadService {
	if socket != "" && s.staging != nil {
		s.clamdSocket = socket
		s.scanWake = make(chan struct{}, 1)
	}
	return s
}

func (s *UploadService) wakeScan() {
	select {
	case s.scanWake <- struct{}{}:
	default:
	}
}

// scanPending uses the same storage cursor and object guard as validation.
// A crashed worker leaves scanning rows in the queue.
func (s *UploadService) scanPending(ctx context.Context, retry bool) error {
	return processUploadQueue(ctx, func(ctx context.Context, after string) ([]string, error) {
		return s.sessions.ScanKeys(ctx, after, retry)
	}, func(ctx context.Context, key string) error {
		return s.scanUpload(ctx, key, retry)
	})
}

func (s *UploadService) scanUpload(ctx context.Context, key string, retry bool) error {
	release, err := s.lockStage(ctx, key)
	if errors.Is(err, ErrUploadInProgress) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	session, err := s.sessions.StartScan(ctx, key, retry)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	verdict, scanErr := s.scanStagedBytes(ctx, session)
	var invalid *ValidationError
	mismatch := errors.As(scanErr, &invalid)
	if mismatch {
		scanErr = nil
	} else if scanErr != nil {
		verdict = models.UploadScanFailed
	}
	err = s.sessions.FinishScan(ctx, key, verdict, mismatch)
	return errors.Join(scanErr, err)
}

func (s *UploadService) scanStagedBytes(ctx context.Context, session *models.UploadSession) (models.UploadScanStatus, error) {
	file, size, err := s.staging.OpenObject(ctx, session.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return "", uploadSizeMismatch()
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	if size != session.SizeBytes || size > db.MaxStagedUploadBytes {
		return "", uploadSizeMismatch()
	}
	body := &verifiedUploadBody{
		source: io.LimitedReader{R: uploadChecksumReader{ctx: ctx, reader: file}, N: size + 1},
		digest: sha256.New(), expected: session.SHA256,
	}
	verdict, err := scanWithClamd(ctx, s.clamdSocket, body)
	if err != nil {
		return "", fmt.Errorf("scanning staged EPUB: %w", err)
	}
	return verdict, nil
}
