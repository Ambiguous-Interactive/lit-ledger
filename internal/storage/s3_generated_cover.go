package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	awshttp "github.com/aws/smithy-go/transport/http"
	"github.com/google/uuid"
)

// generatedCoverContentType is the media type every derived cover carries.
const generatedCoverContentType = "image/jpeg"

const generatedCoverLockContentType = "application/x-lit-ledger-cover-lock"

// generatedCoverReleasedMarker is the body of a lock object no holder owns:
// the next contender takes the lock over from it through a version-checked
// write instead of an absent-key create.
const generatedCoverReleasedMarker = "released"

// generatedCoverLockAttempts bounds the observe-and-take-over round trips one
// acquisition makes before reporting the lock busy. Live contention resolves
// on the first two; more means the cover is genuinely contended and the
// worker's next pass can retry.
const generatedCoverLockAttempts = 3

// generatedCoverReleaseMax bounds the release's detached context so a
// shutting-down holder cannot strand the lock on a stalled backend.
const generatedCoverReleaseMax = 30 * time.Second

// generatedCoverLockTTL bounds how long one holder may keep a cover lock.
// Every guarded section renders a small image or requeues one row, so a live
// holder finishes in seconds; an older lock belongs to a process that was
// replaced before it could release, and the next contender breaks it.
const generatedCoverLockTTL = 5 * time.Minute

// errS3ConditionFailed reports a lost conditional-write race. It is private:
// callers compare against the typed storage errors the adapter maps it to.
var errS3ConditionFailed = errors.New("storage: conditional write lost the race")

// S3GeneratedCoverStore serves the generated-cover contract from S3. Writes
// stream straight through the provider's Put; reads download the JPEG to a
// task-local scratch file so callers keep the seekable-file contract the
// intake was built on, exactly like published assets.
//
// The per-cover lock is a sequence of conditional writes, so servers sharing
// the bucket serialize on the object itself instead of a host-local lock
// file: the first claim wins an If-None-Match create, a takeover replaces
// exactly the observed version through an If-Match write, and a release
// writes a released marker the same way. The lock never deletes: a released
// marker persists like the local provider's lock files, one small object per
// derived cover.
type S3GeneratedCoverStore struct {
	*S3Provider

	// lockTTL bounds how long one holder may keep a cover lock before the
	// next contender takes it over.
	lockTTL time.Duration

	// lockAttempts bounds the observe-and-take-over round trips one
	// acquisition makes before reporting the lock busy. A single pass
	// races one observed version; re-observing after a lost race must
	// happen within lockTTL of the winner's write or the retry judges the
	// winner's live hold stale and steals it, admitting two holders.
	lockAttempts int

	// observationProbe runs after an acquisition reads the lock object and
	// before the takeover decision. Tests use it to hold every contender
	// at the same observed version until all of them have read; it is nil
	// in production.
	observationProbe func()
}

var _ GeneratedCoverStore = (*S3GeneratedCoverStore)(nil)

// NewS3GeneratedCoverStore adapts the given S3 provider to
// [GeneratedCoverStore].
func NewS3GeneratedCoverStore(provider *S3Provider) *S3GeneratedCoverStore {
	return &S3GeneratedCoverStore{S3Provider: provider, lockTTL: generatedCoverLockTTL, lockAttempts: generatedCoverLockAttempts}
}

