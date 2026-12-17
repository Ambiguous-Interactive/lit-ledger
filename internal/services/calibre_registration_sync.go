package services

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

var (
	errCalibreRegistrationChanged = errors.New("calibre registration changed during sync")
	errCalibreRegistrationRemoved = errors.New("calibre registration removed during sync")
)

type calibreRegistration struct {
	mu   sync.Mutex
	refs int // Protected by CalibreSyncService.syncMu.
	run  *calibreSyncRun
}

type calibreSyncRun struct {
	registration        *calibreRegistration
	library             *models.CalibreLibrary
	log                 *models.CalibreSyncLog
	invalidated         error              // Protected by registration.mu.
	cancelFileMatching  context.CancelFunc // Protected by registration.mu.
	releaseFileMatching func()             // Protected by registration.mu.
	fileMatches         calibreSyncFileMatches
}

// retainCalibreRegistration keeps registration edits and publication ordered
// per library while Calibre reads take place outside the critical section.
func (s *CalibreSyncService) retainCalibreRegistration(id int64) *calibreRegistration {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	registration := s.registrations[id]
	if registration == nil {
		registration = &calibreRegistration{}
		s.registrations[id] = registration
	}
	registration.refs++
	return registration
}

func (s *CalibreSyncService) releaseCalibreRegistration(id int64, registration *calibreRegistration) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	registration.refs--
	if registration.refs == 0 {
		delete(s.registrations, id)
	}
}

func (s *CalibreSyncService) beginCalibreSync(ctx context.Context, id int64) (*calibreSyncRun, error) {
	registration := s.retainCalibreRegistration(id)
	registration.mu.Lock()
	defer registration.mu.Unlock()
	var run *calibreSyncRun
	defer func() {
		if run == nil {
			s.releaseCalibreRegistration(id, registration)
		}
	}()
	if registration.run != nil {
		return nil, ErrSyncAlreadyRunning
	}
	library, err := s.calibreRepo.GetLibrary(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("getting calibre library %d: %w", id, err)
	}
	log := &models.CalibreSyncLog{LibraryID: id, Status: "running", StartedAt: models.Now()}
	if _, err := s.calibreRepo.CreateSyncLog(ctx, log); err != nil {
		return nil, fmt.Errorf("creating sync log: %w", err)
	}
	run = &calibreSyncRun{registration: registration, library: library, log: log}
	registration.run = run
	s.publishCalibreSyncStarted(ctx, log)
	return run, nil
}

func (run *calibreSyncRun) publish(ctx context.Context, write func() error) error {
	run.registration.mu.Lock()
	defer run.registration.mu.Unlock()
	if run.invalidated != nil {
		return run.invalidated
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return write()
}

func (run *calibreSyncRun) acquireFileMatching(ctx context.Context, repo *db.CalibreRepository) error {
	mu := &run.registration.mu
	mu.Lock()
	if run.invalidated != nil || run.releaseFileMatching != nil {
		err := run.invalidated
		mu.Unlock()
		return err
	}
	waitCtx, cancel := context.WithCancel(ctx)
	run.cancelFileMatching = cancel
	mu.Unlock()

	release, err := repo.LockFileMatching(waitCtx, run.library.OwnerLibraryID)
	cancel()

	mu.Lock()
	defer mu.Unlock()
	run.cancelFileMatching = nil
	if run.invalidated != nil {
		if release != nil {
			release()
		}
		return run.invalidated
	}
	run.releaseFileMatching = release
	return err
}

// stopFileMatchingLocked is called with registration.mu held, after the run
// can no longer publish. An invalidated reader may still be unwinding.
func (run *calibreSyncRun) stopFileMatchingLocked() {
	if run.cancelFileMatching != nil {
		run.cancelFileMatching()
	}
	if run.releaseFileMatching != nil {
		run.releaseFileMatching()
		run.releaseFileMatching = nil
	}
}

// updateCalibreRegistration edits a row while the caller holds registration.mu.
func (s *CalibreSyncService) updateCalibreRegistration(ctx context.Context, registration *calibreRegistration, id int64, edit func(*models.CalibreLibrary) *models.CalibreLibrary) (*models.CalibreLibrary, error) {
	current, err := s.calibreRepo.GetLibrary(ctx, id)
	if err != nil {
		return nil, err
	}
	library := edit(current)
	if library.OwnerLibraryID == 0 {
		library.OwnerLibraryID = current.OwnerLibraryID
	}
	library.LastSyncAt = current.LastSyncAt
	if err := s.calibreRepo.UpdateLibrary(ctx, library); err != nil {
		return nil, err
	}
	if run := registration.run; run != nil &&
		(library.LibraryPath != run.library.LibraryPath || library.OwnerLibraryID != run.library.OwnerLibraryID || library.IsActive != run.library.IsActive) {
		run.invalidated = errCalibreRegistrationChanged
		run.stopFileMatchingLocked()
	}
	return library, nil
}

func (s *CalibreSyncService) removeCalibreRegistration(ctx context.Context, id int64) error {
	registration := s.retainCalibreRegistration(id)
	defer s.releaseCalibreRegistration(id, registration)
	registration.mu.Lock()
	defer registration.mu.Unlock()
	if err := s.calibreRepo.DeleteLibrary(ctx, id); err != nil {
		return err
	}
	if run := registration.run; run != nil {
		run.invalidated = errCalibreRegistrationRemoved
		run.stopFileMatchingLocked()
		registration.run = nil
		s.publishSyncEvent(ctx, eventbus.ActionDeleted, id, run.log.ID, nil)
	}
	return nil
}
