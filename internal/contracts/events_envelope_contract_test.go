package contracts

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// TestEventsEnvelopeContract is a runtime contract over the
// /api/events SSE wire shape. It spins up a minimal *eventbus.Bus +
// *echo.Echo with the production EventsHandler, opens an SSE
// subscription via httptest.Server + http.Get, publishes one synthetic
// Event for every member of [eventbus.KnownTopics], and asserts each
// frame round-trips correctly:
//
//   - The `event:` line equals the topic constant string.
//   - The `data:` payload JSON-decodes to an [eventbus.Event] whose
//     v / topic / action / sequence / timestamp fields are populated.
//   - SSE response headers match the contract:
//     Content-Type: text/event-stream
//     Cache-Control: no-cache
//     X-Accel-Buffering: no
//     Connection: keep-alive
//
// Lives in the `contracts` package as a leaf test so a failure points
// at the wire shape rather than the EventsHandler internals.
func TestEventsEnvelopeContract(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/events", api.NewEventsHandler(bus).Stream)

	server := httptest.NewServer(e)
	t.Cleanup(server.Close)

	// Subscribe with no `topics=` query so the stream receives every
	// known topic the test publishes below.
	req, err := http.NewRequest(http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("http.NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200; body = %s", resp.StatusCode, string(body))
	}

	// Header contract.
	headerExpectations := map[string]string{
		"Content-Type":      "text/event-stream",
		"Cache-Control":     "no-cache",
		"X-Accel-Buffering": "no",
		"Connection":        "keep-alive",
	}
	for name, want := range headerExpectations {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("response header %q = %q, want %q", name, got, want)
		}
	}

	frames := streamFrames(t, resp.Body)

	// Drain the initial keepalive frame so the subscription is
	// definitively live before we publish.
	select {
	case frame, ok := <-frames:
		if !ok {
			t.Fatal("frame channel closed before initial keepalive")
		}
		if !strings.Contains(frame, "keepalive") {
			t.Fatalf("expected initial keepalive frame, got %q", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial keepalive")
	}

	// Publish one event per known topic, capture the resulting wire
	// frame, and assert the envelope round-trips.
	for _, topic := range eventbus.KnownTopics {
		topic := topic
		t.Run(topic, func(t *testing.T) {
			beforePublish := time.Now().Add(-time.Second)
			bus.Publish(context.Background(), eventbus.MustNewEvent(
				topic,
				eventbus.ActionStatus,
				eventbus.WithResource("contract-test", topic),
				eventbus.WithPayload(map[string]any{"contract": topic}),
			))

			select {
			case frame, ok := <-frames:
				if !ok {
					t.Fatal("frame channel closed unexpectedly")
				}
				assertFrameForTopic(t, frame, topic, beforePublish)
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for SSE frame for topic %q", topic)
			}
		})
	}
}

// assertFrameForTopic decodes one SSE frame and asserts the envelope
// shape: the `event:` line equals topic, the `data:` JSON payload has
// non-zero v/topic/action/sequence/timestamp fields, and topic matches.
func assertFrameForTopic(t *testing.T, frame, topic string, beforePublish time.Time) {
	t.Helper()

	var (
		eventLine string
		dataLine  string
	)
	for _, line := range strings.Split(strings.TrimRight(frame, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "event: "):
			eventLine = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			dataLine = strings.TrimPrefix(line, "data: ")
		}
	}
	if eventLine != topic {
		t.Errorf("event line = %q, want %q (frame=%q)", eventLine, topic, frame)
	}
	if dataLine == "" {
		t.Fatalf("missing data line in frame %q", frame)
	}

	var evt eventbus.Event
	if err := json.Unmarshal([]byte(dataLine), &evt); err != nil {
		t.Fatalf("decode data payload: %v (data=%q)", err, dataLine)
	}
	if evt.Version != eventbus.EventVersion {
		t.Errorf("envelope v = %d, want %d", evt.Version, eventbus.EventVersion)
	}
	if evt.Topic != topic {
		t.Errorf("envelope topic = %q, want %q", evt.Topic, topic)
	}
	if evt.Action != eventbus.ActionStatus {
		t.Errorf("envelope action = %q, want %q", evt.Action, eventbus.ActionStatus)
	}
	if evt.Sequence == 0 {
		t.Error("envelope sequence is zero — bus must assign a monotonic seq")
	}
	if evt.Timestamp.IsZero() {
		t.Error("envelope timestamp is zero — bus must stamp publish time")
	}
	if !evt.Timestamp.After(beforePublish) {
		t.Errorf("envelope timestamp %v not after pre-publish marker %v", evt.Timestamp, beforePublish)
	}
	// Also assert the SSE id: line carries the same sequence as the
	// envelope; the wire uses id: <seq>.
	for _, line := range strings.Split(strings.TrimRight(frame, "\n"), "\n") {
		if strings.HasPrefix(line, "id: ") {
			id := strings.TrimPrefix(line, "id: ")
			seq, err := strconv.ParseUint(id, 10, 64)
			if err != nil {
				t.Errorf("non-integer SSE id %q: %v", id, err)
			} else if seq != evt.Sequence {
				t.Errorf("SSE id = %d, envelope seq = %d", seq, evt.Sequence)
			}
		}
	}
}

// streamFrames spawns a reader goroutine that emits one SSE frame at a
// time on the returned channel. The reader exits cleanly on body close.
func streamFrames(t *testing.T, body io.ReadCloser) <-chan string {
	t.Helper()
	frames := make(chan string, 32)
	var once sync.Once
	closeFrames := func() { once.Do(func() { close(frames) }) }
	go func() {
		defer closeFrames()
		reader := bufio.NewReader(body)
		for {
			frame, err := readEnvelopeSSEFrame(reader)
			if err != nil {
				return
			}
			frames <- frame
		}
	}()
	return frames
}

// readEnvelopeSSEFrame reads one SSE frame (bytes up to the terminating
// blank line) from r. EOF on a fresh frame surfaces as io.EOF so the
// reader goroutine can shut down cleanly.
func readEnvelopeSSEFrame(r *bufio.Reader) (string, error) {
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
