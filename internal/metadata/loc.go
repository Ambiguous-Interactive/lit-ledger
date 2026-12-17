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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

const locBaseURL = "https://www.loc.gov/books/"

// LOCProvider fetches book metadata from the Library of Congress API.
type LOCProvider struct {
	client *http.Client
	// baseURL is overridable in tests.
	baseURL string
}

// NewLOCProvider returns a new Library of Congress metadata provider.
//
// The HTTP client is built via observability.NewProviderClient so every
// outbound span carries `provider="loc"`.
func NewLOCProvider() *LOCProvider {
	return &LOCProvider{
		client: observability.NewProviderClientWithTimeout("loc", nil, 15*time.Second),
	}
}

// Name returns the provider identifier.
func (p *LOCProvider) Name() string {
	return "loc"
}

func (p *LOCProvider) base() string {
	if p.baseURL != "" {
		return p.baseURL
	}
	return locBaseURL
}

// SearchByISBN looks up a book by ISBN on the Library of Congress.
func (p *LOCProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	candidates, raw, err := p.searchOne(ctx, isbn, "", "", "isbn")
	if err != nil {
		return nil, raw, err
	}
	if len(candidates) == 0 {
		return nil, raw, fmt.Errorf("loc: no results for isbn %q", isbn)
	}
	md := candidates[0].Metadata
	return &md, raw, nil
}

// SearchByTitle looks up a book by title and optional author on the
// Library of Congress, running the querynorm.Variants cascade and
// returning up to MaxCandidates ranked Candidates sorted by Confidence
// descending.
func (p *LOCProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	variants := querynorm.Variants(title, author)
	if len(variants) == 0 {
		return nil, "", fmt.Errorf("loc: empty title query")
	}

	var (
		all          []Candidate
		firstHitRaw  string
		lastTriedRaw string
		labels       []string
	)

	for _, v := range variants {
		labels = append(labels, v.Label)
		query := v.Title
		if v.Author != "" {
			query += " " + v.Author
		}
		got, raw, err := p.searchOne(ctx, query, title, author, v.Label)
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
		return nil, lastTriedRaw, fmt.Errorf("loc: no results for %q (tried: %s)", title, strings.Join(labels, ", "))
	}

	rankCandidates(all)
	if len(all) > MaxCandidates {
		all = all[:MaxCandidates]
	}
	return all, firstHitRaw, nil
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

// searchOne performs a single LOC search call and parses up to
// MaxCandidates results into Candidates. origTitle/origAuthor drive
// scoring; variantLabel is recorded on each Candidate.Reason.
func (p *LOCProvider) searchOne(ctx context.Context, query, origTitle, origAuthor, variantLabel string) ([]Candidate, string, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("fo", "json")

	reqURL := fmt.Sprintf("%s?%s", p.base(), params.Encode())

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
		return nil, string(body), nil
	}

	limit := len(result.Results)
	if limit > MaxCandidates {
		limit = MaxCandidates
	}
	out := make([]Candidate, 0, limit)
	for i := 0; i < limit; i++ {
		md := locResultToMetadata(result.Results[i])
		out = append(out, Candidate{
			Metadata:   md,
			Confidence: ScoreCandidate(origTitle, origAuthor, &md),
			Reason:     variantLabel,
		})
	}
	return out, string(body), nil
}

// locResultToMetadata converts an LOC result into BookMetadata.
func locResultToMetadata(r locResult) BookMetadata {
	md := BookMetadata{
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
	return md
}
