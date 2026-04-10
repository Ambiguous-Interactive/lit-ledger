package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	openLibraryUserAgent = "lit-ledger/1.0 (https://github.com/wallstop/lit-ledger)"
	openLibraryBaseURL   = "https://openlibrary.org"
	openLibraryCoverURL  = "https://covers.openlibrary.org/b/isbn/%s-L.jpg"
)

// OpenLibraryProvider fetches book metadata from the OpenLibrary API.
type OpenLibraryProvider struct {
	client  *http.Client
	limiter *time.Ticker
}

// NewOpenLibraryProvider returns a new OpenLibraryProvider with rate limiting at 1 request/second.
func NewOpenLibraryProvider() *OpenLibraryProvider {
	return &OpenLibraryProvider{
		client:  &http.Client{Timeout: 10 * time.Second},
		limiter: time.NewTicker(1 * time.Second),
	}
}

// Name returns the provider identifier.
func (p *OpenLibraryProvider) Name() string {
	return "openlibrary"
}

// Close releases resources held by the provider.
func (p *OpenLibraryProvider) Close() {
	p.limiter.Stop()
}

// SearchByISBN looks up a book by ISBN on OpenLibrary.
func (p *OpenLibraryProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	reqURL := fmt.Sprintf("%s/isbn/%s.json", openLibraryBaseURL, url.PathEscape(isbn))
	body, err := p.doRequest(ctx, reqURL)
	if err != nil {
		return nil, "", fmt.Errorf("openlibrary isbn lookup: %w", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, "", fmt.Errorf("openlibrary parsing response: %w", err)
	}

	md := &BookMetadata{
		CoverURL: fmt.Sprintf(openLibraryCoverURL, isbn),
	}

	md.Title = jsonString(raw, "title")
	md.Publishers = jsonStringArray(raw, "publishers")
	md.PublicationDate = jsonString(raw, "publish_date")
	md.PageCount = jsonInt(raw, "number_of_pages")
	md.OpenLibraryID = jsonString(raw, "key")

	// Try to extract description directly
	md.Description = extractDescription(raw)

	// Extract subjects
	md.Categories = jsonStringArray(raw, "subjects")

	// If there is a works key, follow the first work link for description/subjects
	if worksRaw, ok := raw["works"]; ok {
		var works []map[string]json.RawMessage
		if err := json.Unmarshal(worksRaw, &works); err == nil && len(works) > 0 {
			workKey := jsonString(works[0], "key")
			if workKey != "" && strings.HasPrefix(workKey, "/works/") {
				workMD, workErr := p.fetchWork(ctx, workKey)
				if workErr == nil && workMD != nil {
					if md.Description == "" {
						md.Description = workMD.Description
					}
					if len(md.Categories) == 0 {
						md.Categories = workMD.Categories
					}
				}
			}
		}
	}

	return md, string(body), nil
}

// SearchByTitle looks up a book by title and optional author on OpenLibrary.
func (p *OpenLibraryProvider) SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error) {
	params := url.Values{}
	params.Set("title", title)
	if author != "" {
		params.Set("author", author)
	}
	params.Set("limit", "1")

	reqURL := fmt.Sprintf("%s/search.json?%s", openLibraryBaseURL, params.Encode())
	body, err := p.doRequest(ctx, reqURL)
	if err != nil {
		return nil, "", fmt.Errorf("openlibrary title search: %w", err)
	}

	var result struct {
		Docs []json.RawMessage `json:"docs"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, "", fmt.Errorf("openlibrary parsing search response: %w", err)
	}
	if len(result.Docs) == 0 {
		return nil, string(body), fmt.Errorf("openlibrary: no results found for title %q", title)
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(result.Docs[0], &doc); err != nil {
		return nil, string(body), fmt.Errorf("openlibrary parsing doc: %w", err)
	}

	md := &BookMetadata{}
	md.Title = jsonString(doc, "title")
	md.Authors = jsonStringArray(doc, "author_name")
	md.Publishers = jsonStringArray(doc, "publisher")

	if yearRaw, ok := doc["first_publish_year"]; ok {
		var year int
		if err := json.Unmarshal(yearRaw, &year); err == nil && year > 0 {
			md.PublicationDate = fmt.Sprintf("%d", year)
		}
	}

	md.PageCount = jsonInt(doc, "number_of_pages_median")
	md.Categories = jsonStringArray(doc, "subject")

	// Extract ISBNs
	isbns := jsonStringArray(doc, "isbn")
	for _, isbnVal := range isbns {
		if len(isbnVal) == 10 && md.ISBN10 == "" {
			md.ISBN10 = isbnVal
		} else if len(isbnVal) == 13 && md.ISBN13 == "" {
			md.ISBN13 = isbnVal
		}
	}

	// Cover URL from cover_i
	if coverRaw, ok := doc["cover_i"]; ok {
		var coverID int
		if err := json.Unmarshal(coverRaw, &coverID); err == nil && coverID > 0 {
			md.CoverURL = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-L.jpg", coverID)
		}
	}

	return md, string(body), nil
}

// fetchWork retrieves description and subjects from an OpenLibrary work endpoint.
func (p *OpenLibraryProvider) fetchWork(ctx context.Context, workKey string) (*BookMetadata, error) {
	reqURL := fmt.Sprintf("%s%s.json", openLibraryBaseURL, workKey)
	body, err := p.doRequest(ctx, reqURL)
	if err != nil {
		return nil, fmt.Errorf("openlibrary fetching work: %w", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("openlibrary parsing work: %w", err)
	}

	md := &BookMetadata{}
	md.Description = extractDescription(raw)
	md.Categories = jsonStringArray(raw, "subjects")
	return md, nil
}

// doRequest performs an HTTP GET with rate limiting and the required User-Agent header.
func (p *OpenLibraryProvider) doRequest(ctx context.Context, reqURL string) ([]byte, error) {
	// Rate limit: wait for ticker
	select {
	case <-p.limiter.C:
	case <-ctx.Done():
		return nil, fmt.Errorf("context cancelled while rate limiting: %w", ctx.Err())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("User-Agent", openLibraryUserAgent)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openlibrary: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}
	return body, nil
}

// extractDescription extracts description from a JSON object that may be a string
// or an object with a "value" key (OpenLibrary format).
func extractDescription(raw map[string]json.RawMessage) string {
	descRaw, ok := raw["description"]
	if !ok {
		return ""
	}

	// Try as plain string first
	var desc string
	if err := json.Unmarshal(descRaw, &desc); err == nil {
		return desc
	}

	// Try as object with "value" key
	var descObj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(descRaw, &descObj); err == nil {
		return descObj.Value
	}

	return ""
}

// jsonString extracts a string value from a JSON object by key.
func jsonString(raw map[string]json.RawMessage, key string) string {
	val, ok := raw[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		return ""
	}
	return s
}

// jsonStringArray extracts a string array from a JSON object by key.
func jsonStringArray(raw map[string]json.RawMessage, key string) []string {
	val, ok := raw[key]
	if !ok {
		return nil
	}
	var arr []string
	if err := json.Unmarshal(val, &arr); err != nil {
		return nil
	}
	return arr
}

// jsonInt extracts an integer value from a JSON object by key.
func jsonInt(raw map[string]json.RawMessage, key string) int {
	val, ok := raw[key]
	if !ok {
		return 0
	}
	var n int
	if err := json.Unmarshal(val, &n); err != nil {
		return 0
	}
	return n
}
