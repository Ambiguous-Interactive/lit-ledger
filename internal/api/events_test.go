package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// TestEventsHandlerStreamDeliversPublishedEvent verifies that an event
// published to the bus while a client is subscribed reaches the client
// over SSE within 1 second. The test goes through a real *httptest.Server
// (not echo's in-memory ServeHTTP) so the request hot path includes the
// http.Flusher fan-out the production handler depends on.
func TestEventsHandlerStreamDeliversPublishedEvent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, frames := openEventsStream(t, server.URL+"/api/events?topics=books")
	t.Cleanup(func() { _ = resp.Body.Close() })

	// Allow the subscriber to register before publishing. The subscribe
	// path is synchronous on the server, but the SSE response only flushes
	// headers after Subscribe returns, so reading the first keepalive
	// proves the subscription is live.
	select {
	case frame := <-frames:
		if !strings.Contains(frame, "keepalive") {
			t.Fatalf("expected initial keepalive frame, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial keepalive frame")
	}

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionCreated,
		eventbus.WithResource("book", "42"),
	))

	select {
	case frame := <-frames:
		if !strings.Contains(frame, "event: books") {
			t.Fatalf("expected event frame for topic books, got %q", frame)
		}
		if !strings.Contains(frame, "\"action\":\"created\"") {
			t.Fatalf("expected action=created in payload, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event frame")
	}
}

// TestEventsHandlerStreamRejectsUnknownTopic asserts that an unknown topic
// returns 400 with a structured ValidationError. The handler must NOT open
// a long-lived SSE connection on bad input.
func TestEventsHandlerStreamRejectsUnknownTopic(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, err := http.Get(server.URL + "/api/events?topics=does-not-exist")
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(body, &errResp); err != nil {
		t.Fatalf("decode error response %q: %v", string(body), err)
	}
	if errResp.Error.Code != http.StatusBadRequest {
		t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
	}
	if !strings.Contains(errResp.Error.Message, "topics") {
		t.Fatalf("error.message = %q, want contains \"topics\"", errResp.Error.Message)
	}
}

// TestEventsHandlerStreamNoTopicsSubscribesToAll asserts that a request
// without ?topics= receives events on every topic.
func TestEventsHandlerStreamNoTopicsSubscribesToAll(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, frames := openEventsStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	// Drain the initial keepalive.
	select {
	case <-frames:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial keepalive frame")
	}

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
	))

	select {
	case frame := <-frames:
		if !strings.Contains(frame, "event: jobs") {
			t.Fatalf("expected event frame for topic jobs, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event frame on the all-topics subscription")
	}
}

// TestEventsHandlerStreamCancellationClosesStream verifies that cancelling
// the request context cleanly tears the SSE goroutine down. The test
// asserts the response body channel closes within a bounded interval — a
// stuck handler would leak the goroutine and timeout.
func TestEventsHandlerStreamCancellationClosesStream(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("client.Do: %v", err)
	}

	// Read the initial keepalive then cancel; the body read must EOF
	// promptly once the server-side handler observes the cancellation.
	reader := bufio.NewReader(resp.Body)
	if _, err := readSSEFrame(reader); err != nil {
		_ = resp.Body.Close()
		t.Fatalf("read initial keepalive: %v", err)
	}
	cancel()

	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, resp.Body)
		done <- err
	}()

	select {
	case <-done:
		// success: the stream closed in response to the cancellation
	case <-time.After(2 * time.Second):
		_ = resp.Body.Close()
		t.Fatal("stream did not close within 2s of context cancellation")
	}
	_ = resp.Body.Close()
}

// newEventsTestServer constructs an httptest.Server with a real Echo
// instance and the production EventsHandler wiring.
func newEventsTestServer(t *testing.T, bus *eventbus.Bus) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	handler := api.NewEventsHandler(bus)
	e.GET("/api/events", handler.Stream)
	return httptest.NewServer(e)
}

// openEventsStream issues GET url and returns the raw response plus a
// channel of SSE frames parsed off the wire. Each "frame" is the bytes
// between two blank lines (the SSE record separator).
func openEventsStream(t *testing.T, url string) (*http.Response, <-chan string) {
	t.Helper()
	resp, err := http.Get(url) //nolint:gosec // test fixture; URL controlled by test
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("GET %s: status = %d, body = %s", url, resp.StatusCode, string(body))
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("Content-Type = %q, want text/event-stream; body = %s", got, string(body))
	}

	frames := make(chan string, 8)
	var once sync.Once
	closeFrames := func() { once.Do(func() { close(frames) }) }

	go func() {
		defer closeFrames()
		reader := bufio.NewReader(resp.Body)
		for {
			frame, err := readSSEFrame(reader)
			if err != nil {
				return
			}
			frames <- frame
		}
	}()
	return resp, frames
}

// readSSEFrame reads one SSE frame (the bytes up to and including the
// terminating blank line) from r. EOF on a fresh frame returns io.EOF.
func readSSEFrame(r *bufio.Reader) (string, error) {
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
