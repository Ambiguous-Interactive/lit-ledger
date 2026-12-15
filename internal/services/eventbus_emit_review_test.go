package services

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// minimalCalibreSchema is the slimmest metadata.db schema validateLibraryPath
// requires: only the file presence is checked at AddLibrary time, but
// we still create the bookkeeping tables so a future AddLibrary->Sync
// path test can extend off this helper. Stays in this file (not
// shared with the external services_test package's createTestCalibreDB)
// so the internal-package eventbus emit tests do not depend on
// services_test compilation order.
const minimalCalibreSchema = `
CREATE TABLE IF NOT EXISTS books (
	id INTEGER PRIMARY KEY,
	title TEXT
);
`

// makeStubCalibreDir creates a directory containing a minimal
// metadata.db so validateLibraryPath accepts it. Returns the directory
// path. Used by the eventbus emit tests below to drive the
// AddLibrary/UpdateLibrary/DeleteLibrary code paths.
func makeStubCalibreDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening stub calibre db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(minimalCalibreSchema); err != nil {
		t.Fatalf("creating stub calibre schema: %v", err)
	}
	return dir
}

// drainTopic returns the first event delivered on ch matching the given
// topic and action within timeout. The helper exists so the new bus
// emission tests below do not need to copy the same select-loop boilerplate
// into every test. Returns ok=false when timeout elapses without a hit.
func drainTopic(t *testing.T, ch <-chan eventbus.Event, topic, action string, timeout time.Duration) (eventbus.Event, bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case evt, ok := <-ch:
			if !ok {
				return eventbus.Event{}, false
			}
			if evt.Topic == topic && evt.Action == action {
				return evt, true
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	return eventbus.Event{}, false
}

// TestEnrichmentService_ApplyMergedToBook_PublishesUpdate verifies the
// HIGH-1 fix: a successful ApplyMergedToBook publishes a TopicBooks
// ActionUpdated frame so the bulk enrichment worker no longer bypasses
// the realtime invalidation pipeline.
func TestEnrichmentService_ApplyMergedToBook_PublishesUpdate(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 16)
	defer cancel()

	database := newTestDB(t)
	bookRepo := db.NewBookRepository(database)
	metaRepo := db.NewMetadataRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	svc := NewEnrichmentService(nil, metaRepo, bookRepo, authorRepo, WithBus(bus))

	id, err := bookRepo.Create(context.Background(), &models.Book{Title: "Stub", Source: "manual"})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:       "Stub",
			Description: "Filled by enrichment.",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true; merged result fills Description")
	}

	evt, ok := drainTopic(t, ch, eventbus.TopicBooks, eventbus.ActionUpdated, 2*time.Second)
	if !ok {
		t.Fatal("no TopicBooks ActionUpdated event observed")
	}
	if evt.Resource == nil || evt.Resource.Type != "book" {
		t.Errorf("Resource = %+v, want type=book", evt.Resource)
	}
}

// TestIngestService_ProcessWebhook_PublishesEvents verifies the HIGH-2
// fix: ProcessWebhook publishes TopicBooks ActionCreated for the new
// book and TopicEbookSync ActionStatus for the sync event.
func TestIngestService_ProcessWebhook_PublishesEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks, eventbus.TopicEbookSync}, 16)
	defer cancel()

	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	svc := NewIngestService(syncRepo, bookRepo, authorRepo, WithBus(bus))

	if _, err := svc.ProcessWebhook(context.Background(), 0, "Some Title", "An Author", "epub", "/tmp/x.epub"); err != nil {
		t.Fatalf("ProcessWebhook: %v", err)
	}

	if _, ok := drainTopic(t, ch, eventbus.TopicBooks, eventbus.ActionCreated, 2*time.Second); !ok {
		t.Error("missing TopicBooks ActionCreated frame")
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicEbookSync, eventbus.ActionStatus, 2*time.Second); !ok {
		t.Error("missing TopicEbookSync ActionStatus frame")
	}
}

