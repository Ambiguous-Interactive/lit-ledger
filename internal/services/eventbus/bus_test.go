package eventbus

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// recvWithTimeout drains one event with a short deadline so a stuck test
// fails fast rather than hanging the suite.
func recvWithTimeout(t *testing.T, ch <-chan Event, timeout time.Duration) (Event, bool) {
	t.Helper()
	select {
	case evt, ok := <-ch:
		return evt, ok
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for event", timeout)
		return Event{}, false
	}
}

func TestBusSingleSubscriberReceives(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	_, ch, cancel := bus.Subscribe([]string{TopicBooks}, 4)
	defer cancel()

	evt := MustNewEvent(TopicBooks, ActionCreated, WithResource("book", "1"))
	bus.Publish(context.Background(), evt)

	got, ok := recvWithTimeout(t, ch, time.Second)
	if !ok {
		t.Fatal("channel closed unexpectedly")
	}
	if got.Topic != TopicBooks || got.Action != ActionCreated {
		t.Errorf("unexpected event: %+v", got)
	}
	if got.Sequence == 0 {
		t.Error("Sequence not assigned")
	}
	if got.Timestamp.IsZero() {
		t.Error("Timestamp not stamped")
	}
}

func TestBusTopicFilterRejectsOtherTopics(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	_, ch, cancel := bus.Subscribe([]string{TopicBooks}, 4)
	defer cancel()

	bus.Publish(context.Background(), MustNewEvent(TopicLoans, ActionCreated))
	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))

	got, ok := recvWithTimeout(t, ch, time.Second)
	if !ok {
		t.Fatal("channel closed")
	}
	if got.Topic != TopicBooks {
		t.Errorf("expected books, got %q", got.Topic)
	}

	select {
	case extra := <-ch:
		t.Fatalf("unexpected extra event: %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestBusEmptyTopicFilterReceivesAll(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	_, ch, cancel := bus.Subscribe(nil, 8)
	defer cancel()

	topics := []string{TopicBooks, TopicLoans, TopicJobs}
	for _, topic := range topics {
		bus.Publish(context.Background(), MustNewEvent(topic, ActionCreated))
	}

	for i, want := range topics {
		got, ok := recvWithTimeout(t, ch, time.Second)
		if !ok {
			t.Fatalf("channel closed after %d events", i)
		}
		if got.Topic != want {
			t.Errorf("event %d: topic = %q, want %q", i, got.Topic, want)
		}
	}
}

func TestBusMultiSubscriberFanOut(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	const subs = 5
	channels := make([]<-chan Event, subs)
	cancels := make([]func(), subs)
	for i := 0; i < subs; i++ {
		_, ch, cancel := bus.Subscribe([]string{TopicBooks}, 4)
		channels[i] = ch
		cancels[i] = cancel
	}
	defer func() {
		for _, c := range cancels {
			c()
		}
	}()

	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))

	for i, ch := range channels {
		got, ok := recvWithTimeout(t, ch, time.Second)
		if !ok {
			t.Fatalf("subscriber %d: channel closed", i)
		}
		if got.Topic != TopicBooks {
			t.Errorf("subscriber %d: topic %q", i, got.Topic)
		}
	}
}

func TestBusSlowSubscriberDropsAreCounted(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	const buf = 2
	_, ch, cancel := bus.Subscribe([]string{TopicJobs}, buf)
	defer cancel()

	// Fill the buffer plus over-publish without draining; the bus must
	// neither block nor fail.
	const overpub = 10
	for i := 0; i < buf+overpub; i++ {
		bus.Publish(context.Background(), MustNewEvent(TopicJobs, ActionProgress))
	}

	stats := bus.Stats()
	if stats.Publishes != uint64(buf+overpub) {
		t.Errorf("Publishes = %d, want %d", stats.Publishes, buf+overpub)
	}
	if stats.Drops < uint64(overpub) {
		t.Errorf("Drops = %d, want >= %d", stats.Drops, overpub)
	}

	// The buffered events should still be readable.
	for i := 0; i < buf; i++ {
		got, ok := recvWithTimeout(t, ch, time.Second)
		if !ok {
			t.Fatalf("event %d: channel closed", i)
		}
		if got.Topic != TopicJobs {
			t.Errorf("event %d: topic %q", i, got.Topic)
		}
	}
}

