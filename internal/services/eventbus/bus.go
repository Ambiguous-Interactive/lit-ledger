package eventbus

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// defaultSubscriberBuffer is the per-subscriber channel capacity used when
// the caller passes a non-positive bufferSize to [Bus.Subscribe].
const defaultSubscriberBuffer = 64

// slowSubscriberWarnInterval bounds how often the bus logs a
// drop-warning per subscriber. The first drop logs immediately; further
// drops within the interval are counted but silent.
const slowSubscriberWarnInterval = 30 * time.Second

// Ringer is the minimal observability sink interface accepted by
// [WithRing]. The eventbus package deliberately defines this locally to
// avoid an import cycle with the observability ring buffer package; the
// integrator passes a thin adapter.
type Ringer interface {
	// RecordEvent ingests a slim event record. Implementations MUST NOT
	// block; the bus calls this synchronously inside Publish.
	RecordEvent(EventRecord)
}

// Stats is a snapshot of bus activity. Returned by [Bus.Stats].
type Stats struct {
	// Subscribers is the count of active subscribers.
	Subscribers int
	// Publishes is the total number of accepted [Bus.Publish] calls.
	Publishes uint64
	// Drops is the total number of fan-out sends skipped because the
	// destination subscriber's buffer was full.
	Drops uint64
}

// BusOption configures a [Bus] in [New].
type BusOption func(*Bus)

// WithLogger overrides the default no-op logger. The bus uses the logger
// only for slow-subscriber drop warnings and goroutine panic diagnostics.
func WithLogger(logger *slog.Logger) BusOption {
	return func(b *Bus) {
		if logger != nil {
			b.logger = logger
		}
	}
}

// WithRing wires an observability sink that receives an [EventRecord]
// for every published event. Pass nil to disable (the default).
func WithRing(ring Ringer) BusOption {
	return func(b *Bus) {
		b.ring = ring
	}
}

// WithNowFunc overrides the time source used to stamp publish timestamps.
// Primarily for tests; production callers should not use this.
func WithNowFunc(now func() time.Time) BusOption {
	return func(b *Bus) {
		if now != nil {
			b.now = now
		}
	}
}

// subscriber is the bus-internal subscription state.
type subscriber struct {
	id     uint64
	topics map[string]struct{} // empty == subscribe to all
	ch     chan Event

	// sendMu coordinates the send-vs-close race. Senders take RLock and
	// inspect closed before pushing onto ch; closers take Lock so all
	// in-flight sends drain first, then they flip closed and close ch.
	sendMu   sync.RWMutex
	closed   bool
	lastWarn atomic.Int64 // unix nanoseconds of most recent drop warning
}

// matches reports whether s should receive an event for topic.
func (s *subscriber) matches(topic string) bool {
	if len(s.topics) == 0 {
		return true
	}
	_, ok := s.topics[topic]
	return ok
}

// trySend pushes evt to the subscriber's channel without blocking. The
// returned dropped flag is true when the channel buffer was full;
// returned alive is false if the subscriber has already been closed.
func (s *subscriber) trySend(evt Event) (alive bool, dropped bool) {
	s.sendMu.RLock()
	defer s.sendMu.RUnlock()
	if s.closed {
		return false, false
	}
	select {
	case s.ch <- evt:
		return true, false
	default:
		return true, true
	}
}

