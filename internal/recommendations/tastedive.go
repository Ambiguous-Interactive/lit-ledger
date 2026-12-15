package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

const tasteDiveBaseURL = "https://tastedive.com/api/similar"

// TasteDiveResult represents a single recommendation from TasteDive.
type TasteDiveResult struct {
	Name string `json:"Name"`
	Type string `json:"Type"`
}

// TasteDiveResponse is the API response from TasteDive.
type TasteDiveResponse struct {
	Similar struct {
		Info    []TasteDiveResult `json:"Info"`
		Results []TasteDiveResult `json:"Results"`
	} `json:"Similar"`
}

// TasteDiveClient queries the TasteDive API for book recommendations.
type TasteDiveClient struct {
	apiKey     string
	httpClient *http.Client
}

// NewTasteDiveClient creates a new TasteDive API client. If apiKey is empty,
// the client uses the free (keyless) tier with stricter rate limits.
//
// The underlying HTTP client is built via observability.NewProviderClient
// so every outbound span carries `provider="tastedive"`, feeding the
// Latency dashboard's per-provider drill-down and the
// /api/otel/spans?scope=external filter.
func NewTasteDiveClient(apiKey string) *TasteDiveClient {
	return &TasteDiveClient{
		apiKey:     apiKey,
		httpClient: observability.NewProviderClientWithTimeout("tastedive", nil, 15*time.Second),
	}
}

// SimilarBooks queries TasteDive for books similar to the given title.
// Returns up to limit results. The query parameter should be "book title" or
// "author: book title" for better accuracy.
func (c *TasteDiveClient) SimilarBooks(ctx context.Context, query string, limit int) ([]TasteDiveResult, error) {
	if limit <= 0 {
		limit = 10
	}

	params := url.Values{}
	params.Set("q", "book:"+query)
	params.Set("type", "books")
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("info", "1")

	if c.apiKey != "" {
		params.Set("k", c.apiKey)
	}

	reqURL := tasteDiveBaseURL + "?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating TasteDive request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("TasteDive request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("TasteDive returned status %d: %s", resp.StatusCode, body)
	}

	var apiResp TasteDiveResponse
	limitedBody := io.LimitReader(resp.Body, 5<<20) // 5 MiB limit
	if err := json.NewDecoder(limitedBody).Decode(&apiResp); err != nil {
		return nil, fmt.Errorf("decoding TasteDive response: %w", err)
	}

	// Filter to only book-type results.
	var books []TasteDiveResult
	for _, r := range apiResp.Similar.Results {
		if strings.EqualFold(r.Type, "book") {
			books = append(books, r)
		}
	}
	return books, nil
}
