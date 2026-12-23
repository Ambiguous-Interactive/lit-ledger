package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	uploadLocksDirectory = ".upload-locks"
	uploadLockRegistry   = ".registry"
	uploadLockWait       = 5 * time.Millisecond
	uploadLockReleaseMax = 5 * time.Second
)

// uploadLockAcquireAttempts bounds how many times acquiring one stage lock
// re-establishes the staging lock directory. The directory can transiently
// vanish between its creation and the registry open — an external remover or
// a stale os.Root view once surfaced as a spurious ENOENT and an HTTP 500 on
// staging — and each attempt re-creates it before locking again, so a
// transient removal heals itself while a genuinely missing directory
// exhausts the attempts and reports the last error.
const uploadLockAcquireAttempts = 3

// ErrUploadStageBusy means another operation holds the stage's lock.
var ErrUploadStageBusy = errors.New("storage: upload stage is busy")

// uploadLockTraceEnabled reports whether the opt-in staging-lock diagnostic
// trace should emit. It re-reads LIT_LEDGER_UPLOAD_LOCK_TRACE on every call
// instead of caching at startup, so tests can flip it with t.Setenv or swap
// the var itself without ordering hazards. Deliberately not wired into slog:
// the lock path runs before any logging pipeline exists, and a plain writer
// (see uploadLockTraceWriter) is the accepted seam for that layer.
var uploadLockTraceEnabled = func() bool {
	enabled, _ := strconv.ParseBool(os.Getenv("LIT_LEDGER_UPLOAD_LOCK_TRACE"))
	return enabled
}

// uploadLockTraceWriter receives upload-lock trace lines; nil means os.Stderr.
// Tests point it at a bytes.Buffer to assert on the emitted diagnostics.
var uploadLockTraceWriter io.Writer

// traceUploadLock emits one diagnostic line for a staging-lock lifecycle
// operation ("mkdir", "open", "remove", "retry") when the trace is enabled.
// Detail strings never include lock contents — only paths and error text.
func (p *LocalProvider) traceUploadLock(op string, detail string) {
	if !uploadLockTraceEnabled() {
		return
	}
	writer := uploadLockTraceWriter
	if writer == nil {
		writer = os.Stderr
	}
	// A failing trace write must never break the lock path, so the error
	// is discarded explicitly: stderr/buffer writes report failure through
	// the process's own diagnostics, not the caller's.
	_, _ = fmt.Fprintf(writer, "storage: upload-lock %s root=%q %s\n", op, p.Root(), detail)
}

// TryLockUploadStage coordinates operations for one stage across servers
// sharing a local storage root. A successful lock must be released. The
// registry serializes opening and removing the lock file so contenders
// cannot hold two different file handles for the same stage pathname.
func (p *LocalProvider) TryLockUploadStage(ctx context.Context, key string) (func() error, error) {
	if _, err := uploadStageDirectory(key); err != nil {
		return nil, err
	}
	return p.tryLockUploadObject(ctx, key)
}

// uploadLockAcquireProbe runs between the lock directory's creation and the
// registry acquisition. Tests use it to remove the directory in that window,
// reproducing the transient ENOENT an external remover produces; it is nil
// in production.
var uploadLockAcquireProbe func(*LocalProvider)

