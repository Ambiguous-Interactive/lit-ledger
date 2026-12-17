package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func TestWizardCompletionPersistsConsistentState(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	seed := config.WizardState{
		CurrentStep: config.StepTheme,
		Completed:   false,
		StepData: map[string]any{
			"theme": "light",
		},
	}
	seedRaw, err := json.Marshal(seed)
	if err != nil {
		t.Fatalf("json.Marshal(seed) returned unexpected error: %v", err)
	}
	if err := repo.Set(context.Background(), "wizard_state", string(seedRaw)); err != nil {
		t.Fatalf("Set(wizard_state) returned unexpected error: %v", err)
	}

	rec := doRequest(t, e, http.MethodPut, "/api/wizard/complete", `{"stepData":{"finalCheck":"ok"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update wizard complete: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	completed, err := repo.Get(context.Background(), "wizard_completed")
	if err != nil {
		t.Fatalf("Get(wizard_completed) returned unexpected error: %v", err)
	}
	if completed.Value != "true" {
		t.Fatalf("wizard_completed value = %q, want %q", completed.Value, "true")
	}

	storedStateCfg, err := repo.Get(context.Background(), "wizard_state")
	if err != nil {
		t.Fatalf("Get(wizard_state) returned unexpected error: %v", err)
	}

	var storedState config.WizardState
	if err := json.Unmarshal([]byte(storedStateCfg.Value), &storedState); err != nil {
		t.Fatalf("json.Unmarshal(wizard_state) returned unexpected error: %v", err)
	}
	if storedState.CurrentStep != config.StepComplete {
		t.Fatalf("storedState.CurrentStep = %q, want %q", storedState.CurrentStep, config.StepComplete)
	}
	if !storedState.Completed {
		t.Fatal("storedState.Completed = false, want true")
	}
	if got := storedState.StepData["theme"]; got != "light" {
		t.Fatalf("storedState.StepData[theme] = %v, want %q", got, "light")
	}
	if got := storedState.StepData["finalCheck"]; got != "ok" {
		t.Fatalf("storedState.StepData[finalCheck] = %v, want %q", got, "ok")
	}
}

func TestWizardIntermediateStepDoesNotSetCompletionFlag(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	rec := doRequest(t, e, http.MethodPut, "/api/wizard/data_directory", `{"stepData":{"path":"/tmp/library"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update wizard data_directory: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	_, err := repo.Get(context.Background(), "wizard_completed")
	if !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Get(wizard_completed) error = %v, want ErrNotFound", err)
	}

	storedStateCfg, err := repo.Get(context.Background(), "wizard_state")
	if err != nil {
		t.Fatalf("Get(wizard_state) returned unexpected error: %v", err)
	}

	var storedState config.WizardState
	if err := json.Unmarshal([]byte(storedStateCfg.Value), &storedState); err != nil {
		t.Fatalf("json.Unmarshal(wizard_state) returned unexpected error: %v", err)
	}
	if storedState.CurrentStep != config.StepDataDir {
		t.Fatalf("storedState.CurrentStep = %q, want %q", storedState.CurrentStep, config.StepDataDir)
	}
	if storedState.Completed {
		t.Fatal("storedState.Completed = true, want false")
	}
	if got := storedState.StepData["path"]; got != "/tmp/library" {
		t.Fatalf("storedState.StepData[path] = %v, want %q", got, "/tmp/library")
	}
}

func TestWizardRejectsNonFinalUpdatesAfterCompletion(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	seed := config.WizardState{
		CurrentStep: config.StepComplete,
		Completed:   true,
		StepData: map[string]any{
			"theme": "light",
		},
	}
	seedRaw, err := json.Marshal(seed)
	if err != nil {
		t.Fatalf("json.Marshal(seed) returned unexpected error: %v", err)
	}
	if err := repo.SetMany(context.Background(), map[string]string{
		"wizard_state":     string(seedRaw),
		"wizard_completed": "true",
	}); err != nil {
		t.Fatalf("SetMany(seed) returned unexpected error: %v", err)
	}

	rec := doRequest(t, e, http.MethodPut, "/api/wizard/theme", `{"stepData":{"theme":"dark"}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Update wizard theme after completion: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	storedStateCfg, err := repo.Get(context.Background(), "wizard_state")
	if err != nil {
		t.Fatalf("Get(wizard_state) returned unexpected error: %v", err)
	}

	var storedState config.WizardState
	if err := json.Unmarshal([]byte(storedStateCfg.Value), &storedState); err != nil {
		t.Fatalf("json.Unmarshal(wizard_state) returned unexpected error: %v", err)
	}
	if storedState.CurrentStep != config.StepComplete {
		t.Fatalf("storedState.CurrentStep = %q, want %q", storedState.CurrentStep, config.StepComplete)
	}
	if !storedState.Completed {
		t.Fatal("storedState.Completed = false, want true")
	}
	if got := storedState.StepData["theme"]; got != "light" {
		t.Fatalf("storedState.StepData[theme] = %v, want %q", got, "light")
	}
}

func TestWizardStateReconcilesCompletionFlagAndState(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	seed := config.WizardState{
		CurrentStep: config.StepTheme,
		Completed:   false,
		StepData: map[string]any{
			"theme": "light",
		},
	}
	seedRaw, err := json.Marshal(seed)
	if err != nil {
		t.Fatalf("json.Marshal(seed) returned unexpected error: %v", err)
	}
	if err := repo.SetMany(context.Background(), map[string]string{
		"wizard_state":     string(seedRaw),
		"wizard_completed": "true",
	}); err != nil {
		t.Fatalf("SetMany(seed) returned unexpected error: %v", err)
	}

	rec := doRequest(t, e, http.MethodGet, "/api/wizard", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Get wizard state: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data config.WizardState `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)

	if !resp.Data.Completed {
		t.Fatal("response state.Completed = false, want true")
	}
	if resp.Data.CurrentStep != config.StepComplete {
		t.Fatalf("response state.CurrentStep = %q, want %q", resp.Data.CurrentStep, config.StepComplete)
	}

	storedStateCfg, err := repo.Get(context.Background(), "wizard_state")
	if err != nil {
		t.Fatalf("Get(wizard_state) returned unexpected error: %v", err)
	}

	var storedState config.WizardState
	if err := json.Unmarshal([]byte(storedStateCfg.Value), &storedState); err != nil {
		t.Fatalf("json.Unmarshal(wizard_state) returned unexpected error: %v", err)
	}
	if !storedState.Completed {
		t.Fatal("stored state.Completed = false, want true")
	}
	if storedState.CurrentStep != config.StepComplete {
		t.Fatalf("stored state.CurrentStep = %q, want %q", storedState.CurrentStep, config.StepComplete)
	}
}

func TestWizardMalformedCompletionFlagIsRepaired(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	seed := config.WizardState{
		CurrentStep: config.StepTheme,
		Completed:   false,
		StepData: map[string]any{
			"theme": "light",
		},
	}
	seedRaw, err := json.Marshal(seed)
	if err != nil {
		t.Fatalf("json.Marshal(seed) returned unexpected error: %v", err)
	}
	if err := repo.SetMany(context.Background(), map[string]string{
		"wizard_state":     string(seedRaw),
		"wizard_completed": "not-a-bool",
	}); err != nil {
		t.Fatalf("SetMany(seed) returned unexpected error: %v", err)
	}

	rec := doRequest(t, e, http.MethodGet, "/api/wizard", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Get wizard state: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data config.WizardState `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)

	if resp.Data.Completed {
		t.Fatal("response state.Completed = true, want false")
	}
	if resp.Data.CurrentStep != config.StepTheme {
		t.Fatalf("response state.CurrentStep = %q, want %q", resp.Data.CurrentStep, config.StepTheme)
	}

	completed, err := repo.Get(context.Background(), "wizard_completed")
	if err != nil {
		t.Fatalf("Get(wizard_completed) returned unexpected error: %v", err)
	}
	if completed.Value != "false" {
		t.Fatalf("wizard_completed value = %q, want %q", completed.Value, "false")
	}
}

// TestCalibreSyncAsyncCreatesSyncLogRow is the load-bearing invariant the
// wizard depends on: once the Calibre library is created and the frontend
// calls /api/calibre/libraries/:id/sync, a calibre_sync_log row MUST exist
// with status in {"running", "completed"} — NOT "failed".
//
// Design choice (documented per review): we relocate the original
// "TestWizardCompletionWithCalibreLibraryQueuesSync" assertion here instead
// of driving it through the full wizard flow. Rationale: the wizard backend
// does not itself trigger the sync — that is the frontend's responsibility
// (see web/src/pages/SetupWizard.tsx). Asserting "complete-wizard → sync log
// appears" purely in backend Go would require simulating frontend behaviour,
// which is what makes the test tautological. The honest invariant the
// backend must uphold is the one below: SyncAsync reliably creates a sync
// log row. The frontend coverage lives in SetupWizard.test.tsx.
//
// We use a real metadata.db file that is a valid empty SQLite database so
// the sync goroutine opens it successfully and transitions 'running' →
// 'completed' rather than failing on schema. The assertion rejects 'failed'.
func TestCalibreSyncAsyncCreatesSyncLogRow(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	// Build a real, empty SQLite database at <libDir>/metadata.db. The
	// calibre Reader requires a valid SQLite header; passing an empty file
	// would force the sync to fail — which would defeat the invariant we
	// assert below (status must not be 'failed').
	libDir := t.TempDir()
	metadataPath := filepath.Join(libDir, "metadata.db")
	seedDB, err := sql.Open("sqlite", metadataPath)
	if err != nil {
		t.Fatalf("open seed metadata.db: %v", err)
	}
	// Materialise the Calibre schema surfaces the reader needs so ListBooks
	// returns an empty slice cleanly (transitioning 'running' → 'completed')
	// rather than failing on a missing table.
	schema := []string{
		`CREATE TABLE books (id INTEGER PRIMARY KEY, title TEXT, sort TEXT, timestamp TEXT, pubdate TEXT, series_index REAL, author_sort TEXT, path TEXT, uuid TEXT, has_cover INTEGER, last_modified TEXT)`,
		`CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT, sort TEXT, link TEXT)`,
		`CREATE TABLE books_authors_link (id INTEGER PRIMARY KEY, book INTEGER, author INTEGER)`,
		`CREATE TABLE identifiers (id INTEGER PRIMARY KEY, book INTEGER, type TEXT, val TEXT)`,
		`CREATE TABLE data (id INTEGER PRIMARY KEY, book INTEGER, format TEXT, uncompressed_size INTEGER, name TEXT)`,
		`CREATE TABLE comments (id INTEGER PRIMARY KEY, book INTEGER, text TEXT)`,
		`CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE books_tags_link (id INTEGER PRIMARY KEY, book INTEGER, tag INTEGER)`,
		`CREATE TABLE series (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE books_series_link (id INTEGER PRIMARY KEY, book INTEGER, series INTEGER)`,
		`CREATE TABLE publishers (id INTEGER PRIMARY KEY, name TEXT, sort TEXT)`,
		`CREATE TABLE books_publishers_link (id INTEGER PRIMARY KEY, book INTEGER, publisher INTEGER)`,
		`CREATE TABLE languages (id INTEGER PRIMARY KEY, lang_code TEXT)`,
		`CREATE TABLE books_languages_link (id INTEGER PRIMARY KEY, book INTEGER, lang_code INTEGER)`,
		`CREATE TABLE ratings (id INTEGER PRIMARY KEY, rating INTEGER)`,
		`CREATE TABLE books_ratings_link (id INTEGER PRIMARY KEY, book INTEGER, rating INTEGER)`,
	}
	for _, stmt := range schema {
		if _, err := seedDB.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	if err := seedDB.Close(); err != nil {
		t.Fatalf("close seed metadata.db: %v", err)
	}

	// Create the library, then trigger an async sync.
	createPayload, err := json.Marshal(map[string]string{
		"name":        "Main",
		"libraryPath": libDir,
	})
	if err != nil {
		t.Fatalf("json.Marshal(create calibre payload): %v", err)
	}
	createRec := doRequest(t, e, http.MethodPost, "/api/calibre/libraries", string(createPayload))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create library: %d %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, createRec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("created library has zero id")
	}

	syncRec := doRequest(t, e, http.MethodPost,
		"/api/calibre/libraries/"+strconv.FormatInt(createResp.Data.ID, 10)+"/sync", "")
	if syncRec.Code != http.StatusAccepted {
		t.Fatalf("trigger sync: %d %s", syncRec.Code, syncRec.Body.String())
	}

	// Poll briefly for the sync log row. Status must be running or
	// completed — never failed.
	reader := database.Reader()
	deadline := time.Now().Add(2 * time.Second)
	var count int
	var status string
	for time.Now().Before(deadline) {
		if err := reader.QueryRowContext(context.Background(),
			`SELECT COUNT(*), COALESCE(MAX(status),'') FROM calibre_sync_log`).Scan(&count, &status); err != nil {
			t.Fatalf("query calibre_sync_log: %v", err)
		}
		if count > 0 && status != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if count == 0 {
		t.Fatal("expected at least one calibre_sync_log row after SyncAsync, got 0")
	}
	switch status {
	case "running", "completed":
		// expected invariant: sync was QUEUED (running) or completed.
	default:
		t.Errorf("calibre_sync_log status = %q, want running|completed (never failed)", status)
	}
}

func TestWizardCalibreStepPersistsCalibreEnabledFalse(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	// Advance wizard through welcome and data_directory so we can navigate to calibre.
	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/welcome", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update welcome: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/data_directory", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update data_directory: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec := doRequest(t, e, http.MethodPut, "/api/wizard/calibre", `{"stepData":{"calibre":{"enabled":false}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update calibre: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := repo.Get(context.Background(), config.AppConfigKeyCalibreEnabled)
	if err != nil {
		t.Fatalf("Get(calibre_enabled) returned unexpected error: %v", err)
	}
	if stored.Value != "false" {
		t.Fatalf("calibre_enabled = %q, want %q", stored.Value, "false")
	}
}

func TestWizardCalibreStepPersistsCalibreEnabledTrueWithoutCreatingLibrary(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/welcome", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update welcome: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/data_directory", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update data_directory: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	body := `{"stepData":{"calibre":{"enabled":true,"name":"Main Library","libraryPath":"/tmp/calibre"}}}`
	rec := doRequest(t, e, http.MethodPut, "/api/wizard/calibre", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update calibre: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := repo.Get(context.Background(), config.AppConfigKeyCalibreEnabled)
	if err != nil {
		t.Fatalf("Get(calibre_enabled) returned unexpected error: %v", err)
	}
	if stored.Value != "true" {
		t.Fatalf("calibre_enabled = %q, want %q", stored.Value, "true")
	}

	// Verify the wizard did NOT create a calibre library — that's the frontend's job.
	listRec := doRequest(t, e, http.MethodGet, "/api/calibre/libraries", "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("List calibre libraries: expected 200, got %d: %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Data []map[string]any `json:"data"`
	}
	parseJSON(t, listRec.Body, &listResp)
	if len(listResp.Data) != 0 {
		t.Fatalf("expected 0 libraries created by wizard, got %d: %+v", len(listResp.Data), listResp.Data)
	}
}

func TestWizardCalibreStepWithoutEnabledFlagDoesNotPersistCalibreEnabled(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/welcome", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update welcome: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, e, http.MethodPut, "/api/wizard/data_directory", `{"stepData":{}}`); rec.Code != http.StatusOK {
		t.Fatalf("Update data_directory: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// No "calibre" object in stepData — handler must not touch calibre_enabled.
	rec := doRequest(t, e, http.MethodPut, "/api/wizard/calibre", `{"stepData":{"note":"skipped"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update calibre: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	_, err := repo.Get(context.Background(), config.AppConfigKeyCalibreEnabled)
	if !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Get(calibre_enabled) error = %v, want ErrNotFound (no persistence without flag)", err)
	}
}

func TestWizardCalibreStepNonBoolEnabledShapesDoNotPersist(t *testing.T) {
	t.Parallel()

	// Exotic JSON shapes for stepData.calibre.enabled (null, numbers, arrays,
	// objects) must be treated as "no flag present" rather than rejected: the
	// wizard step carries unrelated fields and we don't want to reject a step
	// purely because a neighbour value has an unexpected type. The assertion
	// is: HTTP 200, no calibre_enabled row persisted.
	tests := []struct {
		name string
		body string
	}{
		{name: "null", body: `{"stepData":{"calibre":{"enabled":null}}}`},
		{name: "number", body: `{"stepData":{"calibre":{"enabled":1}}}`},
		{name: "array", body: `{"stepData":{"calibre":{"enabled":[true]}}}`},
		{name: "object", body: `{"stepData":{"calibre":{"enabled":{"v":true}}}}`},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, database := setupTestServer(t)
			repo := db.NewConfigRepository(database)

			if rec := doRequest(t, e, http.MethodPut, "/api/wizard/welcome", `{"stepData":{}}`); rec.Code != http.StatusOK {
				t.Fatalf("Update welcome: expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			if rec := doRequest(t, e, http.MethodPut, "/api/wizard/data_directory", `{"stepData":{}}`); rec.Code != http.StatusOK {
				t.Fatalf("Update data_directory: expected 200, got %d: %s", rec.Code, rec.Body.String())
			}

			rec := doRequest(t, e, http.MethodPut, "/api/wizard/calibre", tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("Update calibre: expected 200, got %d: %s", rec.Code, rec.Body.String())
			}

			if _, err := repo.Get(context.Background(), config.AppConfigKeyCalibreEnabled); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("Get(calibre_enabled) error = %v, want ErrNotFound (no persistence for exotic %s shape)", err, tc.name)
			}
		})
	}
}

func TestWizardUpdateRepairsMissingStepDataMap(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewConfigRepository(database)

	if err := repo.Set(context.Background(), "wizard_state", `{"currentStep":"welcome","completed":false}`); err != nil {
		t.Fatalf("Set(wizard_state) returned unexpected error: %v", err)
	}

	rec := doRequest(t, e, http.MethodPut, "/api/wizard/welcome", `{"stepData":{"locale":"en-US"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update wizard welcome: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data config.WizardState `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)

	if resp.Data.StepData == nil {
		t.Fatal("response state.StepData is nil, want initialized map")
	}
	if got := resp.Data.StepData["locale"]; got != "en-US" {
		t.Fatalf("response state.StepData[locale] = %v, want %q", got, "en-US")
	}

	storedStateCfg, err := repo.Get(context.Background(), "wizard_state")
	if err != nil {
		t.Fatalf("Get(wizard_state) returned unexpected error: %v", err)
	}

	var storedState config.WizardState
	if err := json.Unmarshal([]byte(storedStateCfg.Value), &storedState); err != nil {
		t.Fatalf("json.Unmarshal(wizard_state) returned unexpected error: %v", err)
	}
	if storedState.StepData == nil {
		t.Fatal("stored state.StepData is nil, want initialized map")
	}
	if got := storedState.StepData["locale"]; got != "en-US" {
		t.Fatalf("stored state.StepData[locale] = %v, want %q", got, "en-US")
	}
}