// TestSyncService_CRUD_PublishesEvents verifies the HIGH-3 fix: every
// CRUD method on SyncService emits a TopicEbookSync frame.
func TestSyncService_CRUD_PublishesEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicEbookSync}, 32)
	defer cancel()

	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	svc := NewSyncService(syncRepo, WithBus(bus))

	cfg := &models.EbookSyncConfig{Name: "watch-1", Method: "folder_watch"}
	id, err := svc.CreateConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("CreateConfig: %v", err)
	}
	cfg.ID = id
	if _, ok := drainTopic(t, ch, eventbus.TopicEbookSync, eventbus.ActionCreated, 2*time.Second); !ok {
		t.Error("CreateConfig: missing ActionCreated frame")
	}

	cfg.Name = "watch-1-renamed"
	if err := svc.UpdateConfig(context.Background(), cfg); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicEbookSync, eventbus.ActionUpdated, 2*time.Second); !ok {
		t.Error("UpdateConfig: missing ActionUpdated frame")
	}

	if err := svc.DeleteConfig(context.Background(), id); err != nil {
		t.Fatalf("DeleteConfig: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicEbookSync, eventbus.ActionDeleted, 2*time.Second); !ok {
		t.Error("DeleteConfig: missing ActionDeleted frame")
	}
}

// TestCalibreSyncService_LibraryCRUD_PublishesEvents verifies the
// HIGH-4 fix: AddLibrary, UpdateLibrary, DeleteLibrary publish on
// TopicCalibreLibraries.
func TestCalibreSyncService_LibraryCRUD_PublishesEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicCalibreLibraries}, 32)
	defer cancel()

	database := newTestDB(t)
	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	bookFormatRepo := db.NewBookFormatRepository(database)

	// validateLibraryPath requires a real directory containing
	// metadata.db. Build a temp library so AddLibrary clears its check.
	tmpDir := makeStubCalibreDir(t)

	svc := NewCalibreSyncService(calibreRepo, bookRepo, authorRepo, tagRepo, bookFormatRepo, calibre.NewHasher(), WithBus(bus))

	lib, err := svc.AddLibrary(context.Background(), "Lib1", tmpDir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicCalibreLibraries, eventbus.ActionCreated, 2*time.Second); !ok {
		t.Error("AddLibrary: missing ActionCreated frame")
	}

	lib.Name = "Lib1-renamed"
	if err := svc.UpdateLibrary(context.Background(), lib); err != nil {
		t.Fatalf("UpdateLibrary: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicCalibreLibraries, eventbus.ActionUpdated, 2*time.Second); !ok {
		t.Error("UpdateLibrary: missing ActionUpdated frame")
	}

	if err := svc.DeleteLibrary(context.Background(), lib.ID); err != nil {
		t.Fatalf("DeleteLibrary: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicCalibreLibraries, eventbus.ActionDeleted, 2*time.Second); !ok {
		t.Error("DeleteLibrary: missing ActionDeleted frame")
	}
}

// TestNotificationService_Lifecycle_PublishesEvents verifies the HIGH-5
// fix: MarkAsRead, MarkAllAsRead, per-user Delete, DeleteOlderThan all publish
// on TopicNotifications.
func TestNotificationService_Lifecycle_PublishesEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicNotifications}, 32)
	defer cancel()

	database := newTestDB(t)
	notifRepo := db.NewNotificationRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	svc := NewNotificationService(notifRepo, membershipRepo, nil, nil, WithBus(bus))

	// Per-user read state writes a notification_read_state row keyed by a real
	// user via FK, so seed a genuine user for MarkAsRead/MarkAllAsRead.
	userID, err := db.NewUserRepository(database).Create(context.Background(), &models.User{
		DisplayName: "Lifecycle User",
		Email:       "lifecycle@notification.test",
		Status:      models.UserStatusActive,
		CreatedAt:   models.Now(),
		UpdatedAt:   models.Now(),
	})
	if err != nil {
		t.Fatalf("seeding lifecycle user: %v", err)
	}

	notif := &models.Notification{
		Title:    "Hello",
		Type:     "info",
		Category: "book_saved",
	}
	id, err := svc.Create(context.Background(), notif)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Drain the create frame so subsequent assertions see lifecycle frames.
	_, _ = drainTopic(t, ch, eventbus.TopicNotifications, eventbus.ActionCreated, 2*time.Second)

	// The seeded notifications are SYSTEM (nil LibraryID); only an instance-admin
	// principal can mark/hide them, so act as an admin for that user id.
	principal := &AuthPrincipal{User: UserView{ID: userID}, InstanceAdmin: true}

	if err := svc.MarkAsReadForPrincipal(context.Background(), principal, id); err != nil {
		t.Fatalf("MarkAsReadForPrincipal: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicNotifications, eventbus.ActionUpdated, 2*time.Second); !ok {
		t.Error("MarkAsRead: missing ActionUpdated frame")
	}

	if err := svc.MarkAllAsReadForPrincipal(context.Background(), principal); err != nil {
		t.Fatalf("MarkAllAsReadForPrincipal: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicNotifications, eventbus.ActionUpdated, 2*time.Second); !ok {
		t.Error("MarkAllAsRead: missing ActionUpdated frame")
	}

	if err := svc.DeleteForPrincipal(context.Background(), principal, id); err != nil {
		t.Fatalf("DeleteForPrincipal: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicNotifications, eventbus.ActionDeleted, 2*time.Second); !ok {
		t.Error("Delete: missing ActionDeleted frame")
	}

	if _, err := svc.DeleteOlderThan(context.Background(), models.Now()); err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicNotifications, eventbus.ActionDeleted, 2*time.Second); !ok {
		t.Error("DeleteOlderThan: missing ActionDeleted frame")
	}
}

// TestImportService_ImportCSV_PublishesEvents verifies the HIGH-6 fix:
// a CSV import publishes TopicJobs lifecycle frames and TopicBooks
// ActionCreated for each row written.
func TestImportService_ImportCSV_PublishesEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicBooks, eventbus.TopicJobs}, 32)
	defer cancel()

	database := newTestDB(t)
	importRepo := db.NewImportHistoryRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	categoryRepo := db.NewCategoryRepository(database)
	metaRepo := db.NewMetadataRepository(database)
	svc := NewImportService(importRepo, bookRepo, authorRepo, tagRepo, categoryRepo, metaRepo, WithBus(bus))

	const csvData = "Title,Author\nThe Bus Book,An Author\n"
	mapping := map[string]string{"Title": "title", "Author": "author"}
	if _, err := svc.ImportCSV(context.Background(), "test.csv", strings.NewReader(csvData), mapping); err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}

	if _, ok := drainTopic(t, ch, eventbus.TopicJobs, eventbus.ActionCreated, 2*time.Second); !ok {
		t.Error("ImportCSV: missing TopicJobs ActionCreated lifecycle frame")
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicBooks, eventbus.ActionCreated, 2*time.Second); !ok {
		t.Error("ImportCSV: missing TopicBooks ActionCreated frame for inserted row")
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicJobs, eventbus.ActionStatus, 2*time.Second); !ok {
		t.Error("ImportCSV: missing TopicJobs ActionStatus completion frame")
	}
}