func TestBusSequenceMonotonicAcrossTopics(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	_, ch, cancel := bus.Subscribe(nil, 32)
	defer cancel()

	const total = 20
	topics := []string{TopicBooks, TopicLoans, TopicJobs, TopicSystem}
	for i := 0; i < total; i++ {
		bus.Publish(context.Background(), MustNewEvent(topics[i%len(topics)], ActionStatus))
	}

	var prev uint64
	for i := 0; i < total; i++ {
		evt, ok := recvWithTimeout(t, ch, time.Second)
		if !ok {
			t.Fatalf("event %d: channel closed", i)
		}
		if evt.Sequence <= prev {
			t.Fatalf("sequence not monotonic: %d <= %d", evt.Sequence, prev)
		}
		prev = evt.Sequence
	}
}

func TestBusCloseClosesChannelsAndRejectsPublish(t *testing.T) {
	t.Parallel()

	bus := New()
	_, ch, _ := bus.Subscribe(nil, 4)

	bus.Close()

	select {
	case _, ok := <-ch:
		if ok {
			t.Error("expected channel closed, got value")
		}
	case <-time.After(time.Second):
		t.Fatal("channel not closed after Bus.Close")
	}

	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))
	if got := bus.Stats().Publishes; got != 0 {
		t.Errorf("Publishes after Close = %d, want 0", got)
	}

	// Subscribing after close yields an immediately-closed channel.
	_, ch2, cancel := bus.Subscribe(nil, 4)
	defer cancel()
	select {
	case _, ok := <-ch2:
		if ok {
			t.Error("post-close subscribe channel had a value")
		}
	case <-time.After(time.Second):
		t.Fatal("post-close subscribe channel not closed")
	}

	// Close is idempotent.
	bus.Close()
}

func TestBusUnsubscribeAndCancelEquivalentAndIdempotent(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	id1, ch1, cancel1 := bus.Subscribe(nil, 4)
	cancel1()
	cancel1()
	bus.Unsubscribe(id1)
	select {
	case _, ok := <-ch1:
		if ok {
			t.Error("expected channel closed by cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not close channel")
	}

	id2, ch2, cancel2 := bus.Subscribe(nil, 4)
	bus.Unsubscribe(id2)
	bus.Unsubscribe(id2)
	cancel2()
	select {
	case _, ok := <-ch2:
		if ok {
			t.Error("expected channel closed by Unsubscribe")
		}
	case <-time.After(time.Second):
		t.Fatal("Unsubscribe did not close channel")
	}

	if got := bus.Stats().Subscribers; got != 0 {
		t.Errorf("Subscribers = %d, want 0", got)
	}
}

func TestBusStats(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	_, _, cancel1 := bus.Subscribe(nil, 4)
	_, _, cancel2 := bus.Subscribe([]string{TopicBooks}, 4)

	if got := bus.Stats().Subscribers; got != 2 {
		t.Errorf("Subscribers = %d, want 2", got)
	}

	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))
	if got := bus.Stats().Publishes; got != 1 {
		t.Errorf("Publishes = %d, want 1", got)
	}

	cancel1()
	cancel2()
	if got := bus.Stats().Subscribers; got != 0 {
		t.Errorf("Subscribers post-cancel = %d, want 0", got)
	}
}

// fakeRing tracks RecordEvent calls and optionally panics.
type fakeRing struct {
	mu       sync.Mutex
	records  []EventRecord
	panicMsg string
}

func (r *fakeRing) RecordEvent(rec EventRecord) {
	if r.panicMsg != "" {
		panic(errors.New(r.panicMsg))
	}
	r.mu.Lock()
	r.records = append(r.records, rec)
	r.mu.Unlock()
}

func (r *fakeRing) snapshot() []EventRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]EventRecord, len(r.records))
	copy(out, r.records)
	return out
}

