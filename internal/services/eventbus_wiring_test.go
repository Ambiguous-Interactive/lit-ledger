package services

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// newWiringTestDB returns a freshly migrated SQLite database for the
// service-bus wiring tests. The DB is closed via t.Cleanup so each test
// gets a private file under t.TempDir().
func newWiringTestDB(t *testing.T) *db.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "eventbus-wiring.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}
	return database
}

// awaitEvent receives one event from ch within a generous timeout
// suitable for race-detector runs on slow CI; failure to deliver fails
// the test with a focused message naming the topic the caller expected.
func awaitEvent(t *testing.T, topic string, ch <-chan eventbus.Event) eventbus.Event {
	t.Helper()
	select {
	case evt, ok := <-ch:
		if !ok {
			t.Fatalf("event channel closed before %q event observed", topic)
		}
		return evt
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %q event", topic)
	}
	return eventbus.Event{}
}

// TestBookServicePublishesOnCreate exercises the BookService Create path
// to confirm a non-nil bus receives a TopicBooks ActionCreated event
// after a successful repository write.
func TestBookServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	t.Cleanup(cancel)

	svc := NewBookService(db.NewBookRepository(database), WithBus(bus))
	ctx := context.Background()

	id, err := svc.Create(ctx, &models.Book{Title: "Bus Wiring", Source: ""})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}

	evt := awaitEvent(t, eventbus.TopicBooks, ch)
	if evt.Topic != eventbus.TopicBooks {
		t.Errorf("evt.Topic = %q, want %q", evt.Topic, eventbus.TopicBooks)
	}
	if evt.Action != eventbus.ActionCreated {
		t.Errorf("evt.Action = %q, want %q", evt.Action, eventbus.ActionCreated)
	}
	if evt.Resource == nil || evt.Resource.Type != "book" {
		t.Errorf("evt.Resource = %+v, want type=book", evt.Resource)
	}
	if len(evt.Invalidate) == 0 {
		t.Errorf("evt.Invalidate is empty; want at least one query key path")
	}
}

// TestContactServicePublishesOnCreate verifies the ContactService Create
// path emits the canonical TopicContacts ActionCreated event.
func TestContactServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicContacts}, 8)
	t.Cleanup(cancel)

	svc := NewContactService(db.NewContactRepository(database), WithBus(bus))
	ctx := context.Background()

	id, err := svc.Create(ctx, &models.Contact{Name: "Alice"})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}

	evt := awaitEvent(t, eventbus.TopicContacts, ch)
	if evt.Topic != eventbus.TopicContacts || evt.Action != eventbus.ActionCreated {
		t.Errorf("evt = (%q, %q), want (%q, %q)",
			evt.Topic, evt.Action, eventbus.TopicContacts, eventbus.ActionCreated)
	}
}

// TestLoanServicePublishesOnCreate verifies LoanService.Create emits the
// canonical TopicLoans ActionCreated event with a "loan" resource type.
func TestLoanServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicLoans}, 8)
	t.Cleanup(cancel)

	ctx := context.Background()
	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Loan Subject"})
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}
	contactRepo := db.NewContactRepository(database)
	contactID, err := contactRepo.Create(ctx, &models.Contact{Name: "Bob"})
	if err != nil {
		t.Fatalf("seed contact: %v", err)
	}
	// Loans target a book_instance via the editions table. The schema
	// requires (book -> edition -> book_instance); insert the chain
	// directly so the FK constraint on loans.book_instance_id holds.
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)`,
		bookID, "hardcover", 1,
	); err != nil {
		t.Fatalf("seed edition: %v", err)
	}
	var editionID int64
	if err := database.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&editionID); err != nil {
		t.Fatalf("read edition id: %v", err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)`,
		editionID, 1,
	); err != nil {
		t.Fatalf("seed book instance: %v", err)
	}
	var instanceID int64
	if err := database.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&instanceID); err != nil {
		t.Fatalf("read instance id: %v", err)
	}

	svc := NewLoanService(db.NewLoanRepository(database), bookRepo, contactRepo, WithBus(bus))
	id, err := svc.Create(ctx, &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
	})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}

	evt := awaitEvent(t, eventbus.TopicLoans, ch)
	if evt.Topic != eventbus.TopicLoans || evt.Action != eventbus.ActionCreated {
		t.Errorf("evt = (%q, %q), want (%q, %q)",
			evt.Topic, evt.Action, eventbus.TopicLoans, eventbus.ActionCreated)
	}
	if evt.Resource == nil || evt.Resource.Type != "loan" {
		t.Errorf("evt.Resource = %+v, want type=loan", evt.Resource)
	}
}

