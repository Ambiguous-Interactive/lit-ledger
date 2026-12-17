package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

const googleBooksBaseURL = "https://www.googleapis.com/books/v1/volumes"

// GoogleBooksProvider fetches book metadata from the Google Books API.
type GoogleBooksProvider struct {
	client *http.Client
	apiKey string
	// baseURL is overridable in tests; production callers leave it empty
	// to fall back to googleBooksBaseURL.
	baseURL string
}

// NewGoogleBooksProvider returns a new GoogleBooksProvider. If apiKey is empty,
// requests are made without authentication (lower quota).
//
// The HTTP client is built via observability.NewProviderClient so every
// outbound span carries `provider="google_books"`.
func NewGoogleBooksProvider(apiKey string) *GoogleBooksProvider {
	return &GoogleBooksProvider{
		client: observability.NewProviderClientWithTimeout("google_books", nil, 10*time.Second),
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
	candidates, raw, err := p.searchOne(ctx, query, "", "", "isbn")
	if err != nil {
		return nil, raw, err
	}
	if len(candidates) == 0 {
		return nil, raw, fmt.Errorf("googlebooks: no results for isbn %q", isbn)
	}
	md := candidates[0].Metadata
	return &md, raw, nil
}

// SearchByTitle looks up a book by title and optional author on Google
// Books, running the querynorm.Variants cascade and returning up to
// MaxCandidates ranked Candidates sorted by Confidence descending.
func (p *GoogleBooksProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	variants := querynorm.Variants(title, author)
	if len(variants) == 0 {
		return nil, "", fmt.Errorf("googlebooks: empty title query")
	}

	var (
		all          []Candidate
		firstHitRaw  string
		lastTriedRaw string
		labels       []string
	)

	for _, v := range variants {
		labels = append(labels, v.Label)
		query := buildGoogleBooksTitleQuery(v.Title, v.Author)
		got, raw, err := p.searchOne(ctx, query, title, author, v.Label)
		lastTriedRaw = raw
		if err != nil {
			// 404/parse errors keep the cascade going — we only abort
			// on context cancellation so callers can stop the fan-out.
			if ctx.Err() != nil {
				return nil, raw, ctx.Err()
			}
			continue
		}
		if len(got) == 0 {
			continue
		}
		if firstHitRaw == "" {
			firstHitRaw = raw
		}
		all = append(all, got...)
		// Stop at the first variant that yields hits. Continuing into
		// later variants (especially "no-author") would dilute the
		// candidate set with weaker matches.
		break
	}

	if len(all) == 0 {
		return nil, lastTriedRaw, fmt.Errorf("googlebooks: no results for %q (tried: %s)", title, strings.Join(labels, ", "))
	}

	rankCandidates(all)
	if len(all) > MaxCandidates {
		all = all[:MaxCandidates]
	}
	return all, firstHitRaw, nil
}

// buildGoogleBooksTitleQuery constructs a Google Books `q` value with
// quoted intitle/inauthor terms and double-quote stripping so we can't
// produce malformed queries.
func buildGoogleBooksTitleQuery(title, author string) string {
	q := fmt.Sprintf("intitle:\"%s\"", strings.ReplaceAll(title, "\"", ""))
	if author != "" {
		q += fmt.Sprintf("+inauthor:\"%s\"", strings.ReplaceAll(author, "\"", ""))
	}
	return q
}

// rankCandidates sorts candidates by Confidence desc with stable
// tie-breaking on insertion order. Confidence is set by the
// per-candidate searchOne (single source of truth: P2-1 cleanup) so
// rankCandidates only sorts — re-scoring here would mean two call
// sites compute the same value off the same inputs and drift if
// either evolves. Callers MUST have populated Candidate.Confidence
// before invoking rankCandidates; the function asserts nothing
// because ScoreCandidate is total and producers always run it.
func rankCandidates(cs []Candidate) {
	sort.SliceStable(cs, func(i, j int) bool {
		return cs[i].Confidence > cs[j].Confidence
	})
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

// searchOne performs a Google Books volume search and returns up to
// MaxCandidates Candidates parsed from the response. origTitle/origAuthor
// drive scoring and may differ from the variant title/author when the
// caller is iterating querynorm.Variants. variantLabel is recorded on
// each Candidate.Reason.
func (p *GoogleBooksProvider) searchOne(ctx context.Context, query, origTitle, origAuthor, variantLabel string) ([]Candidate, string, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("maxResults", strconv.Itoa(MaxCandidates))
	if p.apiKey != "" {
		params.Set("key", p.apiKey)
	}

	base := p.baseURL
	if base == "" {
		base = googleBooksBaseURL
	}
	reqURL := fmt.Sprintf("%s?%s", base, params.Encode())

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
		return nil, string(body), nil
	}

	out := make([]Candidate, 0, len(result.Items))
	for _, item := range result.Items {
		md := googleBooksToMetadata(item)
		out = append(out, Candidate{
			Metadata:   md,
			Confidence: ScoreCandidate(origTitle, origAuthor, &md),
			Reason:     variantLabel,
		})
	}
	return out, string(body), nil
}

// googleBooksToMetadata converts a Google Books volume into BookMetadata.
func googleBooksToMetadata(item googleBooksItem) BookMetadata {
	vi := item.VolumeInfo
	md := BookMetadata{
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
	return md
}
