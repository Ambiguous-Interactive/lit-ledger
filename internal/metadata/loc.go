package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const locBaseURL = "https://www.loc.gov/books/"

// LOCProvider fetches book metadata from the Library of Congress API.
type LOCProvider struct {
	client *http.Client
}

// NewLOCProvider returns a new Library of Congress metadata provider.
func NewLOCProvider() *LOCProvider {
	return &LOCProvider{
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

// Name returns the provider identifier.
func (p *LOCProvider) Name() string {
	return "loc"
}

// SearchByISBN looks up a book by ISBN on the Library of Congress.
func (p *LOCProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	return p.search(ctx, isbn)
}

// SearchByTitle looks up a book by title and optional author on the Library of Congress.
func (p *LOCProvider) SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error) {
	query := title
	if author != "" {
		query += " " + author
	}
	return p.search(ctx, query)
}

// locResponse represents the top-level Library of Congress search response.
type locResponse struct {
	Results []locResult `json:"results"`
}

// locResult represents a single result from the Library of Congress API.
type locResult struct {
	Title       string   `json:"title"`
	Contributor []string `json:"contributor"`
	Date        string   `json:"date"`
	Description []string `json:"description"`
	NumberLCCN  []string `json:"number_lccn"`
}

// search performs a search query against the Library of Congress API.
func (p *LOCProvider) search(ctx context.Context, query string) (*BookMetadata, string, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("fo", "json")

	reqURL := fmt.Sprintf("%s?%s", locBaseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("loc creating request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("loc executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("loc: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, "", fmt.Errorf("loc reading response: %w", err)
	}

	var result locResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, "", fmt.Errorf("loc parsing response: %w", err)
	}

	if len(result.Results) == 0 {
		return nil, string(body), fmt.Errorf("loc: no results found for query %q", query)
	}

	r := result.Results[0]

	md := &BookMetadata{
		Title:           r.Title,
		Authors:         r.Contributor,
		PublicationDate: r.Date,
	}

	if len(r.Description) > 0 {
		md.Description = r.Description[0]
	}

	if len(r.NumberLCCN) > 0 {
		md.LCCN = r.NumberLCCN[0]
	}

	return md, string(body), nil
}
