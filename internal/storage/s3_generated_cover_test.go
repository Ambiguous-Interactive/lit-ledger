package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestS3GeneratedCoverStoreRoundTrip is the storage-level acceptance for
// generated covers on s3 deployments: a derived JPEG written through the
// store comes back byte-identical through OpenGeneratedEPUBCover, a
// regenerate replaces it wholesale, and cleanup takes it away for every
// later reader.
func TestS3GeneratedCoverStoreRoundTrip(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	provider, err := NewS3Provider(withRunPrefix(config))
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	store := NewS3GeneratedCoverStore(provider)
	ctx := t.Context()
	id := uuid.New()

	payload := append([]byte("\xff\xd8\xff"), make([]byte, 32*1024)...)
	for i := range payload[3:] {
		payload[i+3] = byte(i % 253)
	}
	if err := store.WriteGeneratedEPUBCover(ctx, id, bytes.NewReader(payload)); err != nil {
		t.Fatalf("WriteGeneratedEPUBCover() error = %v", err)
	}

	file, size, err := store.OpenGeneratedEPUBCover(ctx, id)
	if err != nil {
		t.Fatalf("OpenGeneratedEPUBCover() error = %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("OpenGeneratedEPUBCover() size = %d, want %d", size, len(payload))
	}
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("reading the generated cover: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("the downloaded cover differs from the derived bytes: got %d bytes, want %d identical bytes", len(got), len(payload))
	}
	window := make([]byte, 8)
	if _, err := file.ReadAt(window, 100); err != nil {
		t.Fatalf("ReadAt on the scratch handle: %v", err)
	}
	if !bytes.Equal(window, payload[100:108]) {
		t.Fatal("ReadAt returned bytes from the wrong offset")
	}
	_ = file.Close()

	// A regenerate rewrites the whole cover: the worker redraws the same
	// derived key after a repaired record.
	replacement := append(payload[:2], make([]byte, 16)...)
	if err := store.WriteGeneratedEPUBCover(ctx, id, bytes.NewReader(replacement)); err != nil {
		t.Fatalf("the regenerate error = %v", err)
	}
	retry, retrySize, err := store.OpenGeneratedEPUBCover(ctx, id)
	if err != nil {
		t.Fatalf("OpenGeneratedEPUBCover() after the regenerate error = %v", err)
	}
	retryBytes, err := io.ReadAll(retry)
	_ = retry.Close()
	if err != nil {
		t.Fatalf("reading the regenerated cover: %v", err)
	}
	if retrySize != int64(len(replacement)) || !bytes.Equal(retryBytes, replacement) {
		t.Fatalf("the regenerate left a mixed cover: size %d, want %d with identical bytes", retrySize, len(replacement))
	}

	if err := store.RemoveGeneratedEPUBCover(ctx, id); err != nil {
		t.Fatalf("RemoveGeneratedEPUBCover() error = %v", err)
	}
	if _, _, err := store.OpenGeneratedEPUBCover(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("OpenGeneratedEPUBCover() after removal = %v, want ErrNotFound", err)
	}
}

// TestS3GeneratedCoverStoreLockSerializesOperations pins the per-cover lock
// contract: one holder excludes contenders, the release is version-guarded
// so it never removes a successor's hold, and a stale lock is broken and
// replaced by the next contender.
func TestS3GeneratedCoverStoreLockSerializesOperations(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	provider, err := NewS3Provider(withRunPrefix(config))
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	ctx := t.Context()
	id := uuid.New()

	holder := NewS3GeneratedCoverStore(provider)
	release, err := holder.TryLockGeneratedEPUBCover(ctx, id)
	if err != nil {
		t.Fatalf("TryLockGeneratedEPUBCover() error = %v", err)
	}

	contender := NewS3GeneratedCoverStore(provider)
	if _, err := contender.TryLockGeneratedEPUBCover(ctx, id); !errors.Is(err, ErrUploadStageBusy) {
		t.Fatalf("a contender while the cover is held = %v, want ErrUploadStageBusy", err)
	}

	// A stale holder is broken: the contender's tightened TTL treats the
	// fresh lock as abandoned, breaks it and takes over.
	thief := NewS3GeneratedCoverStore(provider)
	thief.lockTTL = 0
	thiefRelease, err := thief.TryLockGeneratedEPUBCover(ctx, id)
	if err != nil {
		t.Fatalf("breaking a stale lock error = %v", err)
	}
	// The broken holder's release must not remove the successor's hold.
	if err := release(); err != nil {
		t.Fatalf("the broken holder's release error = %v", err)
	}
	if _, err := NewS3GeneratedCoverStore(provider).TryLockGeneratedEPUBCover(ctx, id); !errors.Is(err, ErrUploadStageBusy) {
		t.Fatalf("a contender after the broken holder's release = %v, want ErrUploadStageBusy", err)
	}
	if err := thiefRelease(); err != nil {
		t.Fatalf("the successor's release error = %v", err)
	}

	reacquire, err := contender.TryLockGeneratedEPUBCover(ctx, id)
	if err != nil {
		t.Fatalf("TryLockGeneratedEPUBCover() after the release error = %v", err)
	}
	if err := reacquire(); err != nil {
		t.Fatalf("the reacquired holder's release error = %v", err)
	}
	// A release replayed after the lock is gone stays a no-op.
	if err := reacquire(); err != nil {
		t.Fatalf("replaying the release error = %v", err)
	}
}

// TestS3GeneratedCoverStoreStaleTakeoverAdmitsExactlyOneContender pins the
// takeover race: two contenders that observe the same stale holder each race
// one observe-and-take-over pass — an If-Match overwrite of exactly that
// observed version — and the backend's conditional-write serialization
// admits exactly one successor. The loser reports ErrUploadStageBusy without
// re-observing: a retry could land past the contenders' compressed TTL and
// judge the winner's fresh hold stale, stealing a second hold the invariant
// never allowed.
func TestS3GeneratedCoverStoreStaleTakeoverAdmitsExactlyOneContender(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	provider, err := NewS3Provider(withRunPrefix(config))
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	ctx := t.Context()
	id := uuid.New()

	// The contender TTL leaves the seeded holder stale while keeping a
	// just-written takeover fresh for the contenders' single pass, so the
	// loser of the race reports busy instead of re-observing and stealing
	// the winner's hold.
	stale := NewS3GeneratedCoverStore(provider)
	stale.lockTTL = 2 * time.Second
	// The seeded holder never releases: its lock crosses the contenders' TTL
	// exactly like a process replaced before it could let go.
	if _, err := stale.TryLockGeneratedEPUBCover(ctx, id); err != nil {
		t.Fatalf("TryLockGeneratedEPUBCover() error = %v", err)
	}
	time.Sleep(2100 * time.Millisecond)

	type contenderResult struct {
		release func() error
		busy    bool
		err     error
	}
	// Both contenders must complete their read of the seeded stale version
	// before either writes: a contender whose read lands after its rival's
	// takeover observes a fresh hold and reports busy without ever racing
	// the competing If-Match writes this contract exists to pin. A
	// contender that fails before its read never arrives, so the wait is
	// bounded: a timed-out barrier proceeds against a single observation
	// and the collected results fail the test on the contender's error.
	observed := make(chan struct{})
	const observationWindow = 30 * time.Second
	var arrivals sync.WaitGroup
	arrivals.Add(2)
	barrier := func() {
		arrivals.Done()
		select {
		case <-observed:
		case <-time.After(observationWindow):
		}
	}
	results := make(chan contenderResult, 2)
	for range 2 {
		go func() {
			contender := NewS3GeneratedCoverStore(provider)
			contender.lockTTL = 2 * time.Second
			// One observe-and-take-over pass per contender: the invariant
			// is about successors of one observed stale version, and a
			// re-observation would widen the window to the winner's fresh
			// hold aging past the compressed TTL.
			contender.lockAttempts = 1
			contender.observationProbe = barrier
			takeover, err := contender.TryLockGeneratedEPUBCover(ctx, id)
			switch {
			case err == nil:
				results <- contenderResult{release: takeover}
			case errors.Is(err, ErrUploadStageBusy):
				results <- contenderResult{busy: true}
			default:
				results <- contenderResult{err: err}
			}
		}()
	}
	go func() {
		arrivals.Wait()
		close(observed)
	}()
	held := 0
	var winnerRelease func() error
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatalf("a contender failed outside the lock contract: %v", result.err)
		}
		if result.release != nil {
			held++
			winnerRelease = result.release
		}
	}
	if held != 1 {
		t.Fatalf("%d contenders held the lock after the takeover race, want exactly one", held)
	}
	if err := winnerRelease(); err != nil {
		t.Fatalf("the winner's release error = %v", err)
	}
	// The freed cover admits the contender that lost the race.
	if loserRelease, err := stale.TryLockGeneratedEPUBCover(ctx, id); err != nil {
		t.Fatalf("TryLockGeneratedEPUBCover() after the winner released = %v", err)
	} else if err := loserRelease(); err != nil {
		t.Fatalf("the late contender's release error = %v", err)
	}
}

func TestS3GeneratedCoverStoreWriteRequiresAReader(t *testing.T) {
	t.Parallel()

	store := NewS3GeneratedCoverStore(&S3Provider{bucket: "fixture"})
	if err := store.WriteGeneratedEPUBCover(t.Context(), uuid.New(), nil); err == nil {
		t.Fatal("WriteGeneratedEPUBCover without a reader succeeded")
	}
}

func TestS3GeneratedCoverStoreHonorsCancellation(t *testing.T) {
	t.Parallel()

	store := NewS3GeneratedCoverStore(&S3Provider{bucket: "fixture"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	id := uuid.New()
	if _, err := store.TryLockGeneratedEPUBCover(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("TryLockGeneratedEPUBCover(cancelled) = %v, want context.Canceled", err)
	}
	if err := store.WriteGeneratedEPUBCover(ctx, id, bytes.NewReader([]byte("art"))); !errors.Is(err, context.Canceled) {
		t.Fatalf("WriteGeneratedEPUBCover(cancelled) = %v, want context.Canceled", err)
	}
	if err := store.RemoveGeneratedEPUBCover(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("RemoveGeneratedEPUBCover(cancelled) = %v, want context.Canceled", err)
	}
}
