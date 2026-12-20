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
// The per-cover lock is a conditional create: S3's If-None-Match conditional
// write makes one PUT the whole acquisition, so servers sharing the bucket
// serialize on the object itself instead of a host-local lock file.
type S3GeneratedCoverStore struct {
	*S3Provider

	// lockTTL bounds how long one holder may keep a cover lock before the
	// next contender breaks it.
	lockTTL time.Duration
}

var _ GeneratedCoverStore = (*S3GeneratedCoverStore)(nil)

// NewS3GeneratedCoverStore adapts the given S3 provider to
// [GeneratedCoverStore].
func NewS3GeneratedCoverStore(provider *S3Provider) *S3GeneratedCoverStore {
	return &S3GeneratedCoverStore{S3Provider: provider, lockTTL: generatedCoverLockTTL}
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
// derived cover through a conditional create: the first PUT with
// If-None-Match: * wins, and a contender sees the precondition failure. A
// lock older than the store's TTL belongs to a replaced process and is
// broken by the next contender, whose own conditional create still admits
// exactly one holder. The release re-reads the holder token before it
// deletes, so a broken-and-replaced lock is never removed by its previous
// holder; backends that enforce the version condition close the remaining
// read-then-delete window atomically.
func (s *S3GeneratedCoverStore) TryLockGeneratedEPUBCover(ctx context.Context, id uuid.UUID) (func() error, error) {
	key := generatedEPUBCoverLockKey(id)
	// The body is holder-specific: the release compares it to detect a
	// successor, and an SSE-S3 backend derives the stored ETag from the
	// content, so identical bodies would give two holders the same version
	// marker.
	token := uuid.NewString()
	acquire := func() (string, error) {
		return s.S3Provider.putIfAbsentObject(ctx, key, token, PutOptions{ContentType: generatedCoverLockContentType})
	}
	etag, err := acquire()
	if errors.Is(err, errS3ConditionFailed) {
		if info, statErr := s.S3Provider.Stat(ctx, key); statErr == nil && time.Since(info.ModifiedAt) > s.lockTTL {
			_ = s.S3Provider.Delete(ctx, key)
			etag, err = acquire()
		}
	}
	if errors.Is(err, errS3ConditionFailed) {
		return nil, ErrUploadStageBusy
	}
	if err != nil {
		return nil, err
	}
	return func() error {
		body, readErr := s.S3Provider.getStringObject(ctx, key)
		if readErr != nil {
			if errors.Is(readErr, ErrNotFound) {
				return nil
			}
			return readErr
		}
		if body != token {
			return nil
		}
		releaseErr := s.S3Provider.deleteIfMatchObject(ctx, key, etag)
		if errors.Is(releaseErr, ErrNotFound) || errors.Is(releaseErr, errS3ConditionFailed) {
			// The lock is already gone, or a contender broke and replaced it
			// between the token read and the delete: the successor's hold
			// must survive this release.
			return nil
		}
		return releaseErr
	}, nil
}

// getStringObject reads a small object whole. The caller owns no reader.
func (p *S3Provider) getStringObject(ctx context.Context, key string) (string, error) {
	rc, err := p.Get(ctx, key)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	body, err := io.ReadAll(rc)
	if err != nil {
		return "", fmt.Errorf("storage: reading %s: %w", key, err)
	}
	return string(body), nil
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

// deleteIfMatchObject removes key only while it still holds the version the
// caller acquired, reporting [errS3ConditionFailed] when a later holder's
// version is in place and [ErrNotFound] when no lock remains. Backends
// without conditional-delete support ignore the condition; callers pair this
// with the holder-token check for portable correctness.
func (p *S3Provider) deleteIfMatchObject(ctx context.Context, key, etag string) error {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := p.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket:  aws.String(p.bucket),
		Key:     aws.String(scoped),
		IfMatch: aws.String(etag),
	}); err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusPreconditionFailed {
			return errS3ConditionFailed
		}
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "PreconditionFailed" {
			return errS3ConditionFailed
		}
		return p.translate(key, "releasing the cover lock", err)
	}
	return nil
}
