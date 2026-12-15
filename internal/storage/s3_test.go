package storage

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/smithy-go"
	awshttp "github.com/aws/smithy-go/transport/http"
)

func s3TranslateFixture() *S3Provider {
	return &S3Provider{bucket: "fixture"}
}

// A missing object reaches callers as the provider-neutral ErrNotFound
// whether the backend reports a 404 status, a NoSuchKey code, or
// HeadObject's NotFound code; everything else passes through.
func TestS3TranslateMapsMissingObjectToErrNotFound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		err         error
		wantMissing bool
	}{
		{
			name:        "404 response status",
			err:         &awshttp.ResponseError{Response: &awshttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}}, Err: errors.New("head gone")},
			wantMissing: true,
		},
		{
			name:        "NoSuchKey api code",
			err:         &smithy.GenericAPIError{Code: "NoSuchKey", Message: "gone"},
			wantMissing: true,
		},
		{
			name:        "NotFound api code",
			err:         &smithy.GenericAPIError{Code: "NotFound", Message: "head gone"},
			wantMissing: true,
		},
		{
			name:        "404 with a NoSuchKey code together",
			err:         &awshttp.ResponseError{Response: &awshttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}}, Err: &smithy.GenericAPIError{Code: "NoSuchKey"}},
			wantMissing: true,
		},
		{
			name:        "another api error passes through",
			err:         &smithy.GenericAPIError{Code: "AccessDenied", Message: "no"},
			wantMissing: false,
		},
		{
			name:        "another status passes through",
			err:         &awshttp.ResponseError{Response: &awshttp.Response{Response: &http.Response{StatusCode: http.StatusInsufficientStorage}}, Err: errors.New("full")},
			wantMissing: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := s3TranslateFixture().translate("library/book.epub", "opening object", tc.err)
			if tc.wantMissing && !errors.Is(err, ErrNotFound) {
				t.Fatalf("translate() = %v, want it to match ErrNotFound", err)
			}
			if !tc.wantMissing {
				if errors.Is(err, ErrNotFound) {
					t.Fatalf("translate() = %v, want it to pass through without ErrNotFound", err)
				}
				if !errors.Is(err, tc.err) {
					t.Errorf("translate() = %v, want the original error retained for diagnostics", err)
				}
			}
		})
	}
}

func TestS3CheckPartNumber(t *testing.T) {
	t.Parallel()

	for _, partNumber := range []int{1, 2, 9999, s3MaxPartNumber} {
		if err := checkPartNumber(partNumber); err != nil {
			t.Errorf("checkPartNumber(%d) = %v, want nil", partNumber, err)
		}
	}
	for _, partNumber := range []int{0, -1, s3MaxPartNumber + 1} {
		if err := checkPartNumber(partNumber); err == nil {
			t.Errorf("checkPartNumber(%d) = nil, want an error", partNumber)
		}
	}
}

func TestS3ClampPresignTTL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ttl  time.Duration
		want time.Duration
	}{
		{name: "short ttl passes through", ttl: time.Minute, want: time.Minute},
		{name: "the ceiling passes through", ttl: maxPresignTTL, want: maxPresignTTL},
		{name: "past the ceiling is clamped", ttl: maxPresignTTL + time.Hour, want: maxPresignTTL},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := clampPresignTTL(tc.ttl); got != tc.want {
				t.Fatalf("clampPresignTTL(%s) = %s, want %s", tc.ttl, got, tc.want)
			}
		})
	}
}

func TestS3NonEmptyString(t *testing.T) {
	t.Parallel()

	if got := nonEmptyString(""); got != nil {
		t.Errorf("nonEmptyString(\"\") = %v, want nil so no empty header is sent", aws.ToString(got))
	}
	if got := nonEmptyString("application/epub+zip"); aws.ToString(got) != "application/epub+zip" {
		t.Errorf("nonEmptyString(content type) = %v, want the value", got)
	}
}

// The provider constructs its presigner from its client, so every presigned
// URL inherits the same endpoint and path-style decision as the API calls.
func TestS3PresignerIsBuiltFromTheConfiguredClient(t *testing.T) {
	t.Parallel()

	config := validS3Config()
	config.Endpoint = "http://127.0.0.1:9000"
	provider, err := NewS3Provider(config)
	if err != nil {
		t.Fatalf("NewS3Provider() error = %v", err)
	}
	if provider.presigner == nil {
		t.Fatal("NewS3Provider() left the presigner unset; presigned transfers would fail")
	}
	if provider.client == nil {
		t.Fatal("NewS3Provider() left the client unset")
	}
	// Options are opaque once the client is built; the observable contract —
	// presigned URLs carrying the custom endpoint — is asserted by the
	// contract suite against MinIO. Here only the wiring is pinned.
}
