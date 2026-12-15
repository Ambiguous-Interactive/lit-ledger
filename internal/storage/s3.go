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
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	awshttp "github.com/aws/smithy-go/transport/http"
)

// S3Provider stores objects in an S3 bucket through the AWS SDK for Go v2.
// It is the AWS production backend and works with any S3-compatible service
// (MinIO in CI, R2/B2-compatible endpoints) via [Config.Endpoint].
//
// Keys are private and prefix-scoped: every backend operation addresses
// ScopeKey(prefix, key), so one bucket shared with other workloads only ever
// sees objects under the configured prefix. Objects are written with
// server-side encryption — SSE-KMS when [Config.KMSKeyID] is set, SSE-S3
// otherwise — so bytes at rest never depend on bucket policy alone.
//
// Credentials come from the SDK default chain (environment, shared config,
// container or instance role). The provider never accepts access keys through
// [Config]; a deployment hands the runtime an IAM role, not a static key.
//
// Put streams through a task-local scratch file so the SDK sends an exact
// Content-Length without buffering the whole object in memory. This mirrors
// the local provider's scratch-and-publish shape and keeps memory bounded by
// disk, not RAM.
type S3Provider struct {
	client     *s3.Client
	presigner  *s3.PresignClient
	bucket     string
	prefix     string
	kmsKeyID   string
	presignTTL time.Duration
}

// Compile-time proof that S3Provider satisfies the base contract and both
// optional capabilities: object storage, multipart assembly, and presigned
// transfers are all real S3 operations.
var (
	_ Provider          = (*S3Provider)(nil)
	_ MultipartProvider = (*S3Provider)(nil)
	_ PresignProvider   = (*S3Provider)(nil)
)

// NewS3Provider returns a provider for the bucket described by c. The
// configuration must already pass [Config.Validate]. No credentials are
// resolved here; the default chain is consulted when an operation signs.
func NewS3Provider(c Config) (*S3Provider, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(
		context.Background(),
		awsconfig.WithRegion(c.Region),
	)
	if err != nil {
		return nil, fmt.Errorf("storage: loading the aws configuration: %w", err)
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if c.Endpoint != "" {
			// A custom endpoint is an S3-compatible service without the
			// wildcard DNS virtual-host addressing needs, so it is addressed
			// by path. Production S3 keeps virtual-host style.
			o.BaseEndpoint = aws.String(c.Endpoint)
			o.UsePathStyle = true
		}
	})
	return &S3Provider{
		client:     client,
		presigner:  s3.NewPresignClient(client),
		bucket:     c.Bucket,
		prefix:     NormalizePrefix(c.Prefix),
		kmsKeyID:   c.KMSKeyID,
		presignTTL: c.PresignTTL,
	}, nil
}

// scopedKey validates the caller's key and maps it onto the configured
// prefix, the single chokepoint every backend call goes through.
func (p *S3Provider) scopedKey(key string) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", invalidKey(err)
	}
	return ScopeKey(p.prefix, key), nil
}

// Put writes r to key, replacing any existing object atomically: S3 makes a
// completed PutObject the single visible version of the key.
func (p *S3Provider) Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (ObjectInfo, error) {
	if r == nil {
		return ObjectInfo{}, errors.New("storage: put requires a reader")
	}
	scoped, err := p.scopedKey(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}

	scratch, err := os.CreateTemp("", "litledger-s3-put-*")
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: creating temporary object: %w", err)
	}
	// Every path below closes the scratch file and removes it; S3 uploads
	// leave no local trace behind, successful or not.
	defer os.Remove(scratch.Name())

	written, copyErr := io.Copy(scratch, uploadReader{ctx: ctx, reader: r})
	closeErr := scratch.Close()
	if copyErr != nil {
		return ObjectInfo{}, fmt.Errorf("storage: writing object: %w", errors.Join(copyErr, closeErr))
	}
	if closeErr != nil {
		return ObjectInfo{}, fmt.Errorf("storage: closing object: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return ObjectInfo{}, err
	}

	body, err := os.Open(scratch.Name())
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("storage: reopening object: %w", err)
	}
	defer body.Close()

	input := &s3.PutObjectInput{
		Bucket:        aws.String(p.bucket),
		Key:           aws.String(scoped),
		Body:          body,
		ContentType:   nonEmptyString(opts.ContentType),
		ContentLength: aws.Int64(written),
	}
	if p.kmsKeyID != "" {
		input.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		input.SSEKMSKeyId = aws.String(p.kmsKeyID)
	} else {
		input.ServerSideEncryption = types.ServerSideEncryptionAes256
	}
	if _, err := p.client.PutObject(ctx, input); err != nil {
		return ObjectInfo{}, p.translate(key, "storing object", err)
	}
	// PutObject does not echo a timestamp; the write has just completed, so
	// now is the honest approximation and Stat reports the authoritative one.
	return ObjectInfo{
		Key:         key,
		Size:        written,
		ContentType: opts.ContentType,
		ModifiedAt:  time.Now().UTC(),
	}, nil
}

