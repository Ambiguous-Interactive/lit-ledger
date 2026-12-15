package testutil

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/httpheader"
)

// OpenSSEStream issues req with client, asserts that the response is an SSE
// stream, and returns the response plus a channel of parsed frames.
func OpenSSEStream(tb testing.TB, client *http.Client, req *http.Request) (*http.Response, <-chan string) {
	tb.Helper()
	if req == nil {
		tb.Fatal("OpenSSEStream: request is nil")
	}
	if client == nil {
		client = http.DefaultClient
	}
	//#nosec G704 -- test helper executes a test-constructed request against httptest.Server URLs; production code cannot import internal/testutil.
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	if err := validateSSEStreamResponse(resp, req); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = resp.Body.Close() })
	return resp, StreamSSEFrames(tb, resp.Body)
}

// StreamSSEFrames starts a reader goroutine that emits one SSE frame at a time.
// The reader exits when body is closed or returns an error.
func StreamSSEFrames(tb testing.TB, body io.ReadCloser) <-chan string {
	tb.Helper()
	frames := make(chan string, 32)
	done := make(chan struct{})
	var once sync.Once
	closeFrames := func() { once.Do(func() { close(frames) }) }
	tb.Cleanup(func() { close(done) })

	go func() {
		defer closeFrames()
		reader := bufio.NewReader(body)
		for {
			frame, err := ReadSSEFrame(reader)
			if err != nil {
				return
			}
			select {
			case frames <- frame:
			case <-done:
				return
			}
		}
	}()
	return frames
}

// ReadSSEFrame reads one SSE frame: the bytes up to the terminating blank line.
// EOF on a fresh frame returns io.EOF; EOF after partial frame data returns the
// partial frame.
func ReadSSEFrame(r *bufio.Reader) (string, error) {
	var b strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			if b.Len() > 0 && err == io.EOF {
				return b.String(), nil
			}
			return "", err
		}
		if line == "\n" || line == "\r\n" {
			if b.Len() == 0 {
				continue
			}
			return b.String(), nil
		}
		b.WriteString(line)
	}
}

// WaitForSSEFrameContaining waits for the first frame containing needle and
// returns it. Frames that do not match are ignored until timeout.
func WaitForSSEFrameContaining(tb testing.TB, frames <-chan string, timeout time.Duration, needle, desc string) string {
	tb.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				tb.Fatalf("SSE frame channel closed while waiting for %s containing %q", desc, needle)
			}
			if strings.Contains(frame, needle) {
				return frame
			}
		case <-timer.C:
			tb.Fatalf("timed out waiting for %s containing %q", desc, needle)
		}
	}
}

func validateSSEStreamResponse(resp *http.Response, req *http.Request) error {
	if resp == nil {
		return fmt.Errorf("OpenSSEStream: response is nil")
	}
	method := "<unknown>"
	url := "<unknown>"
	if req != nil {
		method = req.Method
		if req.URL != nil {
			url = req.URL.String()
		}
	}
	if resp.StatusCode != http.StatusOK {
		closeSSEFailureBody(resp)
		return fmt.Errorf("%s %s: status = %d, want %d", method, url, resp.StatusCode, http.StatusOK)
	}
	if got := resp.Header.Get("Content-Type"); !httpheader.MediaTypeEqual(got, "text/event-stream") {
		closeSSEFailureBody(resp)
		return fmt.Errorf("Content-Type = %q, want text/event-stream", got)
	}
	return nil
}

func closeSSEFailureBody(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
}
