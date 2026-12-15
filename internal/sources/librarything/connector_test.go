package librarything

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
)

type fakeImport struct {
	hist      *models.ImportHistory
	skipped   int
	err       error
	saw       []byte
	sawFN     string
	sawLibID  int64
	rssItems  []ltapi.RSSItem
	rssLibID  int64
	rssResult *services.LibraryThingImportResult
	rssErr    error
	rssCalled bool
}

func (f *fakeImport) ImportLibraryThingTSVDetailedToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader) (*services.LibraryThingImportResult, error) {
	f.sawLibID = libraryID
	f.sawFN = filename
	f.saw, _ = io.ReadAll(reader)
	if f.err != nil && f.hist == nil {
		return nil, f.err
	}
	return &services.LibraryThingImportResult{History: f.hist, Skipped: f.skipped}, f.err
}

func (f *fakeImport) ImportLibraryThingRSSItemsToLibrary(ctx context.Context, libraryID int64, items []ltapi.RSSItem) (*services.LibraryThingImportResult, error) {
	f.rssCalled = true
	f.rssLibID = libraryID
	f.rssItems = items
	if f.rssResult != nil || f.rssErr != nil {
		return f.rssResult, f.rssErr
	}
	return &services.LibraryThingImportResult{History: &models.ImportHistory{RecordCount: len(items)}}, nil
}

// fakeAPIClient is a stubbed APIClient used in unit tests so Test / Sync
// can run without any network I/O. Each method is a plain closure so
// individual tests configure only the behaviour they need.
type fakeAPIClient struct {
	getAuthor    func(ctx context.Context, key string) (*ltapi.AuthorResponse, error)
	fetchRSS     func(ctx context.Context, username string) ([]ltapi.RSSItem, error)
	sawAuthorKey string
	sawUsername  string
	sawAPIKey    string
}

func (f *fakeAPIClient) GetAuthor(ctx context.Context, key string) (*ltapi.AuthorResponse, error) {
	f.sawAuthorKey = key
	if f.getAuthor != nil {
		return f.getAuthor(ctx, key)
	}
	return &ltapi.AuthorResponse{Raw: map[string]any{}}, nil
}

func (f *fakeAPIClient) FetchUserRSS(ctx context.Context, username string) ([]ltapi.RSSItem, error) {
	f.sawUsername = username
	if f.fetchRSS != nil {
		return f.fetchRSS(ctx, username)
	}
	return nil, nil
}

// newStubFactory returns an APIClientFactory whose closure records the
// apiKey it was invoked with and returns the supplied fakeAPIClient.
func newStubFactory(client *fakeAPIClient) APIClientFactory {
	return func(settings *LibraryThingSettings) APIClient {
		if settings != nil {
			client.sawAPIKey = settings.APIKey
		}
		return client
	}
}

func TestConnector_Basics(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{})
	if c.SourceID() != "librarything" {
		t.Errorf("SourceID = %q, want librarything", c.SourceID())
	}
	caps := c.Capabilities()
	want := map[connector.Capability]bool{
		connector.CapOneShotImport:    true,
		connector.CapTestConnection:   true,
		connector.CapContinuousSync:   true,
		connector.CapMultipleAccounts: true,
	}
	for wc := range want {
		if !connector.HasCapability(c, wc) {
			t.Errorf("missing capability %q in %v", wc, caps)
		}
	}
	if len(caps) != len(want) {
		t.Errorf("capability count = %d, want %d: got %v", len(caps), len(want), caps)
	}
	var schema map[string]any
	if err := json.Unmarshal(c.SettingsSchema(), &schema); err != nil {
		t.Fatalf("schema not valid JSON: %v", err)
	}
	// Schema must document the apiKey field as a password type.
	props, _ := schema["properties"].(map[string]any)
	apiKey, _ := props["apiKey"].(map[string]any)
	if fmtStr, _ := apiKey["format"].(string); fmtStr != "password" {
		t.Errorf("apiKey.format = %q, want \"password\"", fmtStr)
	}
}

func TestConnector_TestRequiresAPIKey(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{})
	err := c.Test(context.Background(), connector.Config{Settings: json.RawMessage(`{}`)})
	if err == nil {
		t.Fatal("Test without apiKey: expected error")
	}
	if !strings.Contains(err.Error(), "apiKey") {
		t.Errorf("expected error to mention apiKey, got %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "sk-") {
		t.Errorf("error unexpectedly contained credential text: %v", err)
	}
}

