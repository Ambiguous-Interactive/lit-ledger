package eventbus

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNewEventDefaults(t *testing.T) {
	t.Parallel()

	evt, err := NewEvent(TopicBooks, ActionCreated)
	if err != nil {
		t.Fatalf("NewEvent returned err: %v", err)
	}
	if evt.Version != EventVersion {
		t.Errorf("default Version = %d, want %d", evt.Version, EventVersion)
	}
	if evt.Topic != TopicBooks {
		t.Errorf("Topic = %q, want %q", evt.Topic, TopicBooks)
	}
	if evt.Action != ActionCreated {
		t.Errorf("Action = %q, want %q", evt.Action, ActionCreated)
	}
}

func TestNewEventOptions(t *testing.T) {
	t.Parallel()

	type payload struct {
		Title string `json:"title"`
		ID    int64  `json:"id"`
	}
	keys := [][]string{{"books"}, {"books", "42"}, {"dashboard", "stats"}}
	ts := time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC)

	evt, err := NewEvent(TopicBooks, ActionCreated,
		WithResource("book", "42"),
		WithInvalidate(keys[0], keys[1]),
		WithInvalidate(keys[2]),
		WithPayload(payload{Title: "Dune", ID: 42}),
		WithTimestamp(ts),
	)
	if err != nil {
		t.Fatalf("NewEvent: %v", err)
	}
	if evt.Resource == nil || *evt.Resource != (Resource{Type: "book", ID: "42"}) {
		t.Errorf("Resource = %+v", evt.Resource)
	}
	if len(evt.Invalidate) != 3 {
		t.Fatalf("Invalidate len = %d, want 3", len(evt.Invalidate))
	}
	if !evt.Timestamp.Equal(ts) {
		t.Errorf("Timestamp = %v, want %v", evt.Timestamp, ts)
	}

	var got payload
	if err := json.Unmarshal(evt.Payload, &got); err != nil {
		t.Fatalf("payload not JSON: %v", err)
	}
	if got.Title != "Dune" || got.ID != 42 {
		t.Errorf("payload = %+v", got)
	}
}

func TestWithPayloadRawMessagePassthrough(t *testing.T) {
	t.Parallel()

	raw := json.RawMessage(`{"already":"json"}`)
	evt, err := NewEvent(TopicJobs, ActionProgress, WithPayload(raw))
	if err != nil {
		t.Fatalf("NewEvent: %v", err)
	}
	if string(evt.Payload) != string(raw) {
		t.Errorf("payload = %q, want %q", evt.Payload, raw)
	}
}

func TestWithPayloadNilNoOp(t *testing.T) {
	t.Parallel()

	evt, err := NewEvent(TopicJobs, ActionProgress, WithPayload(nil))
	if err != nil {
		t.Fatalf("NewEvent: %v", err)
	}
	if evt.Payload != nil {
		t.Errorf("payload = %q, want nil", evt.Payload)
	}
}

func TestWithPayloadMarshalError(t *testing.T) {
	t.Parallel()

	// channels are not JSON-marshalable.
	_, err := NewEvent(TopicJobs, ActionProgress, WithPayload(make(chan int)))
	if err == nil {
		t.Fatal("expected marshal error, got nil")
	}
	if !strings.Contains(err.Error(), "marshal payload") {
		t.Errorf("error = %v, want it to mention marshal payload", err)
	}
}

func TestNewEventNilOptionTolerated(t *testing.T) {
	t.Parallel()

	evt, err := NewEvent(TopicBooks, ActionCreated, nil)
	if err != nil {
		t.Fatalf("NewEvent with nil option: %v", err)
	}
	if evt.Topic != TopicBooks {
		t.Errorf("Topic = %q", evt.Topic)
	}
}

func TestMustNewEventPanicsOnError(t *testing.T) {
	t.Parallel()

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic, got none")
		}
	}()
	_ = MustNewEvent(TopicBooks, ActionCreated, WithPayload(make(chan int)))
}

