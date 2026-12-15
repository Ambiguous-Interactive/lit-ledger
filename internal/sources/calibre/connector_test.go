package calibre

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
)

type fakeCalibreSync struct {
	syncCalled int64
	syncErr    error
	syncLog    *models.CalibreSyncLog
	getLibrary func(id int64) (*models.CalibreLibrary, error)
}

func (f *fakeCalibreSync) Sync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	f.syncCalled = libraryID
	return f.syncLog, f.syncErr
}

func (f *fakeCalibreSync) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	if f.getLibrary != nil {
		return f.getLibrary(id)
	}
	return nil, errors.New("not implemented in fake")
}

func TestConnector_Basics(t *testing.T) {
	t.Parallel()
	c := New(&fakeCalibreSync{})
	if c.SourceID() != "calibre" {
		t.Errorf("SourceID = %q, want calibre", c.SourceID())
	}
	if !connector.HasCapability(c, connector.CapContinuousSync) {
		t.Error("expected CapContinuousSync")
	}
	if connector.HasCapability(c, connector.CapOneShotImport) {
		t.Error("should not advertise CapOneShotImport")
	}
	var schema map[string]any
	if err := json.Unmarshal(c.SettingsSchema(), &schema); err != nil {
		t.Fatalf("schema not valid JSON: %v", err)
	}
}

func TestConnector_ImportOnceUnsupported(t *testing.T) {
	t.Parallel()
	c := New(&fakeCalibreSync{})
	_, err := c.ImportOnce(context.Background(), connector.Config{}, nil)
	if !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("ImportOnce: expected ErrUnsupported, got %v", err)
	}
}

func TestConnector_SyncDispatchesToLibraryID(t *testing.T) {
	t.Parallel()
	fake := &fakeCalibreSync{
		syncLog: &models.CalibreSyncLog{BooksAdded: 3, BooksUpdated: 2, BooksSkipped: 1},
	}
	c := New(fake)
	settings := json.RawMessage(`{"library_id": 42}`)
	rep, err := c.Sync(context.Background(), connector.Config{Settings: settings})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if fake.syncCalled != 42 {
		t.Errorf("svc.Sync called with %d, want 42", fake.syncCalled)
	}
	if rep.Added != 3 || rep.Updated != 2 || rep.Skipped != 1 {
		t.Errorf("SyncReport counts = %+v, want 3/2/1", rep)
	}
}

// denyValidator is a PathValidator that rejects every path. It lets the
// H5 test assert the adversarial-path rejection path without needing a
// live FilesystemService.
type denyValidator struct{}

func (denyValidator) IsAllowed(path string) bool { return false }

// TestConnector_TestRejectsPathOutsideAllowlist locks in H5: when a
// PathValidator is wired, Test MUST refuse to stat paths that are
// outside the filesystem allowlist. Without this, an API caller could
// probe arbitrary filesystem paths (e.g., "../../../etc") for the
// existence of metadata.db and use the error shape as an oracle.
func TestConnector_TestRejectsPathOutsideAllowlist(t *testing.T) {
	t.Parallel()
	c := NewWithValidator(&fakeCalibreSync{}, denyValidator{})
	settings := json.RawMessage(`{"library_path": "../../../etc"}`)
	err := c.Test(context.Background(), connector.Config{Settings: settings})
	if err == nil {
		t.Fatal("expected rejection for path outside allowlist")
	}
	if !contains(err.Error(), "allowlist") {
		t.Errorf("error %q does not mention allowlist", err.Error())
	}
}

func contains(s, substr string) bool {
	return len(substr) == 0 || (len(s) >= len(substr) && (indexOf(s, substr) >= 0))
}

func indexOf(s, substr string) int {
	// Avoid importing strings to keep the test helper tiny.
	n, m := len(s), len(substr)
	for i := 0; i <= n-m; i++ {
		if s[i:i+m] == substr {
			return i
		}
	}
	return -1
}

func TestConnector_SyncRequiresLibraryID(t *testing.T) {
	t.Parallel()
	c := New(&fakeCalibreSync{})
	_, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{}`)})
	if err == nil {
		t.Fatal("expected error when library_id absent")
	}
}
