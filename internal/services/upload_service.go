package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"
	"unicode"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
	"golang.org/x/sync/semaphore"
)

var (
	// ErrUploadUnavailable reports that private staging is disabled on this server.
	ErrUploadUnavailable = errors.New("upload staging is unavailable")
	// ErrUploadInProgress reports that a transfer or discard already owns the session.
	ErrUploadInProgress = errors.New("an upload operation is in progress")
)

// UploadReservation describes the file the contributor intends to stage.
type UploadReservation struct {
	FileName  string
	SizeBytes int64
	SHA256    string
}

// UploadService stores and checks private uploads and publishes reviewed EPUBs.
// Staging stays on the host while the published assets and their derived
// covers live in the durable stores behind the configured provider boundary.
type UploadService struct {
	sessions       *db.UploadSessionRepository
	staging        storage.UploadStager
	assets         storage.LibraryAssetStore
	covers         storage.GeneratedCoverStore
	assetProvider  storage.Kind
	bus            *eventbus.Bus
	validationWake chan struct{}
	clamdSocket    string
	scanWake       chan struct{}
	coverWake      chan struct{}
	coverWork      *semaphore.Weighted
}

// UploadStores names the three storage roles the EPUB intake uses. Staging
// stays host-local on every deployment; the durable roles follow the
// configured provider.
type UploadStores struct {
	// Staging takes reserved uploads as ephemeral host-local scratch while
	// validation and scanning run. A nil stager disables the intake.
	Staging storage.UploadStager

	// Assets holds published EPUB copies durably: local media on a single
	// host, object storage where hosts keep no durable state. A nil store
	// disables the intake.
	Assets storage.LibraryAssetStore

	// Covers holds the generated cover art derived from published assets:
	// local media on a single host, object storage where hosts keep no
	// durable state. A nil store disables the intake.
	Covers storage.GeneratedCoverStore

	// AssetProvider names the durable backend Assets serves, recorded per
	// copy in the publication ledger. Empty disables the intake.
	AssetProvider storage.Kind
}

// NewUploadService creates the private intake over separate storage roles.
// Every role must be present for the intake to run; any missing role
// disables it. Use [NewLocalUploadService] when one local provider serves
// every role.
func NewUploadService(sessions *db.UploadSessionRepository, stores UploadStores, opts ...Option) *UploadService {
	// Bound concurrent raster decoding across publication and reader requests.
	service := &UploadService{
		sessions:      sessions,
		covers:        stores.Covers,
		assetProvider: stores.AssetProvider,
		coverWork:     semaphore.NewWeighted(2),
	}
	if stores.Staging != nil && stores.Assets != nil && stores.Covers != nil && stores.AssetProvider != "" {
		service.staging = stores.Staging
		service.assets = stores.Assets
		service.validationWake = make(chan struct{}, 1)
		service.coverWake = make(chan struct{}, 1)
	}
	applyOptions(service, opts)
	return service
}

// NewLocalUploadService creates the intake over one local provider serving
// every intake role: ephemeral staging, durable published assets, and
// generated covers. A nil local disables the intake: a typed-nil pointer
// must not enter the role interfaces, where a plain nil check cannot see it.
func NewLocalUploadService(sessions *db.UploadSessionRepository, local *storage.LocalProvider, opts ...Option) *UploadService {
	if local == nil {
		return NewUploadService(sessions, UploadStores{}, opts...)
	}
	return NewUploadService(sessions, UploadStores{
		Staging: local, Assets: local, Covers: local, AssetProvider: storage.KindLocal,
	}, opts...)
}

// IntakeReady reports whether the intake workers (validation, scanning,
// KOReader indexing, cover indexing) have somewhere to run, and whether the
// server can accept uploads at all. The router reports it as the uploads
// capability.
func (s *UploadService) IntakeReady() bool {
	return s.intakeReady()
}

// intakeReady reports whether the intake workers (validation, scanning,
// KOReader indexing, cover indexing) have somewhere to run. Every role is
// wired together today, so any nil role disables the whole intake.
func (s *UploadService) intakeReady() bool {
	return s.staging != nil && s.assets != nil && s.covers != nil && s.assetProvider != ""
}

