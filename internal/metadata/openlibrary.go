package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

const (
	openLibraryUserAgent = "lit-ledger/1.0 (https://github.com/Ambiguous-Interactive/lit-ledger)"
	openLibraryBaseURL   = "https://openlibrary.org"
	openLibraryCoverURL  = "https://covers.openlibrary.org/b/isbn/%s-L.jpg"
)

var openLibraryEditionKeyPattern = regexp.MustCompile(`^/books/OL[0-9]+M$`)

// OpenLibraryProvider fetches book metadata from the OpenLibrary API.
type OpenLibraryProvider struct {
	client  *http.Client
	limiter <-chan time.Time
	stopper func()
	// baseURL is overridable in tests; production callers leave it empty
	// to fall back to openLibraryBaseURL.
	baseURL string
}

// OpenLibraryOption configures an OpenLibraryProvider at construction.
// Options are pure functional knobs — each one mutates fields on the
// provider, never side-effects (no goroutines spawned, no I/O). Tests
// use WithLimiter to inject a deterministic ticker so they can assert
// the rate-limit contract without sleeping for a real second.
type OpenLibraryOption func(*OpenLibraryProvider)

// WithLimiter overrides the default 1 rps rate-limiter with the
// supplied channel. The channel's send cadence is the rate ceiling —
// every doRequest call blocks on `<-limiter` before issuing the HTTP
// request. Production callers should leave this unset; tests pass a
// fast ticker so they can measure the gap between requests.
//
// Contract: the OpenLibrary public API is rate-limited per its terms
// of service to ~1 rps; NewOpenLibraryProvider with no options honors
// that. A caller that overrides the limiter takes responsibility for
// honoring the upstream's ToS.
func WithLimiter(limiter <-chan time.Time) OpenLibraryOption {
	return func(p *OpenLibraryProvider) {
		// If a ticker was already set up by NewOpenLibraryProvider,
		// stop it so we don't leak a goroutine driving an unused
		// ticker.
		if p.stopper != nil {
			p.stopper()
		}
		p.limiter = limiter
		p.stopper = nil
	}
}

