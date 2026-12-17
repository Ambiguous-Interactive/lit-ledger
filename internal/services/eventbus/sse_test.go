package eventbus

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestKeepAliveLine(t *testing.T) {
	t.Parallel()

	if got := KeepAliveLine(); got != ": keepalive\n\n" {
		t.Errorf("KeepAliveLine = %q", got)
	}
}

func TestWriteSSEFormatByteForByte(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	evt := Event{
		Version:   EventVersion,
		Topic:     TopicBooks,
		Action:    ActionCreated,
		Resource:  &Resource{Type: "book", ID: "42"},
		Timestamp: time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC),
		Sequence:  7,
	}
	if err := WriteSSE(rec, rec, evt); err != nil {
		t.Fatalf("WriteSSE: %v", err)
	}

	body := rec.Body.String()
	if !strings.HasPrefix(body, "event: books\n") {
		t.Errorf("missing event line; body = %q", body)
	}
	if !strings.Contains(body, "\nid: 7\n") {
		t.Errorf("missing id line; body = %q", body)
	}
	if !strings.HasSuffix(body, "\n\n") {
		t.Errorf("frame must end with blank line; body = %q", body)
	}

	// Extract the data: line and verify it round-trips to the same event.
	const dataPrefix = "data: "
	idx := strings.Index(body, dataPrefix)
	if idx == -1 {
		t.Fatalf("no data line in %q", body)
	}
	dataLine := body[idx+len(dataPrefix):]
	dataLine = strings.TrimSuffix(dataLine, "\n\n")
	var decoded Event
	if err := json.Unmarshal([]byte(dataLine), &decoded); err != nil {
		t.Fatalf("data not JSON: %v\n%s", err, dataLine)
	}
	if decoded.Topic != evt.Topic || decoded.Sequence != evt.Sequence {
		t.Errorf("decoded mismatch: %+v", decoded)
	}
	if !rec.Flushed {
		t.Error("flusher.Flush was not called")
	}
}

func TestWriteSSENilWriter(t *testing.T) {
	t.Parallel()

	err := WriteSSE(nil, nil, Event{Topic: TopicBooks})
	if err == nil {
		t.Fatal("expected error for nil writer")
	}
}

// nonMarshalableWriter satisfies io.Writer; we use it with a JSON value
// that fails to marshal so we cover the marshal-error wrap.
type capturingWriter struct{ data []byte }

func (c *capturingWriter) Write(p []byte) (int, error) {
	c.data = append(c.data, p...)
	return len(p), nil
}

func TestWriteSSEMarshalErrorWrapped(t *testing.T) {
	t.Parallel()

	w := &capturingWriter{}
	evt := Event{Topic: TopicJobs, Payload: json.RawMessage(`{invalid`)}
	err := WriteSSE(w, nil, evt)
	if err == nil {
		t.Fatal("expected marshal error")
	}
	if !strings.Contains(err.Error(), "marshal event") {
		t.Errorf("error missing wrap context: %v", err)
	}
	if len(w.data) != 0 {
		t.Errorf("writer should be untouched on marshal error, got %q", w.data)
	}
}

// errWriter returns a fixed error on Write so we can exercise the IO
// failure branch of WriteSSE.
type errWriter struct{ err error }

func (e errWriter) Write(_ []byte) (int, error) { return 0, e.err }

func TestWriteSSEIOErrorPropagates(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("disk on fire")
	err := WriteSSE(errWriter{err: sentinel}, nil, Event{Topic: TopicBooks, Sequence: 1})
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want chain containing sentinel", err)
	}
}

func TestWriteKeepAliveFlushes(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	if err := WriteKeepAlive(rec, rec); err != nil {
		t.Fatalf("WriteKeepAlive: %v", err)
	}
	if rec.Body.String() != ": keepalive\n\n" {
		t.Errorf("body = %q", rec.Body.String())
	}
	if !rec.Flushed {
		t.Error("flush not called")
	}
}

func TestWriteKeepAliveNilWriter(t *testing.T) {
	t.Parallel()

	if err := WriteKeepAlive(nil, nil); err == nil {
		t.Fatal("expected error for nil writer")
	}
}

// Ensure the helpers compose with the standard library http.Flusher
// interface (compile-time assurance).
var _ http.Flusher = (*httptest.ResponseRecorder)(nil)
var _ io.Writer = (*httptest.ResponseRecorder)(nil)
