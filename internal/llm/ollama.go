// Package llm provides a client for interacting with Ollama language models.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// Client communicates with an Ollama instance.
type Client struct {
	baseURL         string
	baseURLResolver func(context.Context) string
	model           string
	embedModel      string
	httpClient      *http.Client
}

// NewClient creates a new Ollama API client.
//
// The underlying HTTP client is built via observability.NewProviderClient
// so every outbound span carries `provider="ollama"`. Ollama embed/generate
// calls can run for tens of seconds, so the Client.Timeout stays at 120s.
func NewClient(baseURL, model, embedModel string) *Client {
	return NewClientWithBaseURLResolver(baseURL, model, embedModel, nil)
}

// NewClientWithBaseURLResolver creates a client whose base URL can be
// resolved per request. The static baseURL remains the fallback when resolver
// is nil or returns an empty string.
func NewClientWithBaseURLResolver(baseURL, model, embedModel string, resolver func(context.Context) string) *Client {
	return &Client{
		baseURL:         strings.TrimRight(baseURL, "/"),
		baseURLResolver: resolver,
		model:           model,
		embedModel:      embedModel,
		httpClient:      observability.NewProviderClientWithTimeout("ollama", nil, 120*time.Second),
	}
}

func (c *Client) resolveBaseURL(ctx context.Context) string {
	if c.baseURLResolver != nil {
		if resolved := strings.TrimRight(strings.TrimSpace(c.baseURLResolver(ctx)), "/"); resolved != "" {
			return resolved
		}
	}
	return c.baseURL
}

// generateRequest is the request payload for Ollama's /api/generate endpoint.
type generateRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
}

// generateResponse is the response from Ollama's /api/generate endpoint.
type generateResponse struct {
	Model    string `json:"model"`
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

// embedRequest is the request payload for Ollama's /api/embed endpoint.
type embedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

// embedResponse is the response from Ollama's /api/embed endpoint.
type embedResponse struct {
	Model      string      `json:"model"`
	Embeddings [][]float64 `json:"embeddings"`
}

// modelListResponse is the response from Ollama's /api/tags endpoint.
type modelListResponse struct {
	Models []modelInfo `json:"models"`
}

// modelInfo describes a single model available in Ollama.
type modelInfo struct {
	Name string `json:"name"`
}

// Generate sends a prompt to Ollama and returns the full response text.
func (c *Client) Generate(ctx context.Context, prompt string) (string, error) {
	reqBody := generateRequest{
		Model:  c.model,
		Prompt: prompt,
		Stream: false,
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshaling generate request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolveBaseURL(ctx)+"/api/generate", bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("creating generate request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("sending generate request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("ollama generate returned %d: %s", resp.StatusCode, body)
	}

	limited := io.LimitReader(resp.Body, 10*1024*1024) // 10 MiB max
	var result generateResponse
	if err := json.NewDecoder(limited).Decode(&result); err != nil {
		return "", fmt.Errorf("decoding generate response: %w", err)
	}

	return result.Response, nil
}

// Embed generates a vector embedding for the given text.
func (c *Client) Embed(ctx context.Context, text string) ([]float64, error) {
	reqBody := embedRequest{
		Model: c.embedModel,
		Input: text,
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshaling embed request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolveBaseURL(ctx)+"/api/embed", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("creating embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending embed request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("ollama embed returned %d: %s", resp.StatusCode, body)
	}

	limited := io.LimitReader(resp.Body, 10*1024*1024) // 10 MiB max
	var result embedResponse
	if err := json.NewDecoder(limited).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding embed response: %w", err)
	}

	if len(result.Embeddings) == 0 {
		return nil, fmt.Errorf("ollama returned no embeddings")
	}

	return result.Embeddings[0], nil
}

// ListModels returns the names of models available in the Ollama instance.
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.resolveBaseURL(ctx)+"/api/tags", nil)
	if err != nil {
		return nil, fmt.Errorf("creating list models request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("listing models: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("ollama list models returned %d: %s", resp.StatusCode, body)
	}

	var result modelListResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding models response: %w", err)
	}

	names := make([]string, len(result.Models))
	for i, m := range result.Models {
		names[i] = m.Name
	}

	return names, nil
}

// Ping checks whether the Ollama service is reachable.
func (c *Client) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.resolveBaseURL(ctx)+"/api/tags", nil)
	if err != nil {
		return fmt.Errorf("creating ping request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("pinging ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ollama returned status %d", resp.StatusCode)
	}
	return nil
}

// Model returns the configured generation model name.
func (c *Client) Model() string {
	return c.model
}

// EmbedModel returns the configured embedding model name.
func (c *Client) EmbedModel() string {
	return c.embedModel
}

// BaseURL returns the configured Ollama base URL.
func (c *Client) BaseURL() string {
	return c.resolveBaseURL(context.Background())
}

// BaseURLWithContext returns the resolved Ollama base URL using the
// caller's context. Request-scoped status paths should prefer this over
// BaseURL so a slow supervisor lookup observes client cancellation.
func (c *Client) BaseURLWithContext(ctx context.Context) string {
	return c.resolveBaseURL(ctx)
}
