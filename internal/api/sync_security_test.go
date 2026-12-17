package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func decodeResponseEnvelope(t *testing.T, raw []byte) map[string]any {
	t.Helper()

	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("json.Unmarshal() failed: %v\nbody=%s", err, string(raw))
	}
	return envelope
}

func responseDataObject(t *testing.T, envelope map[string]any) map[string]any {
	t.Helper()

	data, ok := envelope["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data field is not an object: %#v", envelope["data"])
	}
	return data
}

func TestSyncConfigResponsesDoNotExposeWebhookSecret(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	createBody := `{"name":"Webhook Source","method":"webhook","filePatterns":"*.epub","webhookSecret":"super-secret","isActive":true}`
	createRec := doRequest(t, e, http.MethodPost, "/api/sync/configs", createBody)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create config status = %d, want %d; body=%s", createRec.Code, http.StatusCreated, createRec.Body.String())
	}

	createdEnvelope := decodeResponseEnvelope(t, createRec.Body.Bytes())
	createdData := responseDataObject(t, createdEnvelope)
	if _, exists := createdData["webhookSecret"]; exists {
		t.Fatalf("create config response must not include webhookSecret: %v", createdData)
	}
	configured, ok := createdData["webhookSecretConfigured"].(bool)
	if !ok || !configured {
		t.Fatalf("create config response should set webhookSecretConfigured=true when secret exists: %v", createdData)
	}

	idFloat, ok := createdData["id"].(float64)
	if !ok {
		t.Fatalf("create config response missing numeric id: %v", createdData)
	}
	configID := int64(idFloat)

	getRec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/sync/configs/%d", configID), "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get config status = %d, want %d; body=%s", getRec.Code, http.StatusOK, getRec.Body.String())
	}
	getEnvelope := decodeResponseEnvelope(t, getRec.Body.Bytes())
	getData := responseDataObject(t, getEnvelope)
	if _, exists := getData["webhookSecret"]; exists {
		t.Fatalf("get config response must not include webhookSecret: %v", getData)
	}

	listRec := doRequest(t, e, http.MethodGet, "/api/sync/configs", "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list configs status = %d, want %d; body=%s", listRec.Code, http.StatusOK, listRec.Body.String())
	}
	listEnvelope := decodeResponseEnvelope(t, listRec.Body.Bytes())
	items, ok := listEnvelope["data"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("list configs response missing data array: %v", listEnvelope)
	}

	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("list item is not object: %#v", item)
		}
		if _, exists := obj["webhookSecret"]; exists {
			t.Fatalf("list config response must not include webhookSecret: %v", obj)
		}
	}
}

func TestSyncConfigUpdateSecretPreservationSemantics(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	repo := db.NewSyncRepository(database)

	createBody := `{"name":"Webhook Source","method":"webhook","filePatterns":"*.epub","webhookSecret":"super-secret"}`
	createRec := doRequest(t, e, http.MethodPost, "/api/sync/configs", createBody)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create config status = %d, want %d; body=%s", createRec.Code, http.StatusCreated, createRec.Body.String())
	}

	createdEnvelope := decodeResponseEnvelope(t, createRec.Body.Bytes())
	createdData := responseDataObject(t, createdEnvelope)
	idFloat, ok := createdData["id"].(float64)
	if !ok {
		t.Fatalf("create config response missing numeric id: %v", createdData)
	}
	configID := int64(idFloat)

	updateWithoutSecret := `{"name":"Webhook Source","method":"webhook","filePatterns":"*.epub"}`
	updateRec := doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/sync/configs/%d", configID), updateWithoutSecret)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update without secret status = %d, want %d; body=%s", updateRec.Code, http.StatusOK, updateRec.Body.String())
	}

	cfg, err := repo.GetConfig(context.Background(), configID)
	if err != nil {
		t.Fatalf("GetConfig() after update without secret: %v", err)
	}
	if cfg.WebhookSecret != "super-secret" {
		t.Fatalf("webhook secret should be preserved when update omits field, got %q", cfg.WebhookSecret)
	}

	updateWithExplicitClear := `{"name":"Webhook Source","method":"webhook","filePatterns":"*.epub","webhookSecret":""}`
	clearRec := doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/sync/configs/%d", configID), updateWithExplicitClear)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("update with explicit clear status = %d, want %d; body=%s", clearRec.Code, http.StatusOK, clearRec.Body.String())
	}

	cfg, err = repo.GetConfig(context.Background(), configID)
	if err != nil {
		t.Fatalf("GetConfig() after explicit clear: %v", err)
	}
	if cfg.WebhookSecret != "" {
		t.Fatalf("webhook secret should be cleared when update explicitly sets empty string, got %q", cfg.WebhookSecret)
	}
}