func TestBusRingerReceivesEvents(t *testing.T) {
	t.Parallel()

	ring := &fakeRing{}
	bus := New(WithRing(ring))
	defer bus.Close()

	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated, WithResource("book", "9")))

	rs := ring.snapshot()
	if len(rs) != 1 {
		t.Fatalf("ring records = %d, want 1", len(rs))
	}
	if rs[0].Topic != TopicBooks || rs[0].Action != ActionCreated || rs[0].ResourceID != "9" {
		t.Errorf("ring record: %+v", rs[0])
	}
}

func TestBusRingerPanicRecovered(t *testing.T) {
	t.Parallel()

	ring := &fakeRing{panicMsg: "boom"}
	logger := slog.New(slog.DiscardHandler)
	bus := New(WithRing(ring), WithLogger(logger))
	defer bus.Close()

	// Must not panic out of Publish.
	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))

	if got := bus.Stats().Publishes; got != 1 {
		t.Errorf("Publishes = %d, want 1", got)
	}
}

func TestBusConcurrentPublishSubscribeUnsubscribe(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	const goroutines = 50
	const opsPerGoroutine = 100
	const totalOps = goroutines * opsPerGoroutine

	var receivedTotal atomic.Int64
	var wg sync.WaitGroup

	// Continuous draining subscriber so events have somewhere to go.
	_, drainCh, drainCancel := bus.Subscribe(nil, 1024)
	defer drainCancel()
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for range drainCh {
			receivedTotal.Add(1)
		}
	}()

	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func(seed int) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("goroutine %d panicked: %v", seed, r)
				}
			}()

			for i := 0; i < opsPerGoroutine; i++ {
				switch (seed + i) % 3 {
				case 0:
					bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))
				case 1:
					_, _, cancel := bus.Subscribe([]string{TopicBooks}, 4)
					cancel()
				case 2:
					id, _, _ := bus.Subscribe(nil, 4)
					bus.Unsubscribe(id)
				}
			}
		}(g)
	}
	wg.Wait()

	// Quiesce drain.
	drainCancel()
	<-drainDone

	// Sanity: stats counters didn't overflow or miss obvious counts.
	stats := bus.Stats()
	publishes := totalOps / 3
	if stats.Publishes < uint64(publishes) {
		t.Errorf("Publishes = %d, want >= %d", stats.Publishes, publishes)
	}
}

func TestBusPublisherDoesNotHoldLockDuringSend(t *testing.T) {
	t.Parallel()

	bus := New()
	defer bus.Close()

	// One full subscriber that would block if the bus held the write lock
	// across the send.
	_, _, blockedCancel := bus.Subscribe([]string{TopicBooks}, 1)
	defer blockedCancel()
	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))

	// While that subscriber's buffer is full, a second publish must
	// complete promptly (drop counter increments) AND a concurrent
	// Subscribe must not deadlock.
	doneSubscribe := make(chan struct{})
	go func() {
		_, _, c := bus.Subscribe([]string{TopicLoans}, 4)
		c()
		close(doneSubscribe)
	}()

	publishDone := make(chan struct{})
	go func() {
		bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))
		close(publishDone)
	}()

	select {
	case <-publishDone:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked while subscriber buffer was full")
	}
	select {
	case <-doneSubscribe:
	case <-time.After(time.Second):
		t.Fatal("Subscribe blocked during fan-out")
	}

	if bus.Stats().Drops == 0 {
		t.Error("expected at least one drop")
	}
}

func TestBusCustomNowFunc(t *testing.T) {
	t.Parallel()

	fixed := time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC)
	bus := New(WithNowFunc(func() time.Time { return fixed }))
	defer bus.Close()

	_, ch, cancel := bus.Subscribe(nil, 1)
	defer cancel()

	bus.Publish(context.Background(), MustNewEvent(TopicBooks, ActionCreated))
	got, ok := recvWithTimeout(t, ch, time.Second)
	if !ok {
		t.Fatal("channel closed")
	}
	if !got.Timestamp.Equal(fixed) {
		t.Errorf("timestamp = %v, want %v", got.Timestamp, fixed)
	}
}
