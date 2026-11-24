package storage

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Kind selects a storage backend.
type Kind string

const (
	// KindLocal stores objects on the application host's filesystem. It is
	// the development and single-node self-hosted backend.
	KindLocal Kind = "local"

	// KindS3 stores objects in an S3 bucket. It is the AWS production backend.
	KindS3 Kind = "s3"
)

// DefaultPresignTTL is the lifetime of a presigned upload or download URL when
// an operator does not configure one. Short enough that a leaked URL expires
// quickly, long enough for a large part upload on a slow connection.
const DefaultPresignTTL = 15 * time.Minute

// maxPresignTTL is the S3 SigV4 ceiling for a presigned URL. Accepting a
// longer value would produce URLs the backend rejects at use time rather than
// at configuration time.
const maxPresignTTL = 7 * 24 * time.Hour

// Config is the operator-facing storage configuration, already parsed but not
// yet validated. Call [Config.Validate] before constructing a provider.
type Config struct {
	// Kind selects the backend.
	Kind Kind

	// LocalRoot is the directory KindLocal stores objects under.
	LocalRoot string

	// ClamdSocket enables malware scanning through a private Unix-domain socket.
	ClamdSocket string

	// Bucket is the KindS3 bucket name.
	Bucket string

	// Region is the KindS3 bucket region.
	Region string

	// Prefix optionally scopes every key to a bucket sub-path. It is stored
	// without a leading or trailing slash.
	Prefix string

	// Endpoint overrides the S3 service endpoint. It exists so tests can
	// point at an S3-compatible server; production leaves it empty.
	Endpoint string

	// KMSKeyID selects SSE-KMS. Empty means SSE-S3.
	KMSKeyID string

	// PresignTTL is the lifetime of presigned URLs.
	PresignTTL time.Duration

	// Production reports whether this process runs in the managed AWS
	// deployment, where task-local disk is not durable.
	Production bool

	// AllowLocalInProduction is the explicit operator escape hatch for
	// running a production build on durable local disk outside the managed
	// AWS deployment. It exists so a self-hoster is not forced onto S3; it is
	// never a default.
	AllowLocalInProduction bool
}

// Validate reports whether the configuration describes a usable backend.
//
// The production rule is the load-bearing one: the managed AWS runtime is
// disposable, so local storage there silently discards uploaded bytes on every
// replacement. Refusing at configuration time turns that data-loss bug into a
// boot failure the operator sees immediately.
func (c Config) Validate() error {
	if c.ClamdSocket != "" && (c.Kind != KindLocal || !filepath.IsAbs(c.ClamdSocket) || strings.ContainsRune(c.ClamdSocket, 0)) {
		return errors.New("storage: STORAGE_CLAMD_SOCKET requires local storage and an absolute Unix socket path")
	}
	switch c.Kind {
	case KindLocal:
		return c.validateLocal()
	case KindS3:
		return c.validateS3()
	case "":
		return errors.New("storage: kind must be set to \"local\" or \"s3\"")
	default:
		return fmt.Errorf("storage: unknown kind %q, want %q or %q", c.Kind, KindLocal, KindS3)
	}
}

func (c Config) validateLocal() error {
	if strings.TrimSpace(c.LocalRoot) == "" {
		return errors.New("storage: local storage requires a root directory")
	}
	if c.Production && !c.AllowLocalInProduction {
		return errors.New(
			"storage: local storage is not durable in the managed AWS deployment; " +
				"use s3, or set the explicit single-node escape hatch when running production on durable disk",
		)
	}
	return nil
}

func (c Config) validateS3() error {
	if strings.TrimSpace(c.Bucket) == "" {
		return errors.New("storage: s3 storage requires a bucket")
	}
	if strings.TrimSpace(c.Region) == "" {
		return errors.New("storage: s3 storage requires a region")
	}
	if c.PresignTTL <= 0 {
		return errors.New("storage: presign TTL must be positive")
	}
	if c.PresignTTL > maxPresignTTL {
		return fmt.Errorf("storage: presign TTL must not exceed %s", maxPresignTTL)
	}
	if c.Prefix != "" {
		if err := ValidateKey(c.Prefix); err != nil {
			return errors.Join(errors.New("storage: invalid key prefix"), err)
		}
	}
	return nil
}

// NormalizePrefix trims the surrounding slashes and whitespace an operator is
// likely to include, so "/media/" and "media" configure the same prefix.
func NormalizePrefix(prefix string) string {
	return strings.Trim(strings.TrimSpace(prefix), "/")
}

// ScopeKey applies a normalized prefix to a key. An empty prefix returns the
// key unchanged.
func ScopeKey(prefix, key string) string {
	prefix = NormalizePrefix(prefix)
	if prefix == "" {
		return key
	}
	return prefix + "/" + key
}

// ErrProviderUnavailable is returned by [New] for a configured backend this
// build cannot construct.
var ErrProviderUnavailable = errors.New("storage: provider unavailable")

// New constructs the provider described by c, validating it first.
//
// This is the single place a Kind becomes a running backend, so adding the S3
// backend means adding one case here rather than hunting for construction
// sites. The caller closes the returned provider if it implements io.Closer.
func New(c Config) (Provider, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	switch c.Kind {
	case KindLocal:
		return NewLocalProvider(c.LocalRoot)
	case KindS3:
		return nil, fmt.Errorf("%w: the s3 backend is not implemented in this build", ErrProviderUnavailable)
	default:
		// Validate already rejected every other Kind; this arm exists so a
		// future Kind cannot reach here silently returning a nil provider.
		return nil, fmt.Errorf("%w: no constructor for kind %q", ErrProviderUnavailable, c.Kind)
	}
}