// Get opens the whole object.
func (p *S3Provider) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return nil, err
	}
	out, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	})
	if err != nil {
		return nil, p.translate(key, "opening object", err)
	}
	return out.Body, nil
}

// ReadRange opens length bytes of the object starting at offset. A negative
// length reads to the end.
//
// The object size is read first so the boundary behavior is identical to the
// local provider: an offset at the object end yields an empty read and a
// window past the end is [ErrInvalidRange] instead of a backend-dependent
// 416. The extra HEAD buys callers one behavior across backends.
func (p *S3Provider) ReadRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		return nil, fmt.Errorf("%w: offset must not be negative", ErrInvalidRange)
	}
	head, err := p.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	})
	if err != nil {
		return nil, p.translate(key, "stating object", err)
	}
	size := aws.ToInt64(head.ContentLength)
	if offset > size {
		return nil, fmt.Errorf("%w: offset %d is past the object end %d", ErrInvalidRange, offset, size)
	}
	// The tail of the object at an exact-end offset, or a zero-length window,
	// is the empty read the local provider returns — no request needed.
	if offset == size || length == 0 {
		return io.NopCloser(strings.NewReader("")), nil
	}

	rangeHeader := fmt.Sprintf("bytes=%d-", offset)
	if length > 0 {
		// The window never extends past the object: the local provider caps a
		// read at the object end, and computing the end from an unclamped
		// length overflows int64, so the length is clamped to the remaining
		// size first. end is then at most size-1.
		window := length
		if window > size-offset {
			window = size - offset
		}
		rangeHeader = fmt.Sprintf("bytes=%d-%d", offset, offset+window-1)
	}
	out, err := p.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
		Range:  aws.String(rangeHeader),
	})
	if err != nil {
		return nil, p.translate(key, "opening object range", err)
	}
	if length > 0 {
		return sectionReadCloser{Reader: io.LimitReader(out.Body, length), closer: out.Body}, nil
	}
	return out.Body, nil
}

// Stat reports the object without opening its body.
func (p *S3Provider) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	out, err := p.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	})
	if err != nil {
		return ObjectInfo{}, p.translate(key, "stating object", err)
	}
	return ObjectInfo{
		Key:         key,
		Size:        aws.ToInt64(out.ContentLength),
		ContentType: aws.ToString(out.ContentType),
		ModifiedAt:  aws.ToTime(out.LastModified),
	}, nil
}

// Delete removes the object. S3 deletes are already idempotent — deleting a
// key that holds no object succeeds — so cleanup paths stay uniform with the
// local provider.
func (p *S3Provider) Delete(ctx context.Context, key string) error {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return err
	}
	if _, err := p.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	}); err != nil {
		return p.translate(key, "deleting object", err)
	}
	return nil
}

// CreateMultipartUpload begins an upload, encrypted with the provider's
// server-side encryption choice; the parts inherit it at upload time.
func (p *S3Provider) CreateMultipartUpload(ctx context.Context, key string, opts PutOptions) (string, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return "", err
	}
	input := &s3.CreateMultipartUploadInput{
		Bucket:      aws.String(p.bucket),
		Key:         aws.String(scoped),
		ContentType: nonEmptyString(opts.ContentType),
	}
	if p.kmsKeyID != "" {
		input.ServerSideEncryption = types.ServerSideEncryptionAwsKms
		input.SSEKMSKeyId = aws.String(p.kmsKeyID)
	} else {
		input.ServerSideEncryption = types.ServerSideEncryptionAes256
	}
	out, err := p.client.CreateMultipartUpload(ctx, input)
	if err != nil {
		return "", p.translate(key, "starting multipart upload", err)
	}
	return aws.ToString(out.UploadId), nil
}

// s3MaxPartNumber is the largest part number S3 accepts in one upload.
const s3MaxPartNumber = 10000