// TestMegaBackupService_NonRunningPaths_PublishEvents verifies the
// MEDIUM-9 fix: SaveConfig publishes TopicConfig ActionUpdated and
// DeleteHistory publishes TopicJobs ActionDeleted.
func TestMegaBackupService_NonRunningPaths_PublishEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicConfig, eventbus.TopicJobs}, 16)
	defer cancel()

	database := newTestDB(t)
	megaRepo := db.NewMegaBackupRepository(database)
	configRepo := db.NewConfigRepository(database)
	engine := backup.NewMegaLibraryEngine()
	svc := NewMegaBackupService(megaRepo, engine, configRepo, WithBus(bus))

	tmpSrc := t.TempDir()
	tmpDst := t.TempDir()
	cfg := &models.MegaBackupConfig{
		SourcePath:           tmpSrc,
		DestinationPath:      tmpDst,
		HashSamplePercentage: 10,
		RetentionCount:       3,
	}
	if err := svc.SaveConfig(context.Background(), cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if _, ok := drainTopic(t, ch, eventbus.TopicConfig, eventbus.ActionUpdated, 2*time.Second); !ok {
		t.Error("SaveConfig: missing TopicConfig ActionUpdated frame")
	}

	// Seed a history row so DeleteHistory has something to remove.
	id, err := megaRepo.CreateHistory(context.Background(), &models.MegaBackupRecord{
		SourcePath:      tmpSrc,
		DestinationPath: tmpDst,
		BackupType:      "manual",
		Status:          "completed",
		StartedAt:       models.Now(),
	})
	if err != nil {
		t.Fatalf("seed history: %v", err)
	}

	if err := svc.DeleteHistory(context.Background(), id); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
	deleted, ok := drainTopic(t, ch, eventbus.TopicJobs, eventbus.ActionDeleted, 2*time.Second)
	if !ok {
		t.Fatal("DeleteHistory: missing TopicJobs ActionDeleted frame")
	}
	statusKey := []string{"backups", "calibre", "status"}
	if !slices.ContainsFunc(deleted.Invalidate, func(key []string) bool { return slices.Equal(key, statusKey) }) {
		t.Errorf("DeleteHistory: invalidation keys %v omit %v", deleted.Invalidate, statusKey)
	}
}