func TestEventJSONRoundTrip(t *testing.T) {
	t.Parallel()

	original := Event{
		Version:    EventVersion,
		Topic:      TopicBooks,
		Action:     ActionUpdated,
		Resource:   &Resource{Type: "book", ID: "42"},
		Invalidate: [][]string{{"books"}, {"books", "42"}},
		Payload:    json.RawMessage(`{"hello":"world"}`),
		Timestamp:  time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC),
		Sequence:   123,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Verify field names are stable.
	for _, want := range []string{`"v":1`, `"topic":"books"`, `"action":"updated"`, `"seq":123`, `"ts":`, `"resource":`, `"invalidate":`, `"payload":`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("marshal missing %q in %s", want, data)
		}
	}

	var decoded Event
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Topic != original.Topic ||
		decoded.Action != original.Action ||
		decoded.Sequence != original.Sequence ||
		!decoded.Timestamp.Equal(original.Timestamp) {
		t.Errorf("round-trip mismatch:\n  got: %+v\n want: %+v", decoded, original)
	}
	if decoded.Resource == nil || *decoded.Resource != *original.Resource {
		t.Errorf("Resource round-trip mismatch: got %+v, want %+v", decoded.Resource, original.Resource)
	}
}

func TestEventOmitemptyOmitsOptionalFields(t *testing.T) {
	t.Parallel()

	// Slice / RawMessage / pointer fields use omitempty so SSE payloads
	// stay compact when the producer didn't set them. Resource is a
	// pointer so omitempty actually drops the key when no resource is
	// attached.
	evt := Event{
		Version:   EventVersion,
		Topic:     TopicSystem,
		Action:    ActionStatus,
		Timestamp: time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC),
		Sequence:  1,
	}
	data, err := json.Marshal(evt)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, banned := range []string{`"invalidate"`, `"payload"`, `"resource"`} {
		if strings.Contains(string(data), banned) {
			t.Errorf("marshal contained %q for zero field: %s", banned, data)
		}
	}
}

func TestEventRecord(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC)
	evt := Event{
		Topic:     TopicBooks,
		Action:    ActionCreated,
		Resource:  &Resource{Type: "book", ID: "7"},
		Timestamp: ts,
		Sequence:  9,
	}
	rec := evt.Record()
	want := EventRecord{
		Topic:        TopicBooks,
		Action:       ActionCreated,
		ResourceType: "book",
		ResourceID:   "7",
		Timestamp:    ts,
		Sequence:     9,
	}
	// EventRecord contains a []byte field (Payload) which is excluded from
	// the metadata projection: Record() never sets it. Compare field-by-
	// field instead of with == so the struct shape can grow byte-slice
	// fields later without forcing a reflect.DeepEqual rewrite.
	if rec.Topic != want.Topic ||
		rec.Action != want.Action ||
		rec.ResourceType != want.ResourceType ||
		rec.ResourceID != want.ResourceID ||
		!rec.Timestamp.Equal(want.Timestamp) ||
		rec.Sequence != want.Sequence ||
		rec.Payload != nil {
		t.Errorf("Record = %+v, want %+v", rec, want)
	}

	// Event with nil Resource still produces a valid EventRecord with
	// zero-value resource fields.
	evtNoResource := Event{Topic: TopicBooks, Action: ActionStatus, Timestamp: ts, Sequence: 10}
	recNoResource := evtNoResource.Record()
	if recNoResource.ResourceType != "" || recNoResource.ResourceID != "" {
		t.Errorf("Record with nil Resource leaked: %+v", recNoResource)
	}
}

func TestKnownTopicsCoverConstants(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		topic string
	}{
		{"books", TopicBooks},
		{"loans", TopicLoans},
		{"contacts", TopicContacts},
		{"jobs", TopicJobs},
		{"deps", TopicDeps},
		{"system", TopicSystem},
		{"notifications", TopicNotifications},
		{"config", TopicConfig},
		{"schedules", TopicSchedules},
		{"calibre_libraries", TopicCalibreLibraries},
		{"ebook_sync", TopicEbookSync},
		{"otel", TopicOTEL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !IsKnownTopic(tc.topic) {
				t.Errorf("IsKnownTopic(%q) = false, want true", tc.topic)
			}
		})
	}
	if IsKnownTopic("not-a-real-topic") {
		t.Error("IsKnownTopic returned true for an unknown topic")
	}
}
