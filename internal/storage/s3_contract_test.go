package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
)

// s3TestConfigFromEnv builds the S3 configuration from the test environment.
//
//	LIT_LEDGER_TEST_S3_ENDPOINT  S3-compatible server URL, e.g. http://127.0.0.1:9000
//	LIT_LEDGER_TEST_S3_REGION    optional, default us-east-1
//	LIT_LEDGER_TEST_S3_BUCKET    optional, default lit-ledger-contract
//
// Credentials are never part of app configuration: the provider reads them
// through the AWS SDK default chain, so tests supply them the same way an
// instance or task role would — AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY
// in the environment.
func s3TestConfigFromEnv(t *testing.T) Config {
	t.Helper()

	endpoint := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_S3_ENDPOINT"))
	if endpoint == "" {
		t.Skip("set LIT_LEDGER_TEST_S3_ENDPOINT to an S3-compatible server to run the S3 provider contract suite; " +
			"start MinIO from source with: go install github.com/minio/minio@RELEASE.2025-10-15T17-29-55Z && minio server <dir>")
	}
	if os.Getenv("AWS_ACCESS_KEY_ID") == "" || os.Getenv("AWS_SECRET_ACCESS_KEY") == "" {
		t.Skip("set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY for the test endpoint; the provider reads credentials only through the SDK default chain")
	}

	return Config{
		Kind:       KindS3,
		Bucket:     firstNonEmpty(strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_S3_BUCKET")), "lit-ledger-contract"),
		Region:     firstNonEmpty(strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_S3_REGION")), "us-east-1"),
		Endpoint:   endpoint,
		PresignTTL: DefaultPresignTTL,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// rawTestS3Client builds a plain SDK client for the same endpoint, for
// assertions the Provider interface deliberately cannot express — listing the
// bucket, reading storage metadata.
func rawTestS3Client(t *testing.T, config Config) *s3.Client {
	t.Helper()

	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(), awsconfig.WithRegion(config.Region))
	if err != nil {
		t.Fatalf("loading the raw test client configuration: %v", err)
	}
	return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(config.Endpoint)
		o.UsePathStyle = true
	})
}

// ensureS3ContractBucket creates the contract bucket when it is missing, so a
// fresh MinIO instance in CI works without setup.
func ensureS3ContractBucket(t *testing.T, config Config) {
	t.Helper()

	_, err := rawTestS3Client(t, config).CreateBucket(context.Background(), &s3.CreateBucketInput{
		Bucket: aws.String(config.Bucket),
	})
	if err == nil {
		return
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && (apiErr.ErrorCode() == "BucketAlreadyOwnedByYou" || apiErr.ErrorCode() == "BucketAlreadyExists") {
		return
	}
	t.Fatalf("creating the contract bucket %q: %v", config.Bucket, err)
}

// TestS3ProviderContract runs the shared provider contract suite against the
// configured S3-compatible server. It is the MinIO-backed integration gate for
// the S3 backend in CI; unit tests that need no server stay unconditioned in
// config_test.go.
func TestS3ProviderContract(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	runProviderContractSuite(t, func(t *testing.T) Provider {
		t.Helper()
		provider, err := New(config)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		return provider
	}, providerContractOptions{reportsContentType: true, multipart: true})
}

// The configured prefix is a hard boundary, not a convenience: every stored
// object must land under it, and the provider must not be able to reach keys
// outside it, so one bucket can hold other workloads safely.
func TestS3ProviderScopesKeysUnderTheConfiguredPrefix(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	scoped := withRunPrefix(config)
	provider, err := NewS3Provider(scoped)
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	client := rawTestS3Client(t, config)
	ctx := context.Background()

	const name = "nested/stored.bin"
	if _, err := provider.Put(ctx, name, strings.NewReader("body"), PutOptions{}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	// The object exists at the scoped bucket key, not at the caller key.
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(config.Bucket),
		Key:    aws.String(ScopeKey(provider.prefix, name)),
	})
	if err != nil {
		t.Fatalf("HeadObject() on the scoped bucket key error = %v", err)
	}
	if aws.ToInt64(head.ContentLength) != 4 {
		t.Errorf("scoped object size = %d, want 4", aws.ToInt64(head.ContentLength))
	}
	// Stat through the provider reports the caller-level key.
	stat, err := provider.Stat(ctx, name)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if stat.Key != name {
		t.Errorf("Stat() key = %q, want the caller key %q", stat.Key, name)
	}

	// An object stored outside the prefix is invisible to the provider: a
	// caller key always maps under the prefix, so the boundary holds even for
	// a caller that repeats the foreign key verbatim.
	foreign := "outside/" + provider.prefix + "/foreign.bin"
	if _, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(config.Bucket),
		Key:    aws.String(foreign),
		Body:   strings.NewReader("foreign"),
	}); err != nil {
		t.Fatalf("seeding the foreign object: %v", err)
	}
	if _, err := provider.Get(ctx, foreign); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(%q) = %v, want ErrNotFound: the provider must not reach outside its prefix", foreign, err)
	}

	// Deleting through the provider removes only its own object.
	if err := provider.Delete(ctx, name); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(config.Bucket),
		Prefix: aws.String(provider.prefix),
	})
	if err != nil {
		t.Fatalf("ListObjectsV2() error = %v", err)
	}
	if len(listed.Contents) != 0 {
		t.Errorf("the provider prefix still holds %d objects after Delete, want none", len(listed.Contents))
	}
	if _, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(config.Bucket),
		Key:    aws.String(foreign),
	}); err != nil {
		t.Errorf("HeadObject() on the foreign object after the provider Delete error = %v, want it untouched", err)
	}
}

