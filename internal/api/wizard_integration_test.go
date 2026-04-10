package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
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