func (s *UploadService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Reserve creates a retryable private upload session without touching storage.
func (s *UploadService) Reserve(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID, req UploadReservation) (*models.UploadSession, error) {
	if principal == nil {
		return nil, ErrUnauthenticated
	}
	role, _ := principal.LibraryRole(libraryID)
	if !principal.InstanceAdmin && role != models.InvitationRoleContributor && role != models.InvitationRoleLibraryAdmin {
		return nil, ErrForbidden
	}
	owner, err := s.owner(principal, libraryID)
	if err != nil {
		return nil, err
	}
	filename := strings.TrimSpace(req.FileName)
	if len(filename) <= len(".epub") || len(filename) > 255 ||
		!strings.HasSuffix(strings.ToLower(filename), ".epub") ||
		strings.ContainsAny(filename, `/\`) || strings.ContainsFunc(req.FileName, unicode.IsControl) {
		return nil, &ValidationError{Field: "fileName", Message: "must be an EPUB file name up to 255 bytes"}
	}
	if req.SizeBytes < 1 || req.SizeBytes > db.MaxStagedUploadBytes {
		return nil, &ValidationError{Field: "sizeBytes", Message: "must be between 1 byte and 50 MiB"}
	}
	if len(req.SHA256) != sha256.Size*2 {
		return nil, &ValidationError{Field: "sha256", Message: "must be a 64-digit hexadecimal SHA-256 digest"}
	}
	digest, err := hex.DecodeString(req.SHA256)
	if err != nil {
		return nil, &ValidationError{Field: "sha256", Message: "must be a 64-digit hexadecimal SHA-256 digest"}
	}
	return s.sessions.Reserve(ctx, owner, models.UploadSession{
		ID: id.String(), FileName: filename, SizeBytes: req.SizeBytes, SHA256: hex.EncodeToString(digest),
		StorageKey: fmt.Sprintf("intake/%d/%d/%s/ebook", owner.LibraryID, owner.UserID, id),
	})
}

// Get returns staging status for the uploader.
func (s *UploadService) Get(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID) (*models.UploadSession, error) {
	owner, err := s.owner(principal, libraryID)
	if err != nil {
		return nil, err
	}
	return s.sessions.Get(ctx, owner, id.String())
}

// ReviewEdition saves an explicit edition choice for the caller's clean staged upload.
func (s *UploadService) ReviewEdition(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID, choice models.UploadEditionReview) (*models.UploadSession, error) {
	owner, err := s.owner(principal, libraryID)
	if err != nil {
		return nil, err
	}
	return s.sessions.SaveEditionReview(ctx, owner, id.String(), choice)
}

// Stage verifies the full body as it streams to storage. Every valid replay
// restores the expected bytes, even if stored content changed at the same size.
func (s *UploadService) Stage(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID, size int64, body io.Reader) (*models.UploadSession, error) {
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

	// Re-read after registering the operation so a just-completed discard
	// cannot leave this transfer acting on its earlier status.
	session, err = s.sessions.Get(ctx, owner, id.String())
	if err != nil {
		return nil, err
	}
	if session.Status == models.UploadRejected || session.Status == models.UploadPublished {
		return nil, db.ErrDuplicate
	}
	if size >= 0 && size != session.SizeBytes {
		return nil, uploadSizeMismatch()
	}
	reader := &verifiedUploadBody{
		source: io.LimitedReader{R: body, N: session.SizeBytes + 1},
		digest: sha256.New(), expected: session.SHA256,
	}
	if err := s.staging.ClearUploadScratch(ctx, session.StorageKey); err != nil {
		return nil, fmt.Errorf("clearing abandoned transfer scratch: %w", err)
	}
	// Put renames its temporary file only after the reader verifies the body.
	// A failed replay leaves any previous staged object intact.
	if _, err := s.staging.Put(ctx, session.StorageKey, reader, storage.PutOptions{}); err != nil {
		return nil, fmt.Errorf("staging ebook: %w", err)
	}
	session, err = s.sessions.MarkUploaded(ctx, owner, id.String())
	if err == nil {
		// Release the object before waking the worker so this transfer does
		// not make its own validation wait for the periodic retry.
		_ = release()
		if session.EPUBMetadata == nil {
			select {
			case s.validationWake <- struct{}{}:
			default:
			}
		} else if session.ScanStatus == "" {
			s.wakeScan()
		}
	}
	return session, err
}

// Discard rejects the session before removing its bytes and frees its reservation
// only after storage confirms deletion. Repeating a failed discard is safe.
func (s *UploadService) Discard(ctx context.Context, principal *AuthPrincipal, libraryID int64, id uuid.UUID) error {
	owner, err := s.owner(principal, libraryID)
	if err != nil {
		return err
	}
	session, err := s.sessions.Get(ctx, owner, id.String())
	if err != nil {
		return err
	}
	release, err := s.lockStage(ctx, session.StorageKey)
	if err != nil {
		return err
	}
	defer func() { _ = release() }()

	session, err = s.sessions.Reject(ctx, owner, id.String())
	if err != nil {
		return err
	}
	if session.DiscardedAt != nil {
		return nil
	}
	if err := s.staging.RemoveUploadStage(ctx, session.StorageKey); err != nil {
		return fmt.Errorf("discarding staged ebook: %w", err)
	}
	return s.sessions.MarkDiscarded(ctx, owner, id.String())
}

// Cleanup clears abandoned scratch and removes rejected objects and objects
// whose uploader can no longer write to their library. It also scrubs erased
// uploader attribution. Failed removals remain charged and can be retried.
func (s *UploadService) Cleanup(ctx context.Context) (_ int64, err error) {
	if s.staging == nil {
		return 0, s.sessions.ScrubErasedEPUBAttribution(ctx)
	}
	defer func() { err = errors.Join(err, s.staging.CleanupUploadLocks(ctx)) }()
	stages, stageErr := cleanupUploadObjects(ctx, s.sessions.CleanupKeys, s.cleanupStage)
	assets, assetErr := cleanupUploadObjects(ctx, s.sessions.CleanupEPUBAssetIDs, s.cleanupEPUBAsset)
	return stages + assets, errors.Join(stageErr, assetErr, s.sessions.ScrubErasedEPUBAttribution(ctx))
}

func cleanupUploadObjects(ctx context.Context, keysAfter func(context.Context, string) ([]string, error), cleanup func(context.Context, string) (bool, error)) (int64, error) {
	var count int64
	var failures []error
	after := ""
	for {
		keys, err := keysAfter(ctx, after)
		if err != nil || len(keys) == 0 {
			return count, errors.Join(append(failures, err)...)
		}
		for _, key := range keys {
			if err := ctx.Err(); err != nil {
				return count, errors.Join(append(failures, err)...)
			}
			cleaned, err := cleanup(ctx, key)
			if cleaned {
				count++
			}
			if err != nil {
				failures = append(failures, err)
			}
		}
		after = keys[len(keys)-1]
	}
}

func (s *UploadService) cleanupStage(ctx context.Context, key string) (bool, error) {
	release, err := s.lockStage(ctx, key)
	if errors.Is(err, ErrUploadInProgress) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = release() }()

	claimed, err := s.sessions.ClaimCleanup(ctx, key)
	if err != nil {
		return false, err
	}
	if !claimed {
		return false, s.staging.ClearUploadScratch(ctx, key)
	}
	if err := s.staging.RemoveUploadStage(ctx, key); err != nil {
		return false, err
	}
	if err := s.sessions.FinishCleanup(ctx, key); err != nil {
		return false, err
	}
	return true, nil
}

func (s *UploadService) lockStage(ctx context.Context, key string) (func() error, error) {
	release, err := s.staging.TryLockUploadStage(ctx, key)
	if errors.Is(err, storage.ErrUploadStageBusy) {
		return nil, ErrUploadInProgress
	}
	return release, err
}

func (s *UploadService) owner(principal *AuthPrincipal, libraryID int64) (db.UploadOwner, error) {
	if principal == nil {
		return db.UploadOwner{}, ErrUnauthenticated
	}
	if s.staging == nil {
		return db.UploadOwner{}, ErrUploadUnavailable
	}
	return db.UploadOwner{LibraryID: libraryID, UserID: principal.User.ID, SessionID: principal.Session.ID}, nil
}

// processUploadQueue walks a durable queue in storage-key order. Item failures
// leave work queued for the next pass and let the current pass continue.
func processUploadQueue(ctx context.Context, keysAfter func(context.Context, string) ([]string, error), process func(context.Context, string) error) error {
	after := ""
	var firstErr error
	for ctx.Err() == nil {
		keys, err := keysAfter(ctx, after)
		if err != nil || len(keys) == 0 {
			return errors.Join(firstErr, err)
		}
		for _, key := range keys {
			if ctx.Err() != nil {
				break
			}
			if err := process(ctx, key); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		after = keys[len(keys)-1]
	}
	return errors.Join(firstErr, ctx.Err())
}

// A checksum or length error is reported before Put sees EOF, so the local
// provider cannot commit the temporary file on a partial or corrupt transfer.
type verifiedUploadBody struct {
	source   io.LimitedReader
	digest   hash.Hash
	expected string
}

func (r *verifiedUploadBody) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	_, _ = r.digest.Write(p[:n])
	switch {
	case r.source.N == 0, errors.Is(err, io.ErrUnexpectedEOF):
		return n, uploadSizeMismatch()
	case err != io.EOF:
		return n, err
	case r.source.N != 1:
		return n, uploadSizeMismatch()
	case hex.EncodeToString(r.digest.Sum(nil)) != r.expected:
		return n, &ValidationError{Field: "sha256", Message: "uploaded bytes did not match the reserved digest"}
	default:
		return n, io.EOF
	}
}

func uploadSizeMismatch() error {
	return &ValidationError{Field: "sizeBytes", Message: "uploaded bytes did not match the reserved size"}
}