func TestConnector_TestRequiresFactory(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{})
	err := c.Test(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"abc123"}`)})
	if err == nil {
		t.Fatal("Test without factory: expected error")
	}
	if strings.Contains(err.Error(), "abc123") {
		t.Errorf("error leaked apiKey: %v", err)
	}
}

func TestConnector_TestProbes(t *testing.T) {
	t.Parallel()
	stub := &fakeAPIClient{}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	cfg := connector.Config{Settings: json.RawMessage(`{"apiKey":"secret-key-xyz","username":"u"}`)}
	if err := c.Test(context.Background(), cfg); err != nil {
		t.Fatalf("Test: %v", err)
	}
	if stub.sawAuthorKey != "lewis,c_s" {
		t.Errorf("probe key = %q, want lewis,c_s", stub.sawAuthorKey)
	}
	if stub.sawAPIKey != "secret-key-xyz" {
		t.Errorf("factory did not receive apiKey: got %q", stub.sawAPIKey)
	}
}

func TestConnector_TestWrapsErrors(t *testing.T) {
	t.Parallel()
	want := errors.New("boom")
	stub := &fakeAPIClient{getAuthor: func(ctx context.Context, key string) (*ltapi.AuthorResponse, error) { return nil, want }}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	cfg := connector.Config{Settings: json.RawMessage(`{"apiKey":"k"}`)}
	err := c.Test(context.Background(), cfg)
	if !errors.Is(err, want) {
		t.Errorf("Test: expected wrapped %v, got %v", want, err)
	}
}

func TestConnector_ImportOnceDispatches(t *testing.T) {
	t.Parallel()
	fake := &fakeImport{hist: &models.ImportHistory{RecordCount: 7}}
	c := New(fake)
	rep, err := c.ImportOnce(
		context.Background(),
		connector.Config{LibraryID: models.DefaultLibraryID, Label: "MyLT"},
		strings.NewReader("Title\tAuthor\nExample\tSomeone\n"),
	)
	if err != nil {
		t.Fatalf("ImportOnce: %v", err)
	}
	if rep.Added != 7 {
		t.Errorf("Added = %d, want 7", rep.Added)
	}
	if !strings.Contains(fake.sawFN, "MyLT") {
		t.Errorf("filename does not include label: %q", fake.sawFN)
	}
	if fake.sawLibID != models.DefaultLibraryID {
		t.Errorf("library id = %d, want default library %d", fake.sawLibID, models.DefaultLibraryID)
	}
}

func TestConnector_ImportOnceDispatchesConfiguredLibrary(t *testing.T) {
	t.Parallel()
	fake := &fakeImport{hist: &models.ImportHistory{RecordCount: 1}}
	c := New(fake)
	if _, err := c.ImportOnce(
		context.Background(),
		connector.Config{LibraryID: 42, Label: "Library Scoped"},
		strings.NewReader("Title\tAuthor\nExample\tSomeone\n"),
	); err != nil {
		t.Fatalf("ImportOnce: %v", err)
	}
	if fake.sawLibID != 42 {
		t.Fatalf("library id = %d, want 42", fake.sawLibID)
	}
}

func TestConnector_ImportOnceErrorPassthrough(t *testing.T) {
	t.Parallel()
	want := errors.New("boom")
	c := New(&fakeImport{err: want})
	_, err := c.ImportOnce(context.Background(), connector.Config{}, strings.NewReader(""))
	if !errors.Is(err, want) {
		t.Errorf("expected %v, got %v", want, err)
	}
}

func TestConnector_SyncRequiresFactory(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{})
	_, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{}`)})
	if !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Sync without factory: expected ErrUnsupported, got %v", err)
	}
}

func TestConnector_SyncRequiresAPIKey(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(&fakeAPIClient{}))
	_, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{"username":"u"}`)})
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Errorf("expected apiKey error, got %v", err)
	}
}

func TestConnector_SyncRequiresUsername(t *testing.T) {
	t.Parallel()
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(&fakeAPIClient{}))
	_, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"k"}`)})
	if err == nil || !strings.Contains(err.Error(), "username") {
		t.Errorf("expected username error, got %v", err)
	}
}

func TestConnector_SyncIngestsItems(t *testing.T) {
	t.Parallel()
	items := []ltapi.RSSItem{
		{Title: "Foundation", Author: "Isaac Asimov", ISBN: "9780553293357"},
		{Title: "Dune", Author: "Frank Herbert"},
	}
	stub := &fakeAPIClient{
		fetchRSS: func(ctx context.Context, username string) ([]ltapi.RSSItem, error) { return items, nil },
	}
	fake := &fakeImport{
		rssResult: &services.LibraryThingImportResult{
			History: &models.ImportHistory{RecordCount: 2},
			Skipped: 0,
		},
	}
	c := New(fake).WithAPIClient(newStubFactory(stub))
	rep, err := c.Sync(context.Background(), connector.Config{LibraryID: 43, Settings: json.RawMessage(`{"apiKey":"k","username":"u"}`)})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !fake.rssCalled {
		t.Fatal("expected ImportLibraryThingRSSItems to be called")
	}
	if len(fake.rssItems) != 2 {
		t.Errorf("received %d items, want 2", len(fake.rssItems))
	}
	if fake.rssLibID != 43 {
		t.Errorf("library id = %d, want 43", fake.rssLibID)
	}
	if rep.Added != 2 {
		t.Errorf("Added = %d, want 2", rep.Added)
	}
	if stub.sawUsername != "u" {
		t.Errorf("fetchRSS username = %q, want u", stub.sawUsername)
	}
}