// Objects are written with SSE-S3 so bytes at rest are encrypted by the
// service even if the bucket policy is later loosened.
func TestS3ProviderStoresObjectsServerSideEncrypted(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	provider, err := NewS3Provider(withRunPrefix(config))
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	ctx := context.Background()
	const name = "encrypted.bin"
	if _, err := provider.Put(ctx, name, strings.NewReader("body"), PutOptions{}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	head, err := rawTestS3Client(t, config).HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(config.Bucket),
		Key:    aws.String(ScopeKey(provider.prefix, name)),
	})
	if err != nil {
		t.Fatalf("HeadObject() error = %v", err)
	}
	if head.ServerSideEncryption != types.ServerSideEncryptionAes256 {
		t.Errorf("stored ServerSideEncryption = %q, want %q", head.ServerSideEncryption, types.ServerSideEncryptionAes256)
	}
}

// withRunPrefix scopes a test configuration into a per-run prefix so parallel
// suites sharing one bucket never collide, and exercises the prefix path with
// real nesting.
func withRunPrefix(config Config) Config {
	config.Prefix = "scoped/" + time.Now().UTC().Format("20060102T150405.000000000") + "-s4"
	return config
}

// TestS3ProviderRealAWSSmoke exercises the provider against real AWS. It stays
// out of CI: run it manually against a disposable bucket with credentials from
// the default chain, e.g.
//
//	LIT_LEDGER_TEST_S3_SMOKE_BUCKET=my-disposable-bucket \
//	  AWS_PROFILE=... go test ./internal/storage -run TestS3ProviderRealAWSSmoke
func TestS3ProviderRealAWSSmoke(t *testing.T) {
	bucket := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_S3_SMOKE_BUCKET"))
	if bucket == "" {
		t.Skip("set LIT_LEDGER_TEST_S3_SMOKE_BUCKET to a disposable bucket to smoke-test the S3 provider against real AWS")
	}

	config := Config{
		Kind:       KindS3,
		Bucket:     bucket,
		Region:     firstNonEmpty(strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_S3_REGION")), "us-west-1"),
		PresignTTL: DefaultPresignTTL,
	}
	// The smoke test is a liveness check of real credentials, real signing and
	// real SSE, not a contract re-run; the contract suite owns behavior.
	provider, err := New(config)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx := t.Context()
	name := "lit-ledger-smoke/" + time.Now().UTC().Format("20060102T150405Z") + ".txt"
	if _, err := provider.Put(ctx, name, strings.NewReader("smoke"), PutOptions{ContentType: "text/plain"}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if _, err := provider.Stat(ctx, name); err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if err := provider.Delete(ctx, name); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
}

// TestS3LibraryAssetStoreRoundTrip is the storage-level acceptance for EPUB
// publication on s3 deployments: a copy reserved through
// PutUnpublishedLibraryAsset comes back byte-identical through
// OpenLibraryAsset, a guarded retry replaces it wholesale, and removal takes
// the copy away for every later reader.
func TestS3LibraryAssetStoreRoundTrip(t *testing.T) {
	config := s3TestConfigFromEnv(t)
	ensureS3ContractBucket(t, config)

	provider, err := NewS3Provider(withRunPrefix(config))
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	store := NewS3LibraryAssetStore(provider)
	ctx := t.Context()
	key := "library-asset-" + uuid.NewString() + ".epub"

	payload := append([]byte("PK\x03\x04"), make([]byte, 64*1024)...)
	for i := range payload[4:] {
		payload[i+4] = byte(i % 251)
	}
	if err := store.PutUnpublishedLibraryAsset(ctx, key, bytes.NewReader(payload)); err != nil {
		t.Fatalf("PutUnpublishedLibraryAsset() error = %v", err)
	}

	file, size, err := store.OpenLibraryAsset(ctx, key)
	if err != nil {
		t.Fatalf("OpenLibraryAsset() error = %v", err)
	}
	defer func() { _ = file.Close() }()
	if size != int64(len(payload)) {
		t.Fatalf("OpenLibraryAsset() size = %d, want %d", size, len(payload))
	}
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("reading the published asset: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("the downloaded asset differs from the published bytes: got %d bytes, want %d identical bytes", len(got), len(payload))
	}
	if _, err := file.Seek(4, io.SeekStart); err != nil {
		t.Fatalf("seeking the scratch handle: %v", err)
	}
	window := make([]byte, 8)
	if _, err := file.ReadAt(window, 100); err != nil {
		t.Fatalf("ReadAt on the scratch handle: %v", err)
	}
	if !bytes.Equal(window, payload[100:108]) {
		t.Fatal("ReadAt returned bytes from the wrong offset")
	}
	_ = file.Close()

	// A guarded retry rewrites the whole copy: the ledger re-publishes the
	// same reserved key after an interrupted attempt.
	replacement := append(payload[:4], make([]byte, 32)...)
	if err := store.PutUnpublishedLibraryAsset(ctx, key, bytes.NewReader(replacement)); err != nil {
		t.Fatalf("the guarded retry error = %v", err)
	}
	retry, retrySize, err := store.OpenLibraryAsset(ctx, key)
	if err != nil {
		t.Fatalf("OpenLibraryAsset() after the retry error = %v", err)
	}
	retryBytes, err := io.ReadAll(retry)
	_ = retry.Close()
	if err != nil {
		t.Fatalf("reading the retried asset: %v", err)
	}
	if retrySize != int64(len(replacement)) || !bytes.Equal(retryBytes, replacement) {
		t.Fatalf("the retry left a mixed copy: size %d, want %d with identical bytes", retrySize, len(replacement))
	}

	if err := store.RemoveLibraryAsset(ctx, key); err != nil {
		t.Fatalf("RemoveLibraryAsset() error = %v", err)
	}
	if _, _, err := store.OpenLibraryAsset(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the removed asset opened as %v, want ErrNotFound", err)
	}
	if err := store.RemoveLibraryAsset(ctx, key); err != nil {
		t.Fatalf("a repeated removal error = %v, want idempotent success", err)
	}
}
