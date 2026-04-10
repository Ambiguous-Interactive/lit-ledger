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

const googleBooksBaseURL = "https://www.googleapis.com/books/v1/volumes"

// GoogleBooksProvider fetches book metadata from the Google Books API.
type GoogleBooksProvider struct {
	client *http.Client
	apiKey string
}

// NewGoogleBooksProvider returns a new GoogleBooksProvider. If apiKey is empty,
// requests are made without authentication (lower quota).
func NewGoogleBooksProvider(apiKey string) *GoogleBooksProvider {
	return &GoogleBooksProvider{
		client: &http.Client{Timeout: 10 * time.Second},
		apiKey: apiKey,
	}
}

// Name returns the provider identifier.
func (p *GoogleBooksProvider) Name() string {
	return "google"
}

// SearchByISBN looks up a book by ISBN on Google Books.
func (p *GoogleBooksProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	query := fmt.Sprintf("isbn:%s", cleanISBN(isbn))
	return p.search(ctx, query)
}

// SearchByTitle looks up a book by title and optional author on Google Books.
func (p *GoogleBooksProvider) SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error) {
	query := fmt.Sprintf("intitle:\"%s\"", strings.ReplaceAll(title, "\"", ""))
	if author != "" {
		query += fmt.Sprintf("+inauthor:\"%s\"", strings.ReplaceAll(author, "\"", ""))
	}
	return p.search(ctx, query)
}

// cleanISBN strips all characters except digits and X/x from an ISBN string.
func cleanISBN(isbn string) string {
	var b strings.Builder
	for _, r := range isbn {
		if (r >= '0' && r <= '9') || r == 'X' || r == 'x' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// googleBooksResponse represents the top-level Google Books API response.
type googleBooksResponse struct {
	TotalItems int               `json:"totalItems"`
	Items      []googleBooksItem `json:"items"`
}

// googleBooksItem represents a single volume in the Google Books API response.
type googleBooksItem struct {
	ID         string                `json:"id"`
	VolumeInfo googleBooksVolumeInfo `json:"volumeInfo"`
}

// googleBooksVolumeInfo holds volume metadata from Google Books.
type googleBooksVolumeInfo struct {
	Title               string                  `json:"title"`
	Subtitle            string                  `json:"subtitle"`
	Description         string                  `json:"description"`
	Authors             []string                `json:"authors"`
	Publisher           string                  `json:"publisher"`
	PublishedDate       string                  `json:"publishedDate"`
	Language            string                  `json:"language"`
	PageCount           int                     `json:"pageCount"`
	Categories          []string                `json:"categories"`
	ImageLinks          *googleBooksImageLinks  `json:"imageLinks"`
	IndustryIdentifiers []googleBooksIndustryID `json:"industryIdentifiers"`
}

// googleBooksImageLinks holds cover image URLs from Google Books.
type googleBooksImageLinks struct {
	Thumbnail      string `json:"thumbnail"`
	SmallThumbnail string `json:"smallThumbnail"`
}

// googleBooksIndustryID represents an ISBN or other industry identifier.
type googleBooksIndustryID struct {
	Type       string `json:"type"`
	Identifier string `json:"identifier"`
}

// search performs a Google Books volume search with the given query string.
func (p *GoogleBooksProvider) search(ctx context.Context, query string) (*BookMetadata, string, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("maxResults", "1")
	if p.apiKey != "" {
		params.Set("key", p.apiKey)
	}

	reqURL := fmt.Sprintf("%s?%s", googleBooksBaseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("google books creating request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("google books executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("googlebooks: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, "", fmt.Errorf("google books reading response: %w", err)
	}

	var result googleBooksResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, "", fmt.Errorf("google books parsing response: %w", err)
	}

	if len(result.Items) == 0 {
		return nil, string(body), fmt.Errorf("google books: no results found for query %q", query)
	}

	item := result.Items[0]
	vi := item.VolumeInfo

	md := &BookMetadata{
		Title:           vi.Title,
		Subtitle:        vi.Subtitle,
		Description:     vi.Description,
		Authors:         vi.Authors,
		PublicationDate: vi.PublishedDate,
		Language:        vi.Language,
		PageCount:       vi.PageCount,
		Categories:      vi.Categories,
		GoogleID:        item.ID,
	}

	if vi.Publisher != "" {
		md.Publishers = []string{vi.Publisher}
	}

	if vi.ImageLinks != nil && vi.ImageLinks.Thumbnail != "" {
		md.CoverURL = vi.ImageLinks.Thumbnail
	}

	for _, id := range vi.IndustryIdentifiers {
		switch id.Type {
		case "ISBN_10":
			md.ISBN10 = id.Identifier
		case "ISBN_13":
			md.ISBN13 = id.Identifier
		}
	}

	return md, string(body), nil
}