// WriteGeneratedEPUBCover commits a JPEG atomically before the catalog may
// advertise it. S3's completed Put is the single visible version of the key,
// so a regenerate replaces the previous art the way the local provider
// reaches by writing its temporary file first.
func (s *S3GeneratedCoverStore) WriteGeneratedEPUBCover(ctx context.Context, id uuid.UUID, r io.Reader) error {
	if r == nil {
		return errors.New("storage: writing a generated cover requires a reader")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.S3Provider.Put(ctx, generatedEPUBCoverKey(id), r, PutOptions{ContentType: generatedCoverContentType})
	return err
}

// OpenGeneratedEPUBCover downloads the derived JPEG to a task-local scratch
// file and opens it for reading. The caller closes the file.
func (s *S3GeneratedCoverStore) OpenGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (*os.File, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	body, err := s.S3Provider.Get(ctx, generatedEPUBCoverKey(id))
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = body.Close() }()

	scratch, err := newLibraryAssetScratch()
	if err != nil {
		return nil, 0, fmt.Errorf("storage: creating cover scratch file: %w", err)
	}
	size, copyErr := io.Copy(scratch, body)
	closeErr := scratch.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(scratch.Name())
		return nil, 0, fmt.Errorf("storage: receiving generated cover: %w", errors.Join(copyErr, closeErr))
	}
	file, err := openLibraryAssetScratch(scratch.Name())
	if err != nil {
		_ = os.Remove(scratch.Name())
		return nil, 0, err
	}
	return file, size, nil
}

// RemoveGeneratedEPUBCover durably removes a derived JPEG before its
// ownership record is forgotten. S3 deletes are idempotent, so a cleanup
// replayed after a partial run stays uniform with the local provider.
func (s *S3GeneratedCoverStore) RemoveGeneratedEPUBCover(ctx context.Context, id uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.S3Provider.Delete(ctx, generatedEPUBCoverKey(id))
}

// TryLockGeneratedEPUBCover serializes writes, reads and cleanup for one
// derived cover through conditional writes alone. A claim is an
// If-None-Match create: the first PUT wins, a contender sees the
// precondition failure and then reads what holds the key. A released marker
// or a holder older than the store's TTL is taken over by replacing exactly
// the observed version through an If-Match write, so two contenders racing
// the same takeover cannot both succeed — the backend admits one and
// precondition-fails the other. The release re-reads the holder token and
// overwrites the observed version with the released marker, so a lock taken
// over by a successor is never released out from under it, and nothing in
// the lock lifecycle deletes.
func (s *S3GeneratedCoverStore) TryLockGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (func() error, error) {
	key := generatedEPUBCoverLockKey(id)
	// The body is holder-specific: the release compares it to detect a
	// successor, and an SSE-S3 backend derives the stored ETag from the
	// content, so identical bodies would give two holders the same version
	// marker.
	token := uuid.NewString()
	for attempt := 0; attempt < s.lockAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := s.S3Provider.putIfAbsentObject(ctx, key, token, PutOptions{ContentType: generatedCoverLockContentType}); err == nil {
			return s.releaseGeneratedCoverLock(ctx, key, token), nil
		} else if !errors.Is(err, errS3ConditionFailed) {
			return nil, err
		}
		// The key holds a live holder, a stale holder or a released marker.
		observed, err := s.S3Provider.getLockView(ctx, key)
		if errors.Is(err, ErrNotFound) {
			// The key vanished between the refused claim and this read:
			// another holder released by taking over. Claim again.
			continue
		}
		if err != nil {
			return nil, err
		}
		if s.observationProbe != nil {
			s.observationProbe()
		}
		if observed.body != generatedCoverReleasedMarker && time.Since(observed.lastModified) <= s.lockTTL {
			return nil, ErrUploadStageBusy
		}
		_, err = s.S3Provider.putIfMatchObject(ctx, key, token, observed.etag, PutOptions{ContentType: generatedCoverLockContentType})
		if err == nil {
			return s.releaseGeneratedCoverLock(ctx, key, token), nil
		}
		if errors.Is(err, ErrNotFound) || errors.Is(err, errS3ConditionFailed) {
			// The observed version vanished or was replaced while this
			// contender decided: observe again.
			continue
		}
		return nil, err
	}
	return nil, ErrUploadStageBusy
}