// NewOpenLibraryProvider returns a new OpenLibraryProvider. By default
// requests are rate-limited at 1 request/second per OpenLibrary's
// public-API terms; pass WithLimiter to override (tests use this to
// inject a deterministic ticker). Always Close the provider when
// done so the default ticker goroutine is released.
func NewOpenLibraryProvider(opts ...OpenLibraryOption) *OpenLibraryProvider {
	t := time.NewTicker(1 * time.Second)
	p := &OpenLibraryProvider{
		// The HTTP client is built via observability.NewProviderClient so
		// every outbound span carries `provider="open_library"`.
		client:  observability.NewProviderClientWithTimeout("open_library", nil, 10*time.Second),
		limiter: t.C,
		stopper: t.Stop,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name returns the provider identifier.
func (p *OpenLibraryProvider) Name() string {
	return "openlibrary"
}

// Close releases resources held by the provider.
func (p *OpenLibraryProvider) Close() {
	if p.stopper != nil {
		p.stopper()
	}
}

func (p *OpenLibraryProvider) base() string {
	if p.baseURL != "" {
		return p.baseURL
	}
	return openLibraryBaseURL
}

// SearchByISBN looks up a book by ISBN on OpenLibrary.
func (p *OpenLibraryProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	reqURL := fmt.Sprintf("%s/isbn/%s.json", p.base(), url.PathEscape(isbn))
	body, err := p.doRequest(ctx, reqURL)
	if err != nil {
		return nil, "", fmt.Errorf("openlibrary isbn lookup: %w", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, "", fmt.Errorf("openlibrary parsing response: %w", err)
	}
	if len(raw) == 0 {
		return nil, string(body), fmt.Errorf("openlibrary isbn lookup returned an empty edition")
	}

	md := &BookMetadata{}
	md.Title = jsonString(raw, "title")
	md.Publishers = jsonStringArray(raw, "publishers")
	md.PublicationDate = jsonString(raw, "publish_date")
	md.PageCount = jsonInt(raw, "number_of_pages")
	md.OpenLibraryID = jsonString(raw, "key")
	md.ISBN10, md.ISBN13 = openLibraryLookupISBNs(raw, isbn, md.OpenLibraryID)
	if md.ISBN10 != "" || md.ISBN13 != "" {
		md.CoverURL = fmt.Sprintf(openLibraryCoverURL, isbn)
	}

	md.Description = extractDescription(raw)
	md.Categories = jsonStringArray(raw, "subjects")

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

func isOpenLibraryWork(md BookMetadata) bool {
	return strings.HasPrefix(md.OpenLibraryID, "/works/")
}

func openLibraryLookupISBNs(raw map[string]json.RawMessage, requestedISBN, editionKey string) (string, string) {
	requested10, requested13 := normalizeISBN(requestedISBN)
	isbn10, isbn13 := requested10, requested13
	seen, matched := false, false
	for _, rawISBN := range append(jsonStringArray(raw, "isbn_10"), jsonStringArray(raw, "isbn_13")...) {
		candidate10, candidate13 := normalizeISBN(rawISBN)
		seen = seen || candidate10 != "" || candidate13 != ""
		if !matchingISBNs(isbn10, isbn13, candidate10, candidate13) {
			continue
		}
		matched = true
		if candidate10 != "" {
			isbn10 = candidate10
		}
		if candidate13 != "" {
			isbn13 = candidate13
		}
	}
	// An edition key confirms the lookup route resolved when the body omits ISBNs.
	if !matched && (seen || !openLibraryEditionKeyPattern.MatchString(editionKey)) {
		return "", ""
	}
	return isbn10, isbn13
}

// SearchByTitle looks up a book by title and optional author on
// OpenLibrary, running the querynorm.Variants cascade and returning up
// to MaxCandidates ranked Candidates sorted by Confidence descending.
func (p *OpenLibraryProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	variants := querynorm.Variants(title, author)
	if len(variants) == 0 {
		return nil, "", fmt.Errorf("openlibrary: empty title query")
	}

	var (
		all          []Candidate
		firstHitRaw  string
		lastTriedRaw string
		labels       []string
	)

	for _, v := range variants {
		labels = append(labels, v.Label)
		got, raw, err := p.searchOne(ctx, v.Title, v.Author, title, author, v.Label)
		lastTriedRaw = raw
		if err != nil {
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
		// Stop at the first variant that yields hits — see
		// googlebooks.SearchByTitle for the rationale.
		break
	}

	if len(all) == 0 {
		return nil, lastTriedRaw, fmt.Errorf("openlibrary: no results for %q (tried: %s)", title, strings.Join(labels, ", "))
	}

	rankCandidates(all)
	if len(all) > MaxCandidates {
		all = all[:MaxCandidates]
	}
	return all, firstHitRaw, nil
}

// searchOne performs a single OpenLibrary /search.json call and parses
// up to MaxCandidates docs into Candidates. origTitle/origAuthor drive
// scoring; variantLabel is recorded on each Candidate.Reason.
func (p *OpenLibraryProvider) searchOne(ctx context.Context, title, author, origTitle, origAuthor, variantLabel string) ([]Candidate, string, error) {
	params := url.Values{}
	params.Set("title", title)
	if author != "" {
		params.Set("author", author)
	}
	params.Set("limit", strconv.Itoa(MaxCandidates))

	reqURL := fmt.Sprintf("%s/search.json?%s", p.base(), params.Encode())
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
		return nil, string(body), nil
	}

	out := make([]Candidate, 0, len(result.Docs))
	for _, docRaw := range result.Docs {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(docRaw, &doc); err != nil {
			continue
		}
		md := openLibraryDocToMetadata(doc)
		out = append(out, Candidate{
			Metadata:   md,
			Confidence: ScoreCandidate(origTitle, origAuthor, &md),
			Reason:     variantLabel,
		})
	}
	return out, string(body), nil
}

// openLibraryDocToMetadata converts a /search.json doc map into BookMetadata.
func openLibraryDocToMetadata(doc map[string]json.RawMessage) BookMetadata {
	md := BookMetadata{}
	md.Title = jsonString(doc, "title")
	md.Authors = jsonStringArray(doc, "author_name")
	md.Publishers = jsonStringArray(doc, "publisher")

	if yearRaw, ok := doc["first_publish_year"]; ok {
		var year int
		if err := json.Unmarshal(yearRaw, &year); err == nil && year > 0 {
			md.PublicationDate = strconv.Itoa(year)
		}
	}

	md.PageCount = jsonInt(doc, "number_of_pages_median")
	md.Categories = jsonStringArray(doc, "subject")

	isbns := jsonStringArray(doc, "isbn")
	for _, isbnVal := range isbns {
		if len(isbnVal) == 10 && md.ISBN10 == "" {
			md.ISBN10 = isbnVal
		} else if len(isbnVal) == 13 && md.ISBN13 == "" {
			md.ISBN13 = isbnVal
		}
	}

	if coverRaw, ok := doc["cover_i"]; ok {
		var coverID int
		if err := json.Unmarshal(coverRaw, &coverID); err == nil && coverID > 0 {
			md.CoverURL = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-L.jpg", coverID)
		}
	}

	if key := jsonString(doc, "key"); key != "" {
		md.OpenLibraryID = key
	}
	return md
}

// fetchWork retrieves description and subjects from an OpenLibrary work endpoint.
func (p *OpenLibraryProvider) fetchWork(ctx context.Context, workKey string) (*BookMetadata, error) {
	reqURL := fmt.Sprintf("%s%s.json", p.base(), workKey)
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
	if p.limiter != nil {
		select {
		case <-p.limiter:
		case <-ctx.Done():
			return nil, fmt.Errorf("context cancelled while rate limiting: %w", ctx.Err())
		}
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

	var desc string
	if err := json.Unmarshal(descRaw, &desc); err == nil {
		return desc
	}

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
