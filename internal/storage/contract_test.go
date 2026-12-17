package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// providerContractOptions describes the optional capabilities a concrete
// backend actually has, so the shared suite asserts each provider's real
// contract rather than a lowest-common-denominator fiction.
type providerContractOptions struct {
	// reportsContentType: Stat echoes the content type declared at Put time.
	// The local filesystem has nowhere to store one; S3 does.
	reportsContentType bool

	// multipart: the provider implements MultipartProvider and
	// PresignProvider, so the presigned multipart flows run end to end.
	multipart bool
}

// runProviderContractSuite exercises the [Provider] contract every backend
// must honour, plus the optional capabilities opts declares. The backend and
// S3 suites share it, so a behavior change on one provider that breaks the
// other shows up as the same failing case. Each invocation works inside a
// run-scoped key space, so parallel suites can share one bucket or root.
func runProviderContractSuite(t *testing.T, newProvider func(t *testing.T) Provider, opts providerContractOptions) {
	t.Helper()

	var runSeed [8]byte
	if _, err := rand.Read(runSeed[:]); err != nil {
		t.Fatalf("seeding the run key space: %v", err)
	}
	run := hex.EncodeToString(runSeed[:])
	key := func(name string) string { return "contract/" + run + "/" + name }

	provider := newProvider(t)
	ctx := context.Background()

	// patternData builds content whose bytes vary with position, so a range
	// read served from the wrong offset cannot pass by accident. The low
	// cycle steps through every byte value and the high nibble advances every
	// 256 bytes, so a shift smaller than 4096 bytes always changes the bytes;
	// the arithmetic stays on byte values, which the overflow checks prefer
	// over narrowing casts.
	patternData := func(size int) []byte {
		data := make([]byte, size)
		var low, high byte
		for i := range data {
			if i%256 == 0 {
				high += 16
			}
			data[i] = low ^ high
			low += 31
		}
		return data
	}
	readAll := func(t *testing.T, r io.ReadCloser) string {
		t.Helper()
		defer r.Close()
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("reading object body: %v", err)
		}
		return string(body)
	}

	t.Run("put then get returns the written bytes", func(t *testing.T) {
		t.Parallel()
		data := patternData(1 << 20)
		info, err := provider.Put(ctx, key("roundtrip.bin"), bytes.NewReader(data), PutOptions{})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		if info.Size != int64(len(data)) {
			t.Errorf("Put() size = %d, want %d", info.Size, len(data))
		}
		got, err := provider.Get(ctx, key("roundtrip.bin"))
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if body := readAll(t, got); body != string(data) {
			t.Errorf("Get() returned %d bytes, want the %d written", len(body), len(data))
		}
	})

	t.Run("put replaces an existing object", func(t *testing.T) {
		t.Parallel()
		name := key("replace.bin")
		if _, err := provider.Put(ctx, name, strings.NewReader("first"), PutOptions{}); err != nil {
			t.Fatalf("first Put() error = %v", err)
		}
		second := patternData(4096)
		if _, err := provider.Put(ctx, name, bytes.NewReader(second), PutOptions{}); err != nil {
			t.Fatalf("second Put() error = %v", err)
		}
		got, err := provider.Get(ctx, name)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if body := readAll(t, got); body != string(second) {
			t.Errorf("Get() after replace returned %d bytes, want the replacement content", len(body))
		}
	})

	t.Run("get on a missing object is ErrNotFound", func(t *testing.T) {
		t.Parallel()
		_, err := provider.Get(ctx, key("missing.bin"))
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Get() on a missing object = %v, want ErrNotFound", err)
		}
	})

	t.Run("read range serves the requested window", func(t *testing.T) {
		t.Parallel()
		name := key("ranges.bin")
		data := patternData(64)
		if _, err := provider.Put(ctx, name, bytes.NewReader(data), PutOptions{}); err != nil {
			t.Fatalf("Put() error = %v", err)
		}

		tests := []struct {
			name     string
			offset   int64
			length   int64
			want     string
			wantErr  error
			skipBody bool
		}{
			{name: "whole object", offset: 0, length: -1, want: string(data)},
			{name: "from an offset to the end", offset: 5, length: -1, want: string(data[5:])},
			{name: "middle window", offset: 3, length: 7, want: string(data[3:10])},
			{name: "window reaching past the end", offset: 60, length: 100, want: string(data[60:])},
			{name: "a very large length", offset: 60, length: math.MaxInt64, want: string(data[60:])},
			{name: "zero length", offset: 4, length: 0, want: ""},
			{name: "offset at the object end", offset: int64(len(data)), length: 10, want: ""},
			{name: "offset past the end", offset: int64(len(data)) + 1, wantErr: ErrInvalidRange, skipBody: true},
			{name: "negative offset", offset: -1, wantErr: ErrInvalidRange, skipBody: true},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				r, err := provider.ReadRange(ctx, name, tc.offset, tc.length)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("ReadRange(%d, %d) = %v, want %v", tc.offset, tc.length, err, tc.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatalf("ReadRange(%d, %d) error = %v", tc.offset, tc.length, err)
				}
				if body := readAll(t, r); body != tc.want {
					t.Errorf("ReadRange(%d, %d) returned %d bytes, want %d", tc.offset, tc.length, len(body), len(tc.want))
				}
			})
		}
	})

	t.Run("stat reports the stored object", func(t *testing.T) {
		t.Parallel()
		name := key("stat.bin")
		data := patternData(1234)
		if _, err := provider.Put(ctx, name, bytes.NewReader(data), PutOptions{}); err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		info, err := provider.Stat(ctx, name)
		if err != nil {
			t.Fatalf("Stat() error = %v", err)
		}
		if info.Key != name {
			t.Errorf("Stat() key = %q, want %q", info.Key, name)
		}
		if info.Size != int64(len(data)) {
			t.Errorf("Stat() size = %d, want %d", info.Size, len(data))
		}
		if info.ModifiedAt.IsZero() {
			t.Error("Stat() reported a zero modification time")
		}
		if _, err := provider.Stat(ctx, key("stat-missing.bin")); !errors.Is(err, ErrNotFound) {
			t.Errorf("Stat() on a missing object = %v, want ErrNotFound", err)
		}
	})

	t.Run("put reports the declared content type", func(t *testing.T) {
		t.Parallel()
		info, err := provider.Put(ctx, key("typed.bin"), strings.NewReader("x"), PutOptions{ContentType: "application/epub+zip"})
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		if info.ContentType != "application/epub+zip" {
			t.Errorf("Put() content type = %q, want the declared type", info.ContentType)
		}
	})

	t.Run("stat echoes the stored content type", func(t *testing.T) {
		if !opts.reportsContentType {
			t.Skip("this backend does not persist a declared content type")
		}
		t.Parallel()
		name := key("stat-typed.bin")
		if _, err := provider.Put(ctx, name, strings.NewReader("x"), PutOptions{ContentType: "application/epub+zip"}); err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		info, err := provider.Stat(ctx, name)
		if err != nil {
			t.Fatalf("Stat() error = %v", err)
		}
		if info.ContentType != "application/epub+zip" {
			t.Errorf("Stat() content type = %q, want the declared type", info.ContentType)
		}
	})

	t.Run("delete removes the object and is idempotent", func(t *testing.T) {
		t.Parallel()
		name := key("delete.bin")
		if _, err := provider.Put(ctx, name, strings.NewReader("x"), PutOptions{}); err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		if err := provider.Delete(ctx, name); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if _, err := provider.Get(ctx, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get() after Delete = %v, want ErrNotFound", err)
		}
		if err := provider.Delete(ctx, name); err != nil {
			t.Errorf("Delete() of an already deleted object = %v, want nil", err)
		}
	})

	t.Run("invalid keys are rejected before the backend", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"", "/absolute", "../escape", "double//slash"} {
			if _, err := provider.Get(ctx, name); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Get(%q) = %v, want ErrInvalidKey", name, err)
			}
			if _, err := provider.Stat(ctx, name); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Stat(%q) = %v, want ErrInvalidKey", name, err)
			}
			if err := provider.Delete(ctx, name); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Delete(%q) = %v, want ErrInvalidKey", name, err)
			}
			if _, err := provider.Put(ctx, name, strings.NewReader("x"), PutOptions{}); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("Put(%q) = %v, want ErrInvalidKey", name, err)
			}
			if _, err := provider.ReadRange(ctx, name, 0, -1); !errors.Is(err, ErrInvalidKey) {
				t.Errorf("ReadRange(%q) = %v, want ErrInvalidKey", name, err)
			}
		}
	})

	t.Run("optional capabilities match the backend", func(t *testing.T) {
		t.Parallel()
		_, isMultipart := provider.(MultipartProvider)
		_, isPresign := provider.(PresignProvider)
		if opts.multipart {
			if !isMultipart {
				t.Error("provider does not implement MultipartProvider, want it for large uploads")
			}
			if !isPresign {
				t.Error("provider does not implement PresignProvider, want it for client-side transfers")
			}
			return
		}
		if isMultipart {
			t.Error("provider implements MultipartProvider; it has no multipart backend")
		}
		if isPresign {
			t.Error("provider implements PresignProvider; it cannot mint signed URLs")
		}
	})

	if !opts.multipart {
		return
	}

	t.Run("presigned multipart upload assembles the parts", func(t *testing.T) {
		t.Parallel()
		mp, ok := provider.(MultipartProvider)
		if !ok {
			t.Fatal("provider does not implement MultipartProvider")
		}
		pp, ok := provider.(PresignProvider)
		if !ok {
			t.Fatal("provider does not implement PresignProvider")
		}

		name := key("multipart.bin")
		uploadID, err := mp.CreateMultipartUpload(ctx, name, PutOptions{ContentType: "application/epub+zip"})
		if err != nil {
			t.Fatalf("CreateMultipartUpload() error = %v", err)
		}

		// Two parts of deliberately different, odd sizes, with the first at
		// the S3 five-mebibyte floor for non-final parts: the assembler must
		// preserve the given order and every boundary byte.
		first := patternData(5*1024*1024 + 13)
		second := patternData(1024*1024 + 7)
		var parts []Part
		for i, body := range [][]byte{first, second} {
			url, err := pp.PresignUploadPart(ctx, name, uploadID, i+1, 5*time.Minute)
			if err != nil {
				t.Fatalf("PresignUploadPart(part %d) error = %v", i+1, err)
			}
			etag := putPresigned(t, url, body)
			parts = append(parts, Part{PartNumber: i + 1, ETag: etag})
		}

		info, err := mp.CompleteMultipartUpload(ctx, name, uploadID, parts)
		if err != nil {
			t.Fatalf("CompleteMultipartUpload() error = %v", err)
		}
		want := append(append([]byte{}, first...), second...)
		if info.Size != int64(len(want)) {
			t.Errorf("CompleteMultipartUpload() size = %d, want %d", info.Size, len(want))
		}

		got, err := provider.Get(ctx, name)
		if err != nil {
			t.Fatalf("Get() after complete error = %v", err)
		}
		if body := readAll(t, got); body != string(want) {
			t.Errorf("Get() after complete returned %d bytes, want the assembled %d", len(body), len(want))
		}

		stat, err := provider.Stat(ctx, name)
		if err != nil {
			t.Fatalf("Stat() after complete error = %v", err)
		}
		if stat.Size != int64(len(want)) {
			t.Errorf("Stat() after complete size = %d, want %d", stat.Size, len(want))
		}
		if opts.reportsContentType && stat.ContentType != "application/epub+zip" {
			t.Errorf("Stat() after complete content type = %q, want the declared type", stat.ContentType)
		}
	})

	t.Run("aborting an unknown multipart upload is not an error", func(t *testing.T) {
		t.Parallel()
		mp, ok := provider.(MultipartProvider)
		if !ok {
			t.Fatal("provider does not implement MultipartProvider")
		}
		if err := mp.AbortMultipartUpload(ctx, key("never-created.bin"), "no-such-upload-id"); err != nil {
			t.Errorf("AbortMultipartUpload() on an unknown upload = %v, want nil", err)
		}
	})

	t.Run("presigned download serves the object", func(t *testing.T) {
		t.Parallel()
		pp, ok := provider.(PresignProvider)
		if !ok {
			t.Fatal("provider does not implement PresignProvider")
		}
		name := key("download.bin")
		data := patternData(2048)
		if _, err := provider.Put(ctx, name, bytes.NewReader(data), PutOptions{ContentType: "application/epub+zip"}); err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		url, err := pp.PresignDownload(ctx, name, 5*time.Minute)
		if err != nil {
			t.Fatalf("PresignDownload() error = %v", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatalf("building the presigned download request: %v", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET of the presigned URL error = %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET of the presigned URL status = %d, want 200", resp.StatusCode)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("reading the presigned response body: %v", err)
		}
		if string(body) != string(data) {
			t.Errorf("presigned download returned %d bytes, want %d", len(body), len(data))
		}
		if opts.reportsContentType && resp.Header.Get("Content-Type") != "application/epub+zip" {
			t.Errorf("presigned download content type = %q, want the declared type", resp.Header.Get("Content-Type"))
		}
	})
}

// putPresigned uploads one multipart part to a presigned URL and returns the
// stored part's ETag, which CompleteMultipartUpload assembles by.
func putPresigned(t *testing.T, url string, body []byte) string {
	t.Helper()

	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("building the part PUT request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT of the presigned part URL error = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT of the presigned part URL status = %d, want 200", resp.StatusCode)
	}
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)
	if etag == "" {
		t.Fatal("PUT of the presigned part URL returned no ETag")
	}
	return etag
}