// checkPartNumber rejects part numbers outside the S3 1..10000 range before
// they reach the SDK, so a caller bug surfaces as a provider error instead of
// a backend round trip.
func checkPartNumber(partNumber int) error {
	if partNumber < 1 || partNumber > s3MaxPartNumber {
		return fmt.Errorf("storage: part number %d outside the s3 range 1..%d", partNumber, s3MaxPartNumber)
	}
	return nil
}

// CompleteMultipartUpload assembles the parts, in the given order, into the
// object at key and reports the stored object.
func (p *S3Provider) CompleteMultipartUpload(ctx context.Context, key, uploadID string, parts []Part) (ObjectInfo, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	completed := make([]types.CompletedPart, 0, len(parts))
	for _, part := range parts {
		if err := checkPartNumber(part.PartNumber); err != nil {
			return ObjectInfo{}, err
		}
		completed = append(completed, types.CompletedPart{
			PartNumber: aws.Int32(int32(part.PartNumber)), //#nosec G115 -- bounded by checkPartNumber to the s3 part-number range
			ETag:       aws.String(part.ETag),
		})
	}
	if _, err := p.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:          aws.String(p.bucket),
		Key:             aws.String(scoped),
		UploadId:        aws.String(uploadID),
		MultipartUpload: &types.CompletedMultipartUpload{Parts: completed},
	}); err != nil {
		return ObjectInfo{}, p.translate(key, "completing multipart upload", err)
	}
	// The assembly result carries no content type or timestamp; a single HEAD
	// reports the completed object the same way Stat does.
	return p.Stat(ctx, key)
}

// AbortMultipartUpload discards an in-flight upload and its parts. Aborting
// an unknown upload ID is not an error: S3 reports NoSuchUpload, and cleanup
// paths race the parts' own expiration either way.
func (p *S3Provider) AbortMultipartUpload(ctx context.Context, key, uploadID string) error {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return err
	}
	if _, err := p.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(p.bucket),
		Key:      aws.String(scoped),
		UploadId: aws.String(uploadID),
	}); err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchUpload" {
			return nil
		}
		return p.translate(key, "aborting multipart upload", err)
	}
	return nil
}

// PresignUploadPart returns a URL the client PUTs one part to, signed for the
// requested lifetime through the default-chain credentials.
func (p *S3Provider) PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int, ttl time.Duration) (string, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return "", err
	}
	if err := checkPartNumber(partNumber); err != nil {
		return "", err
	}
	out, err := p.presigner.PresignUploadPart(ctx, &s3.UploadPartInput{
		Bucket:     aws.String(p.bucket),
		Key:        aws.String(scoped),
		UploadId:   aws.String(uploadID),
		PartNumber: aws.Int32(int32(partNumber)), //#nosec G115 -- bounded by checkPartNumber to the s3 part-number range
	}, s3.WithPresignExpires(clampPresignTTL(ttl)))
	if err != nil {
		return "", p.translate(key, "presigning a part upload", err)
	}
	return out.URL, nil
}

// PresignDownload returns a URL the client GETs the object from, signed for
// the requested lifetime through the default-chain credentials.
func (p *S3Provider) PresignDownload(ctx context.Context, key string, ttl time.Duration) (string, error) {
	scoped, err := p.scopedKey(key)
	if err != nil {
		return "", err
	}
	out, err := p.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(scoped),
	}, s3.WithPresignExpires(clampPresignTTL(ttl)))
	if err != nil {
		return "", p.translate(key, "presigning a download", err)
	}
	return out.URL, nil
}

// clampPresignTTL caps a requested lifetime at the SigV4 signing ceiling so a
// caller that ignores [DefaultPresignTTL] gets working URLs, not rejected ones.
func clampPresignTTL(ttl time.Duration) time.Duration {
	if ttl > maxPresignTTL {
		return maxPresignTTL
	}
	return ttl
}

// nonEmptyString keeps an unset value out of the request instead of sending
// an empty header the backend would store and echo.
func nonEmptyString(s string) *string {
	if s == "" {
		return nil
	}
	return aws.String(s)
}

// translate maps an S3 API failure onto the provider-neutral errors. A missing
// object is [ErrNotFound] whether the backend reports it as a 404 status, a
// NoSuchKey code, or HeadObject's NotFound code, so callers branch on one
// error across backends.
func (p *S3Provider) translate(key, action string, err error) error {
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, key)
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return fmt.Errorf("%w: %s", ErrNotFound, key)
		}
	}
	return fmt.Errorf("storage: %s: %w", action, err)
}
