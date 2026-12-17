package eventbus

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// keepAliveLine is the SSE comment line used to keep proxies and clients
// from reaping the connection during quiet periods.
const keepAliveLine = ": keepalive\n\n"

// KeepAliveLine returns the SSE comment string used for periodic
// keep-alives. Handlers should write it on a fixed-period ticker
// (typically every 30 seconds) to defeat reverse-proxy idle timeouts.
func KeepAliveLine() string {
	return keepAliveLine
}

// WriteSSE serializes event in SSE wire format and writes it to w,
// flushing via flusher when non-nil. The wire format is:
//
//	event: <topic>
//	id: <sequence>
//	data: <json>
//
// followed by a blank line. JSON marshal errors are returned wrapped;
// IO errors propagate as-is so callers can drop the connection.
func WriteSSE(w io.Writer, flusher http.Flusher, event Event) error {
	if w == nil {
		return fmt.Errorf("eventbus: WriteSSE: writer is nil")
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("eventbus: marshal event: %w", err)
	}

	// Build the frame in one fmt.Fprintf to minimize partial-write windows
	// and so a single failure surfaces all three header lines together.
	if _, err := fmt.Fprintf(w, "event: %s\nid: %s\ndata: %s\n\n",
		event.Topic, strconv.FormatUint(event.Sequence, 10), data); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}

// WriteKeepAlive writes a single SSE keep-alive comment to w and flushes.
// Returns the underlying IO error if the write fails.
func WriteKeepAlive(w io.Writer, flusher http.Flusher) error {
	if w == nil {
		return fmt.Errorf("eventbus: WriteKeepAlive: writer is nil")
	}
	if _, err := io.WriteString(w, keepAliveLine); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}
