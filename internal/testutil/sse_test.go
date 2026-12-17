package testutil

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestValidateSSEStreamResponseFailurePathsDoNotReadBodies(t *testing.T) {
	t.Parallel()

	req := &http.Request{
		Method: http.MethodGet,
		URL:    &url.URL{Scheme: "http", Host: "example.test", Path: "/stream"},
	}

	tests := []struct {
		name       string
		resp       func(body *recordingReadCloser) *http.Response
		wantErrSub string
	}{
		{
			name: "non-200 with finite-looking body",
			resp: func(body *recordingReadCloser) *http.Response {
				return &http.Response{
					StatusCode:    http.StatusServiceUnavailable,
					Header:        http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:          body,
					ContentLength: 1024,
				}
			},
			wantErrSub: "status = 503, want 200",
		},
		{
			name: "wrong content type on open stream",
			resp: func(body *recordingReadCloser) *http.Response {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/plain"}},
					Body:       body,
				}
			},
			wantErrSub: `Content-Type = "text/plain", want text/event-stream`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			body := &recordingReadCloser{}
			err := validateSSEStreamResponse(tc.resp(body), req)
			if err == nil {
				t.Fatal("validateSSEStreamResponse returned nil error")
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("error = %q, want contains %q", err.Error(), tc.wantErrSub)
			}

			if !body.closed {
				t.Fatal("failure response body was not closed")
			}
			if body.readCount > 0 {
				t.Fatal("failure response body was read")
			}
		})
	}
}

func TestValidateSSEStreamResponseSuccessLeavesBodyOpen(t *testing.T) {
	t.Parallel()

	body := &recordingReadCloser{}
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       body,
	}
	if err := validateSSEStreamResponse(resp, nil); err != nil {
		t.Fatalf("validateSSEStreamResponse: %v", err)
	}
	if body.closed {
		t.Fatal("successful SSE response body was closed")
	}
	if body.readCount > 0 {
		t.Fatal("successful SSE response body was read")
	}
}

// TestValidateSSEStreamResponseAcceptsParameterizedContentType pins that
// a valid text/event-stream media type carrying parameters (charset) or
// differing ASCII case is accepted — the original exact-string check
// rejected these spuriously.
func TestValidateSSEStreamResponseAcceptsParameterizedContentType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contentType string
	}{
		{name: "charset param", contentType: "text/event-stream; charset=utf-8"},
		{name: "mixed case", contentType: "Text/Event-Stream"},
		{name: "mixed case with param", contentType: "Text/Event-Stream; charset=UTF-8"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := &recordingReadCloser{}
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{tc.contentType}},
				Body:       body,
			}
			if err := validateSSEStreamResponse(resp, nil); err != nil {
				t.Fatalf("validateSSEStreamResponse(%q): %v", tc.contentType, err)
			}
			if body.closed {
				t.Fatalf("body closed for accepted Content-Type %q", tc.contentType)
			}
		})
	}
}

// TestReadSSEFrameLargePayloadRoundTrips empirically refutes the claim
// that ReadSSEFrame drops or corrupts frames larger than the default 4KB
// bufio buffer. ReadString loops over ReadSlice internally, accumulating
// ErrBufferFull fragments, so an arbitrarily long line round-trips
// intact.
func TestReadSSEFrameLargePayloadRoundTrips(t *testing.T) {
	t.Parallel()

	payload := strings.Repeat("x", 100*1024) // far beyond bufio's 4096-byte default.
	raw := "data: " + payload + "\n\n"

	reader := bufio.NewReader(strings.NewReader(raw))
	frame, err := ReadSSEFrame(reader)
	if err != nil {
		t.Fatalf("ReadSSEFrame: %v", err)
	}
	want := "data: " + payload + "\n"
	if frame != want {
		t.Fatalf("large payload mismatch: %s", describeFrameDivergence(frame, want))
	}
}

func TestReadSSEFrameLineEndingsAndMultiLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "lf", raw: "data: a\n\n", want: "data: a\n"},
		{name: "crlf parses like lf", raw: "data: a\r\n\r\n", want: "data: a\r\n"},
		{name: "multi-line frame", raw: "event: x\ndata: a\ndata: b\n\n", want: "event: x\ndata: a\ndata: b\n"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader := bufio.NewReader(strings.NewReader(tc.raw))
			frame, err := ReadSSEFrame(reader)
			if err != nil {
				t.Fatalf("ReadSSEFrame: %v", err)
			}
			if frame != tc.want {
				t.Fatalf("frame = %q, want %q", frame, tc.want)
			}
		})
	}
}

// TestStreamSSEFramesLargePayloadRoundTrips drives the same large-frame
// payload through the goroutine-backed StreamSSEFrames path (which needs
// a real *testing.T for tb.Cleanup) to prove the end-to-end stream emits
// the frame byte-for-byte.
func TestStreamSSEFramesLargePayloadRoundTrips(t *testing.T) {
	t.Parallel()

	payload := strings.Repeat("y", 200*1024)
	raw := "data: " + payload + "\n\n"
	frames := StreamSSEFrames(t, io.NopCloser(strings.NewReader(raw)))

	select {
	case frame, ok := <-frames:
		if !ok {
			t.Fatal("frame channel closed before emitting the large frame")
		}
		want := "data: " + payload + "\n"
		if frame != want {
			t.Fatalf("large payload corrupted in stream: %s", describeFrameDivergence(frame, want))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for large SSE frame")
	}
}

// describeFrameDivergence reports the first index at which got and want
// differ (with the surrounding bytes) so an equal-length-but-different
// payload is diagnosable, not just a length mismatch.
func describeFrameDivergence(got, want string) string {
	if got == want {
		return "frames are equal"
	}
	n := len(got)
	if len(want) < n {
		n = len(want)
	}
	for i := 0; i < n; i++ {
		if got[i] != want[i] {
			lo := i - 8
			if lo < 0 {
				lo = 0
			}
			return fmt.Sprintf(
				"len(got)=%d len(want)=%d; first diff at index %d: got %q want %q",
				len(got), len(want), i, got[lo:i+1], want[lo:i+1],
			)
		}
	}
	return fmt.Sprintf(
		"len(got)=%d len(want)=%d; identical through index %d (one is a prefix of the other)",
		len(got), len(want), n,
	)
}

type recordingReadCloser struct {
	readCount int
	closed    bool
}

func (r *recordingReadCloser) Read(_ []byte) (int, error) {
	r.readCount++
	return 0, io.EOF
}

func (r *recordingReadCloser) Close() error {
	r.closed = true
	return nil
}