// close marks the subscriber closed and closes its channel. Idempotent;
// safe to call concurrently with sends because it serializes through
// sendMu.
func (s *subscriber) close() {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

// Bus is an in-process pub/sub bus. The zero value is not usable; build
// instances with [New].
type Bus struct {
	logger *slog.Logger
	ring   Ringer
	now    func() time.Time

	mu     sync.RWMutex
	subs   map[uint64]*subscriber
	nextID atomic.Uint64
	seq    atomic.Uint64

	publishes atomic.Uint64
	drops     atomic.Uint64

	closed atomic.Bool
}

// New builds a [Bus]. Apply options to attach a logger, observability
// ring sink, or custom time source.
func New(opts ...BusOption) *Bus {
	b := &Bus{
		logger: slog.New(slog.DiscardHandler),
		now:    time.Now,
		subs:   make(map[uint64]*subscriber),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	return b
}

// Publish fans an event out to every subscriber whose topic filter
// matches. The call assigns a monotonic sequence number, stamps the
// timestamp if zero, and never blocks: subscribers with full buffers are
// counted as drops and logged at most once per
// [slowSubscriberWarnInterval]. After [Bus.Close] the call is a no-op.
//
// Producers should construct the event with [MustNewEvent] when the
// payload is statically known (no runtime marshal failure can occur),
// and reach for [NewEvent] only when [WithPayload] is fed dynamic input
// that may legitimately fail to marshal.
//
// The context is accepted for symmetry with service-layer APIs and to
// allow future tracing hooks; the current implementation does not block
// on it.
func (b *Bus) Publish(_ context.Context, event Event) {
	if b.closed.Load() {
		return
	}

	if event.Version == 0 {
		event.Version = EventVersion
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = b.now()
	}
	event.Sequence = b.seq.Add(1)
	b.publishes.Add(1)

	if b.ring != nil {
		b.safeRingRecord(event.Record())
	}

	// Snapshot matching subscribers under read lock, then send outside
	// the lock so a blocked send can never starve other publishers.
	b.mu.RLock()
	targets := make([]*subscriber, 0, len(b.subs))
	for _, sub := range b.subs {
		if sub.matches(event.Topic) {
			targets = append(targets, sub)
		}
	}
	b.mu.RUnlock()

	for _, sub := range targets {
		alive, dropped := sub.trySend(event)
		if !alive {
			continue
		}
		if dropped {
			b.drops.Add(1)
			b.maybeWarnSlow(sub, event.Topic)
		}
	}
}

// safeRingRecord invokes the ring sink with panic recovery so a buggy
// adapter cannot take the publisher down.
func (b *Bus) safeRingRecord(rec EventRecord) {
	defer func() {
		if r := recover(); r != nil {
			b.logger.Error("eventbus: ring sink panicked",
				slog.Any("recovered", r),
				slog.String("stack", string(debug.Stack())),
				slog.String("topic", rec.Topic),
			)
		}
	}()
	b.ring.RecordEvent(rec)
}

// maybeWarnSlow emits a single warning per subscriber per
// slowSubscriberWarnInterval window using a CAS on the subscriber's
// last-warn timestamp.
func (b *Bus) maybeWarnSlow(sub *subscriber, topic string) {
	now := b.now().UnixNano()
	prev := sub.lastWarn.Load()
	if prev != 0 && now-prev < int64(slowSubscriberWarnInterval) {
		return
	}
	if !sub.lastWarn.CompareAndSwap(prev, now) {
		return
	}
	b.logger.Warn("eventbus: dropping events for slow subscriber",
		slog.Uint64("subscriber_id", sub.id),
		slog.String("topic", topic),
		slog.Int("buffer", cap(sub.ch)),
	)
}

// Subscribe registers a new subscriber. An empty topics slice subscribes
// to every topic; otherwise only events whose [Event.Topic] appears in
// the slice are delivered. bufferSize controls the per-subscriber channel
// capacity; values <= 0 use [defaultSubscriberBuffer].
//
// Returns the subscriber id, a receive-only channel that the caller must
// drain, and a cancel function that idempotently removes the subscriber
// and closes the channel. After [Bus.Close] returns the caller will see
// the channel closed.
func (b *Bus) Subscribe(topics []string, bufferSize int) (uint64, <-chan Event, func()) {
	if bufferSize <= 0 {
		bufferSize = defaultSubscriberBuffer
	}
	filter := make(map[string]struct{}, len(topics))
	for _, t := range topics {
		if t == "" {
			continue
		}
		filter[t] = struct{}{}
	}

	sub := &subscriber{
		id:     b.nextID.Add(1),
		topics: filter,
		ch:     make(chan Event, bufferSize),
	}

	b.mu.Lock()
	if b.closed.Load() {
		b.mu.Unlock()
		sub.close()
		return sub.id, sub.ch, func() {}
	}
	b.subs[sub.id] = sub
	b.mu.Unlock()

	var cancelOnce sync.Once
	cancel := func() {
		cancelOnce.Do(func() {
			b.removeSubscriber(sub.id)
		})
	}
	return sub.id, sub.ch, cancel
}

// Unsubscribe removes the subscriber with the given id and closes its
// channel. Both Unsubscribe and the cancel function returned by
// [Bus.Subscribe] are safe to call multiple times and from any goroutine.
func (b *Bus) Unsubscribe(id uint64) {
	b.removeSubscriber(id)
}

func (b *Bus) removeSubscriber(id uint64) {
	b.mu.Lock()
	sub, ok := b.subs[id]
	if ok {
		delete(b.subs, id)
	}
	b.mu.Unlock()
	if ok {
		sub.close()
	}
}

// Stats returns a point-in-time snapshot of bus activity.
func (b *Bus) Stats() Stats {
	b.mu.RLock()
	subs := len(b.subs)
	b.mu.RUnlock()
	return Stats{
		Subscribers: subs,
		Publishes:   b.publishes.Load(),
		Drops:       b.drops.Load(),
	}
}

// Close marks the bus closed, removes every subscriber, and closes their
// channels. Subsequent [Bus.Publish] calls are no-ops. Subsequent
// [Bus.Subscribe] calls return an already-closed channel. Close is safe
// to call multiple times.
func (b *Bus) Close() {
	if !b.closed.CompareAndSwap(false, true) {
		return
	}
	b.mu.Lock()
	subs := b.subs
	b.subs = make(map[uint64]*subscriber)
	b.mu.Unlock()

	for _, sub := range subs {
		sub.close()
	}
}