// TestCategoryServicePublishesOnCreate confirms category mutations ride
// the books topic with a "category" resource discriminator.
func TestCategoryServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	t.Cleanup(cancel)

	svc := NewCategoryService(db.NewCategoryRepository(database), WithBus(bus))
	id, err := svc.Create(context.Background(), &models.Category{Name: "Sci-Fi", Slug: "sci-fi"})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}
	evt := awaitEvent(t, eventbus.TopicBooks, ch)
	if evt.Resource == nil || evt.Resource.Type != "category" {
		t.Errorf("evt.Resource = %+v, want type=category", evt.Resource)
	}
}

// TestTagServicePublishesOnCreate confirms tag mutations ride the books
// topic with a "tag" resource discriminator.
func TestTagServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	t.Cleanup(cancel)

	svc := NewTagService(db.NewTagRepository(database), WithBus(bus))
	id, err := svc.Create(context.Background(), &models.Tag{Name: "favorite"})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}
	evt := awaitEvent(t, eventbus.TopicBooks, ch)
	if evt.Resource == nil || evt.Resource.Type != "tag" {
		t.Errorf("evt.Resource = %+v, want type=tag", evt.Resource)
	}
}

// TestAuthorServicePublishesOnCreate confirms author mutations ride the
// books topic with an "author" resource discriminator.
func TestAuthorServicePublishesOnCreate(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	t.Cleanup(cancel)

	svc := NewAuthorService(db.NewAuthorRepository(database), WithBus(bus))
	id, err := svc.Create(context.Background(), &models.Author{Name: "Ursula K. Le Guin"})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create() returned id=%d, want > 0", id)
	}
	evt := awaitEvent(t, eventbus.TopicBooks, ch)
	if evt.Resource == nil || evt.Resource.Type != "author" {
		t.Errorf("evt.Resource = %+v, want type=author", evt.Resource)
	}
}

// TestConfigServicePublishesOnSet confirms that Set emits a config
// event whose payload exposes the changed key but never the value
// (sensitive credentials must not leak through SSE).
func TestConfigServicePublishesOnSet(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicConfig}, 8)
	t.Cleanup(cancel)

	svc := NewConfigService(db.NewConfigRepository(database), WithBus(bus))
	if err := svc.Set(context.Background(), "feature.flag.x", "secret-value"); err != nil {
		t.Fatalf("Set() returned unexpected error: %v", err)
	}
	evt := awaitEvent(t, eventbus.TopicConfig, ch)
	if evt.Topic != eventbus.TopicConfig || evt.Action != eventbus.ActionUpdated {
		t.Errorf("evt = (%q, %q), want (%q, %q)",
			evt.Topic, evt.Action, eventbus.TopicConfig, eventbus.ActionUpdated)
	}
	if got := string(evt.Payload); got == "" {
		t.Errorf("evt.Payload = %q, want non-empty payload listing the key", got)
	}
	// Defense in depth: payload must not echo the value back.
	if got := string(evt.Payload); contains(got, "secret-value") {
		t.Errorf("evt.Payload leaked the value: %q", got)
	}
}

// TestServicesNilBusNoPanic asserts the variadic-option contract: a
// service constructed without WithBus must tolerate Create/Update/Delete
// without panicking, since legacy tests still pass nil-equivalent
// constructors.
func TestServicesNilBusNoPanic(t *testing.T) {
	t.Parallel()
	database := newWiringTestDB(t)

	bookSvc := NewBookService(db.NewBookRepository(database))
	if _, err := bookSvc.Create(context.Background(), &models.Book{Title: "No Bus"}); err != nil {
		t.Fatalf("Book Create with nil bus: %v", err)
	}
	contactSvc := NewContactService(db.NewContactRepository(database))
	if _, err := contactSvc.Create(context.Background(), &models.Contact{Name: "C"}); err != nil {
		t.Fatalf("Contact Create with nil bus: %v", err)
	}
}

// contains is a tiny strings.Contains shim kept local so the test file
// stays self-contained (no extra imports).
func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