func (p *LocalProvider) tryLockUploadObject(ctx context.Context, key string) (func() error, error) {
	digest := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(digest[:])
	var release func() error
	var err error
	for attempt := 0; attempt < uploadLockAcquireAttempts; attempt++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = p.root.MkdirAll(uploadLocksDirectory, localDirMode); err != nil {
			p.traceUploadLock("mkdir", fmt.Sprintf("dir=%q error=%v", uploadLocksDirectory, err))
			return nil, fmt.Errorf("storage: creating staging lock directory: %w", err)
		}
		p.traceUploadLock("mkdir", fmt.Sprintf("dir=%q", uploadLocksDirectory))
		if uploadLockAcquireProbe != nil {
			uploadLockAcquireProbe(p)
		}
		err = p.withUploadLockRegistry(ctx, func() error {
			var lockErr error
			release, lockErr = p.tryUploadLock(name, os.O_CREATE|os.O_RDWR)
			return lockErr
		})
		if err != nil && errors.Is(err, os.ErrNotExist) {
			p.traceUploadLock("retry", fmt.Sprintf("attempt=%d error=%v", attempt+1, err))
			continue // the directory vanished again; the next attempt re-establishes it
		}
		break
	}
	if err == nil {
		return sync.OnceValue(func() error {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uploadLockReleaseMax)
			defer cancel()

			closed := false
			registryErr := p.withUploadLockRegistry(cleanupCtx, func() error {
				closed = true
				return p.removeUploadLock(name, release)
			})
			if !closed {
				registryErr = errors.Join(registryErr, release())
			}
			return registryErr
		}), nil
	}
	if release != nil {
		err = errors.Join(err, release())
	}
	if errors.Is(err, os.ErrNotExist) {
		err = errors.Join(err, fmt.Errorf("storage: re-established the staging lock directory %d times", uploadLockAcquireAttempts))
	}
	return nil, err
}

// CleanupUploadLocks removes unused lock files left by interrupted processes.
// Active locks remain in place even when a different server runs cleanup.
func (p *LocalProvider) CleanupUploadLocks(ctx context.Context) (err error) {
	directory, err := p.root.Open(uploadLocksDirectory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("storage: opening staging lock directory: %w", err)
	}
	defer func() { err = errors.Join(err, directory.Close()) }()

	for {
		entries, readErr := directory.ReadDir(64)
		for _, entry := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return errors.Join(err, ctxErr)
			}
			name := entry.Name()
			if len(name) != sha256.Size*2 || !entry.Type().IsRegular() {
				continue
			}
			if _, decodeErr := hex.DecodeString(name); decodeErr != nil {
				continue
			}
			removeErr := p.withUploadLockRegistry(ctx, func() error {
				release, err := p.tryUploadLock(name, os.O_RDWR)
				if errors.Is(err, ErrUploadStageBusy) || errors.Is(err, os.ErrNotExist) {
					return nil
				}
				if err != nil {
					return err
				}
				return p.removeUploadLock(name, release)
			})
			err = errors.Join(err, removeErr)
		}
		if errors.Is(readErr, io.EOF) {
			return err
		}
		if readErr != nil {
			return errors.Join(err, fmt.Errorf("storage: listing staging lock files: %w", readErr))
		}
	}
}

func (p *LocalProvider) withUploadLockRegistry(ctx context.Context, fn func() error) (err error) {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		release, lockErr := p.tryUploadLock(uploadLockRegistry, os.O_CREATE|os.O_RDWR)
		if !errors.Is(lockErr, ErrUploadStageBusy) {
			if lockErr != nil {
				return lockErr
			}
			defer func() { err = errors.Join(err, release()) }()
			return fn()
		}
		timer := time.NewTimer(uploadLockWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *LocalProvider) tryUploadLock(name string, flags int) (func() error, error) {
	path := filepath.Join(uploadLocksDirectory, name)
	file, err := p.root.OpenFile(path, flags, localFileMode)
	if err != nil {
		p.traceUploadLock("open", fmt.Sprintf("path=%q error=%v", path, err))
		return nil, fmt.Errorf("storage: opening stage lock: %w", err)
	}
	p.traceUploadLock("open", fmt.Sprintf("path=%q", path))
	unlock, err := tryLockUploadFile(file)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return func() error {
		return errors.Join(unlock(), file.Close())
	}, nil
}

func (p *LocalProvider) removeUploadLock(name string, release func() error) error {
	err := release()
	path := filepath.Join(uploadLocksDirectory, name)
	removeErr := p.root.Remove(path)
	// The tolerated ErrNotExist (another process removed the lock first)
	// still lands in the trace — a vanished lock file mid-release is exactly
	// the flake class these diagnostics exist to explain.
	detail := fmt.Sprintf("path=%q", path)
	if removeErr != nil {
		detail = fmt.Sprintf("path=%q error=%v", path, removeErr)
	}
	p.traceUploadLock("remove", detail)
	if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		err = errors.Join(err, fmt.Errorf("storage: removing stage lock: %w", removeErr))
	}
	return err
}
