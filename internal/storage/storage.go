// Package storage defines the provider-agnostic blob boundary for user
// library files. Durable metadata (ownership, authorization, scan state,
// checksums) lives in the database; a Provider holds only bytes, addressed by
// an opaque storage key.
//
// The interface is deliberately narrow. Capabilities that only some backends
// offer — multipart upload and presigned URLs — are separate optional
// interfaces so a caller must ask for them explicitly rather than discover at
// runtime that the configured provider returns "unsupported".
package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrNotFound is returned by Provider methods when no object exists at the
// requested key. Callers distinguish "absent" from "failed" with errors.Is.
var ErrNotFound = errors.New("storage: object not found")

// ErrInvalidKey is returned when a storage key violates [ValidateKey].
var ErrInvalidKey = errors.New("storage: invalid key")

// ErrInvalidRange is returned by [Provider.ReadRange] when the requested
// window cannot be served at all for the stored object — a negative offset or
// an offset past the object end. A window that merely extends past the object
// end is not an error: it is capped at the last stored byte, matching HTTP
// range semantics and the local provider's behavior.
var ErrInvalidRange = errors.New("storage: invalid range")

// MaxKeyLength bounds a storage key at the S3 object-key limit so a key that
// a local provider accepts cannot become unstorable after a migration to S3.
const MaxKeyLength = 1024

// ObjectInfo describes a stored object. Size is authoritative; ContentType is
// whatever the caller declared at write time and is NOT a substitute for
// server-side content sniffing during upload scanning.
type ObjectInfo struct {
	Key         string
	Size        int64
	ContentType string
	ModifiedAt  time.Time
}

// PutOptions carries per-write metadata. A zero value is valid and means "no
// declared content type".
type PutOptions struct {
	// ContentType is the caller-declared media type. It is stored alongside
	// the object where the backend supports it and echoed back by Stat.
	ContentType string
}

// Provider is the minimum every storage backend implements. Implementations
// must be safe for concurrent use.
//
// Every method validates its key through [ValidateKey] and returns
// [ErrInvalidKey] before touching the backend, so a caller cannot use a
// traversal-shaped key to escape a provider's root.
type Provider interface {
	// Put writes r to key, replacing any existing object atomically from the
	// perspective of concurrent readers. It reports the stored object.
	Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (ObjectInfo, error)

	// Get opens the whole object. The caller closes the returned reader.
	Get(ctx context.Context, key string) (io.ReadCloser, error)

	// ReadRange opens length bytes starting at offset. A negative length
	// means "to the end of the object". A window that extends past the object
	// end is capped at the last stored byte; an offset past the object end
	// returns [ErrInvalidRange], as does a negative offset. The caller closes
	// the reader.
	ReadRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)

	// Stat reports the object without opening its body.
	Stat(ctx context.Context, key string) (ObjectInfo, error)

	// Delete removes the object. Deleting a key that does not exist is not an
	// error, so cleanup paths are idempotent.
	Delete(ctx context.Context, key string) error
}

// MultipartProvider is implemented by backends that can accept a large object
// as independently uploaded parts. The local filesystem provider does not
// implement it: a single streaming Put already avoids buffering, and emulating
// multipart locally would add failure modes without removing any.
type MultipartProvider interface {
	Provider

	// CreateMultipartUpload begins an upload and returns its backend upload
	// ID, which the caller persists for completion or abort.
	CreateMultipartUpload(ctx context.Context, key string, opts PutOptions) (string, error)

	// CompleteMultipartUpload assembles previously uploaded parts, in the
	// given order, into the object at key.
	CompleteMultipartUpload(ctx context.Context, key, uploadID string, parts []Part) (ObjectInfo, error)

	// AbortMultipartUpload discards an in-flight upload and its parts.
	// Aborting an unknown upload ID is not an error.
	AbortMultipartUpload(ctx context.Context, key, uploadID string) error
}

// PresignProvider is implemented by backends that can hand a client a
// time-limited URL, so large transfers bypass the application's data path.
type PresignProvider interface {
	Provider

	// PresignUploadPart returns a URL the client PUTs one part to.
	// Part numbers are 1-based, matching the S3 convention.
	PresignUploadPart(ctx context.Context, key, uploadID string, partNumber int, ttl time.Duration) (string, error)

	// PresignDownload returns a URL the client GETs the object from.
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// Part identifies one uploaded piece of a multipart upload. ETag is the
// backend-supplied validator returned when the part was written.
type Part struct {
	PartNumber int
	ETag       string
}

// ValidateKey reports whether key is a well-formed storage key.
//
// A key is a non-empty, slash-separated, relative path whose segments are all
// non-empty and are neither "." nor "..". Backslashes are rejected outright so
// a key can never be reinterpreted as a Windows path separator when a local
// provider maps it onto the filesystem. This is the single chokepoint that
// keeps key handling identical across backends: S3 would happily store
// "../../etc/passwd" as a literal key, while a local provider would traverse
// with it, so the boundary refuses the shape rather than relying on each
// backend to be defensive.
func ValidateKey(key string) error {
	switch {
	case key == "":
		return errors.New("storage: key must not be empty")
	case len(key) > MaxKeyLength:
		return errors.New("storage: key exceeds the maximum length")
	case !utf8.ValidString(key):
		return errors.New("storage: key must be valid UTF-8")
	case strings.ContainsRune(key, '\\'):
		return errors.New("storage: key must not contain a backslash")
	case strings.HasPrefix(key, "/"):
		return errors.New("storage: key must be relative")
	}

	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return errors.New("storage: key must not contain control characters")
		}
	}

	for _, segment := range strings.Split(key, "/") {
		switch segment {
		case "":
			return errors.New("storage: key must not contain an empty path segment")
		case ".", "..":
			return errors.New("storage: key must not contain a relative path segment")
		}
	}
	return nil
}

// invalidKey wraps a ValidateKey failure so callers can match ErrInvalidKey
// while still seeing which rule the key broke.
func invalidKey(err error) error {
	return errors.Join(ErrInvalidKey, err)
}