// releaseGeneratedCoverLock hands the lock back by overwriting the observed
// version with the released marker. The release runs on a context detached
// from the caller's cancellation, so a shutting-down holder cannot strand
// the lock; a successor's take-over is detected by the token comparison and
// left untouched.
func (s *S3GeneratedCoverStore) releaseGeneratedCoverLock(ctx context.Context, key, token string) func() error {
	return func() error {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), generatedCoverReleaseMax)
		defer cancel()
		observed, err := s.S3Provider.getLockView(releaseCtx, key)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		}
		if observed.body != token {
			return nil
		}
		if _, err := s.S3Provider.putIfMatchObject(releaseCtx, key, generatedCoverReleasedMarker, observed.etag, PutOptions{ContentType: generatedCoverLockContentType}); err != nil {
			if errors.Is(err, ErrNotFound) || errors.Is(err, errS3ConditionFailed) {
				// The version this holder acquired vanished or was replaced
				// between the token read and the write: nothing of ours is
				// held anymore.
				return nil
			}
			return err
		}
		return nil
	}
}

// s3LockView is one consistent read of a lock object: the holder body, the
// version to replace, and the write time the TTL is judged against.
type s3LockView struct {
	body         string
	etag         string
	lastModified time.Time
}

// getLockView reads a lock object whole in one request, so the body, the
// version and the write time belong to the same stored version.
func (p *S3Provider) getLockView(ctx context.Context, key string) (s3LockView, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return s3LockView{}, err
	}
	if err := ctx.Err(); err != nil {
		return s3LockView{}, err
	}
	out, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	})
	if err != nil {
		return s3LockView{}, p.translate(key, "reading the cover lock", err)
	}
	defer func() { _ = out.Body.Close() }()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		return s3LockView{}, fmt.Errorf("storage: reading the cover lock: %w", err)
	}
	return s3LockView{
		body:         string(body),
		etag:         aws.ToString(out.ETag),
		lastModified: aws.ToTime(out.LastModified),
	}, nil
}

// putIfAbsentObject writes body to key only while the key holds no object,
// reporting the stored version's ETag or [errS3ConditionFailed] when a
// concurrent writer won the race.
func (p *S3Provider) putIfAbsentObject(ctx context.Context, key, body string, opts PutOptions) (string, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	input := &s3.PutObjectInput{
		Bucket:        aws.String(p.bucket),
		Key:           aws.String(scoped),
		Body:          strings.NewReader(body),
		ContentType:   nonEmptyString(opts.ContentType),
		ContentLength: aws.Int64(int64(len(body))),
		IfNoneMatch:   aws.String("*"),
	}
	if p.kmsKeyID != "" {
		input.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		input.SSEKMSKeyId = aws.String(p.kmsKeyID)
	} else {
		input.ServerSideEncryption = types.ServerSideEncryptionAes256
	}
	out, err := p.client.PutObject(ctx, input)
	if err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusPreconditionFailed {
			return "", errS3ConditionFailed
		}
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "PreconditionFailed" {
			return "", errS3ConditionFailed
		}
		return "", p.translate(key, "acquiring the cover lock", err)
	}
	return aws.ToString(out.ETag), nil
}

// putIfMatchObject overwrites key with body only while the key still holds
// the version named by ifMatchETag, reporting the new version's ETag,
// [errS3ConditionFailed] when a later version is in place, and [ErrNotFound]
// when the key holds nothing.
func (p *S3Provider) putIfMatchObject(ctx context.Context, key, body, ifMatchETag string, opts PutOptions) (string, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	input := &s3.PutObjectInput{
		Bucket:        aws.String(p.bucket),
		Key:           aws.String(scoped),
		Body:          strings.NewReader(body),
		ContentType:   nonEmptyString(opts.ContentType),
		ContentLength: aws.Int64(int64(len(body))),
		IfMatch:       aws.String(ifMatchETag),
	}
	if p.kmsKeyID != "" {
		input.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		input.SSEKMSKeyId = aws.String(p.kmsKeyID)
	} else {
		input.ServerSideEncryption = types.ServerSideEncryptionAes256
	}
	out, err := p.client.PutObject(ctx, input)
	if err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) {
			switch respErr.HTTPStatusCode() {
			case http.StatusPreconditionFailed:
				return "", errS3ConditionFailed
			case http.StatusNotFound:
				return "", ErrNotFound
			}
		}
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "PreconditionFailed" {
			return "", errS3ConditionFailed
		}
		return "", p.translate(key, "taking over the cover lock", err)
	}
	return aws.ToString(out.ETag), nil
}