func TestConnector_SyncRSSFetchError(t *testing.T) {
	t.Parallel()
	want := errors.New("feed down")
	stub := &fakeAPIClient{
		fetchRSS: func(ctx context.Context, username string) ([]ltapi.RSSItem, error) { return nil, want },
	}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	_, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"k","username":"u"}`)})
	if !errors.Is(err, want) {
		t.Errorf("expected wrapped %v, got %v", want, err)
	}
}

// TestConnector_SyncRateLimitedWrapsSentinel verifies that an RSS fetch
// returning ltapi.ErrRateLimited flows through Sync with the sentinel
// intact for errors.Is, and that a non-nil SyncReport is returned so the
// scheduler can read RetryAfter without tripping on a nil dereference.
func TestConnector_SyncRateLimitedWrapsSentinel(t *testing.T) {
	t.Parallel()
	stub := &fakeAPIClient{
		fetchRSS: func(ctx context.Context, username string) ([]ltapi.RSSItem, error) { return nil, ltapi.ErrRateLimited },
	}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	rep, err := c.Sync(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"k","username":"u"}`)})
	if !errors.Is(err, ltapi.ErrRateLimited) {
		t.Errorf("expected errors.Is(err, ErrRateLimited) = true, got %v", err)
	}
	if rep == nil {
		t.Fatal("expected non-nil SyncReport on rate-limit for scheduler to read RetryAfter")
	}
	if rep != nil && rep.RetryAfter == nil {
		t.Fatal("expected non-nil RetryAfter hint on rate-limit")
	}
	if rep != nil && rep.RetryAfter != nil && *rep.RetryAfter <= 0 {
		t.Errorf("expected positive RetryAfter, got %v", *rep.RetryAfter)
	}
}

// TestConnector_ParseSettings_RejectsUnknownFields guards against the
// common "apikey" (lowercase k) typo silently dropping the credential
// and making Test fail later with a confusing "requires settings.apiKey"
// error. DisallowUnknownFields promotes the typo to a parse-time error.
func TestConnector_ParseSettings_RejectsUnknownFields(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"apikey":"leaked-secret-12345","bogus":1}`)
	_, err := parseSettings(raw)
	if err == nil {
		t.Fatal("expected parse error for unknown fields")
	}
	if strings.Contains(err.Error(), "leaked-secret-12345") {
		t.Errorf("parseSettings error leaked the raw content: %v", err)
	}
}

// TestConnector_ParseSettings_ValidShapeAccepts confirms correctly-cased
// settings still unmarshal. Ensures the DisallowUnknownFields tightening
// did not accidentally reject the canonical shape.
func TestConnector_ParseSettings_ValidShapeAccepts(t *testing.T) {
	t.Parallel()
	s, err := parseSettings(json.RawMessage(`{"apiKey":"k","username":"u"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.APIKey != "k" || s.Username != "u" {
		t.Errorf("parseSettings = %+v", s)
	}
}

// TestConnector_TestProbe_FallbackIterates verifies the fallback list: if
// the first probe key fails, subsequent keys are tried and success on any
// is a success overall.
func TestConnector_TestProbe_FallbackIterates(t *testing.T) {
	t.Parallel()
	tried := []string{}
	stub := &fakeAPIClient{
		getAuthor: func(ctx context.Context, key string) (*ltapi.AuthorResponse, error) {
			tried = append(tried, key)
			if len(tried) < 2 {
				return nil, errors.New("first key missing")
			}
			return &ltapi.AuthorResponse{Raw: map[string]any{}}, nil
		},
	}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	if err := c.Test(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"k"}`)}); err != nil {
		t.Fatalf("Test: %v", err)
	}
	if len(tried) < 2 {
		t.Errorf("expected fallback iteration, only tried %v", tried)
	}
}

// TestConnector_TestProbe_AllFailReturnsLastErr checks that when every
// probe errors out, the LAST error is surfaced (so callers running
// errors.Is on it still see the underlying typed error).
func TestConnector_TestProbe_AllFailReturnsLastErr(t *testing.T) {
	t.Parallel()
	want := errors.New("unauthorized-ish")
	stub := &fakeAPIClient{
		getAuthor: func(ctx context.Context, key string) (*ltapi.AuthorResponse, error) {
			return nil, want
		},
	}
	c := New(&fakeImport{}).WithAPIClient(newStubFactory(stub))
	err := c.Test(context.Background(), connector.Config{Settings: json.RawMessage(`{"apiKey":"k"}`)})
	if !errors.Is(err, want) {
		t.Errorf("expected errors.Is(err, want) = true, got %v", err)
	}
}
