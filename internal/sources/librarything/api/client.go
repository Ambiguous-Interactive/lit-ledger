// Package api is a thin HTTP client for the LibraryThing public endpoints
// lit-ledger consumes.
//
// Why the narrow surface: LibraryThing's JSON API is licensed for
// browser-use only and is explicitly NOT intended for programmatic data
// export, so we deliberately do not page through a user's library via
// REST. Instead the connector uses:
//
//   - Test:  librarything.ck.getauthor with a known author key
//     ("lewis,c_s"). A 200-parseable JSON response is sufficient to
//     confirm the configured API key works.
//   - Sync:  the per-user RSS feed at /rss/books/<username>, which
//     surfaces the user's most recently catalogued books and is
//     safe to poll on an incremental-sync cadence.
//
// A future enrichment path may hit librarything.ck.getwork to fill in
// cover art / pubdate gaps on existing books; that method is out of scope
// for Wave 5.
//
// Credential hygiene: the API key is applied as a query arg on REST
// calls and never written to logs or error messages. Errors reference
// the HTTP status / URL path / underlying cause, never the key.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// Version is embedded in the User-Agent on every outbound request so
// LibraryThing operators can track the integration's traffic share. Bumped
// manually when the connector makes a user-visible behaviour change.
const Version = "0.1"

// DefaultTimeout is the request-level timeout for the client's default
// HTTP transport. Callers that need a different timeout / round-tripper
// pass a fully-configured http.Client via WithHTTPClient.
const DefaultTimeout = 10 * time.Second

// DefaultRestBase is the production LibraryThing REST base URL. The trailing
// slash is intentional (avoids a double // when the method arg is appended).
const DefaultRestBase = "https://www.librarything.com/services/rest/1.1"

// DefaultRssBase is the production RSS host. RSS feeds live at
// /rss/books/<username> under this origin.
const DefaultRssBase = "https://www.librarything.com"

var (
	// ErrRateLimited is returned when the upstream reports HTTP 429 or 503.
	// Callers SHOULD back off and retry the sync rather than treat the run
	// as a hard failure.
	ErrRateLimited = errors.New("librarything: rate limited (HTTP 429/503)")
	// ErrUnauthorized is returned for HTTP 401/403 responses. The most
	// common cause is a typo'd or revoked developer API key.
	ErrUnauthorized = errors.New("librarything: unauthorized (HTTP 401/403)")
)

// Client is a small, cancellable LibraryThing HTTP client.
type Client struct {
	httpClient *http.Client
	apiKey     string
	userAgent  string
	restBase   string
	rssBase    string
}

// ClientOption configures a Client at construction.
type ClientOption func(*Client)

// WithHTTPClient overrides the default http.Client. Tests use this to
// point at an httptest.Server; production callers use it to install a
// shared transport with observability middleware.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithRestBase overrides the REST base URL. Primarily used by tests.
func WithRestBase(u string) ClientOption {
	return func(c *Client) {
		if u != "" {
			c.restBase = u
		}
	}
}

// WithRssBase overrides the RSS base URL. Primarily used by tests.
func WithRssBase(u string) ClientOption {
	return func(c *Client) {
		if u != "" {
			c.rssBase = u
		}
	}
}

// WithUserAgent overrides the User-Agent applied to outbound requests.
func WithUserAgent(ua string) ClientOption {
	return func(c *Client) {
		if ua != "" {
			c.userAgent = ua
		}
	}
}

// NewClient returns a Client bound to the given developer API key. An
// empty apiKey is accepted (the caller is responsible for gating any
// method that actually needs it) so a placeholder client can be handed to
// the connector during startup before user credentials are known.
func NewClient(apiKey string, opts ...ClientOption) *Client {
	c := &Client{
		// Outbound LibraryThing traffic is provider-tagged so the
		// resulting OTel spans carry `provider="library_thing"` and the
		// dashboard's per-provider drill-down picks them up alongside
		// the other source connectors. Locked in by
		// scripts/lint-provider-tagged-clients.sh.
		httpClient: observability.NewProviderClientWithTimeout("library_thing", nil, DefaultTimeout),
		apiKey:     apiKey,
		userAgent:  fmt.Sprintf("lit-ledger/%s (+https://github.com/Ambiguous-Interactive/lit-ledger)", Version),
		restBase:   DefaultRestBase,
		rssBase:    DefaultRssBase,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// AuthorResponse models the minimum fields the Test call cares about from
// ck.getauthor. LibraryThing's schema is sprawling; we unmarshal into a
// generic map so a field rename upstream does not break Test.
//
// Raw holds the decoded JSON so callers can pick out whichever fields they
// need. Today only a successful parse is used as the smoke test. The field
// is populated via a single Unmarshal directly into Raw (no wrapping Marshal
// round-trip) so the `json:"-"` tag that used to live here would have been
// misleading; it has been removed.
type AuthorResponse struct {
	Raw map[string]any
}

// GetAuthor calls librarything.ck.getauthor with the given author key
// (LibraryThing's "last,first_initials" format, e.g. "lewis,c_s"). A
// successful decode returns a non-nil AuthorResponse; network / HTTP /
// parse failures return the appropriate typed error.
func (c *Client) GetAuthor(ctx context.Context, authorKey string) (*AuthorResponse, error) {
	if authorKey == "" {
		return nil, errors.New("librarything: GetAuthor: author key required")
	}
	body, err := c.doJSON(ctx, "librarything.ck.getauthor", map[string]string{"name": authorKey})
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("librarything: decoding ck.getauthor response: %w", err)
	}
	return &AuthorResponse{Raw: raw}, nil
}

// doJSON issues a GET request to the REST endpoint with the given method
// and arguments, applying the API key as a query parameter, and returns
// the response body on 2xx. The API key is NEVER included in any
// returned error message.
func (c *Client) doJSON(ctx context.Context, method string, args map[string]string) ([]byte, error) {
	q := url.Values{}
	q.Set("method", method)
	q.Set("apikey", c.apiKey)
	q.Set("format", "json")
	for k, v := range args {
		q.Set(k, v)
	}

	// Manually assemble so we can control the query ordering deterministically
	// and avoid the url.URL.String() quirk of emitting "?" on empty queries.
	endpoint := c.restBase + "/?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("librarything: building %s request: %w", method, err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// Go's *http.Client.Do wraps transport failures in a *url.Error whose
		// Error() string is "Get \"<URL>\": <cause>". Because <URL> carries
		// ?apikey=<secret>, letting the raw error flow out would leak the key
		// into structured logs and the /api/source-configs/{id}/test response
		// body. sanitizeTransportError strips the URL while preserving the
		// underlying cause for errors.Is/As.
		return nil, fmt.Errorf("librarything: calling %s: %w", method, sanitizeTransportError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode == http.StatusServiceUnavailable:
		return nil, ErrRateLimited
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, fmt.Errorf("librarything: %s returned HTTP %d", method, resp.StatusCode)
	}

	if ct := resp.Header.Get("Content-Type"); ct != "" && isHTMLContentType(ct) {
		// Upstream HTML error pages ("we're down for maintenance") are a
		// known LibraryThing failure mode. Surface a sanitized error
		// rather than handing an HTML document to the JSON decoder —
		// which would emit a misleading "invalid character '<'" that
		// could lead operators to chase a client-side bug.
		return nil, fmt.Errorf("librarything: %s returned unexpected content-type", method)
	}

	// Bound body reads so a rogue response cannot exhaust memory. We use a
	// LimitReader set to one byte past the cap so we can detect truncation
	// explicitly rather than letting JSON/XML parsers surface a misleading
	// "unexpected EOF".
	body, truncated, err := readLimited(resp.Body, responseBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("librarything: reading %s body: %w", method, err)
	}
	if truncated {
		return nil, fmt.Errorf("librarything: %s response exceeded %d MiB limit", method, responseBodyLimit/(1024*1024))
	}
	return body, nil
}

// responseBodyLimit caps any single REST/RSS response. LibraryThing's
// feeds/responses are well under this in practice; the limit exists to
// keep a runaway upstream from exhausting memory.
const responseBodyLimit = 10 * 1024 * 1024

// sanitizeTransportError strips any *url.Error's URL (which may carry the
// apikey query arg) and returns a wrapped error preserving the underlying
// cause for errors.Is/As but removing the sensitive URL string.
//
// *url.Errors can nest (http.Client wraps a Transport-returned url.Error
// in its own url.Error). We unwrap recursively until we reach a
// non-url.Error cause, then reattach the outermost Op so callers see a
// meaningful action name without the URL component.
func sanitizeTransportError(err error) error {
	if err == nil {
		return nil
	}
	outer := err
	var outerOp string
	cause := err
	for {
		var ue *url.Error
		if !errors.As(cause, &ue) {
			break
		}
		if outerOp == "" && ue.Op != "" {
			outerOp = ue.Op
		}
		cause = ue.Err
	}
	if cause == nil {
		// Degenerate case — preserve the original error if we somehow
		// unwrapped to nil (shouldn't happen in practice but keep the
		// contract safe).
		return outer
	}
	if outerOp == "" {
		outerOp = "request"
	}
	return fmt.Errorf("%s: %w", outerOp, cause)
}

// isHTMLContentType reports whether the Content-Type header declares an
// HTML body. We only reject explicit HTML (LibraryThing's canonical "we
// are down" error page shape); text/plain and text/json variants that
// some proxies emit on a JSON body are tolerated and fall through to
// json.Unmarshal for the normal decode-error path.
func isHTMLContentType(ct string) bool {
	lower := strings.ToLower(ct)
	return strings.HasPrefix(lower, "text/html") || strings.HasPrefix(lower, "application/xhtml")
}

// readLimited reads up to limit bytes from r and reports whether the source
// had more bytes than the limit (truncation). Using limit+1 as the read
// cap lets us observe the "one extra byte available" signal without paying
// to buffer the entire oversized body.
func readLimited(r io.Reader, limit int64) ([]byte, bool, error) {
	buf, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(buf)) > limit {
		return buf[:limit], true, nil
	}
	return buf, false, nil
}

// RSSItem is the subset of a <item> entry the RSS ingest path consumes.
// LibraryThing's feeds embed extra elements (xmlns:lt, dc:creator,
// enclosure, …) that we deliberately ignore here.
type RSSItem struct {
	Title       string
	Link        string
	Description string
	Author      string
	ISBN        string
	PubDate     string
}

// rssFeed models the wire format just enough to extract the channel's items.
type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title string      `xml:"title"`
	Items []rssItemWX `xml:"item"`
}

// rssItemWX captures the fields present on LibraryThing RSS feeds. ISBN
// ships either as a bespoke <lt:isbn> element (preferred) or occasionally
// embedded in <description> / <guid>; we only read explicit elements and
// let ISBN-less items flow through with an empty string.
type rssItemWX struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Author      string `xml:"author"`
	// Creator is the dc:creator shape some feeds use instead of author.
	Creator string `xml:"creator"`
	// ISBN is LibraryThing's namespaced element. encoding/xml matches on
	// local name by default, which is the behaviour we want here.
	ISBN    string `xml:"isbn"`
	PubDate string `xml:"pubDate"`
	GUID    string `xml:"guid"`
}

// FetchUserRSS retrieves and parses the RSS feed for the given LibraryThing
// username. Returns a slice of RSSItem (possibly empty if the user has no
// catalogued books). Network / HTTP / parse failures return the
// appropriate typed error; rate-limiting responses map to ErrRateLimited.
func (c *Client) FetchUserRSS(ctx context.Context, username string) ([]RSSItem, error) {
	if username == "" {
		return nil, errors.New("librarything: FetchUserRSS: username required")
	}
	path := "/rss/books/" + url.PathEscape(username)
	body, err := c.doRSS(ctx, path)
	if err != nil {
		return nil, err
	}

	var feed rssFeed
	// Tolerate non-strict XML: LibraryThing occasionally emits HTML entity
	// references (&nbsp;) that xml.Decoder's default strict mode rejects.
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	if err := dec.Decode(&feed); err != nil {
		return nil, fmt.Errorf("librarything: parsing RSS feed: %w", err)
	}

	items := feed.Channel.Items
	out := make([]RSSItem, 0, len(items))
	for _, it := range items {
		author := it.Author
		if author == "" {
			author = it.Creator
		}
		out = append(out, RSSItem{
			Title:       it.Title,
			Link:        it.Link,
			Description: it.Description,
			Author:      author,
			ISBN:        it.ISBN,
			PubDate:     it.PubDate,
		})
	}
	return out, nil
}

// doRSS fetches path under the RSS base URL. The API key is NOT attached
// — public RSS feeds do not require authentication — but the User-Agent
// is still applied.
func (c *Client) doRSS(ctx context.Context, path string) ([]byte, error) {
	endpoint := c.rssBase + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("librarything: building RSS request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// The RSS endpoint does not carry the apikey query arg, but we still
		// run transport errors through sanitizeTransportError so callers see
		// a uniform error shape (and so a future RSS endpoint that does
		// require authentication cannot silently regress the invariant).
		return nil, fmt.Errorf("librarything: fetching RSS: %w", sanitizeTransportError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode == http.StatusServiceUnavailable:
		return nil, ErrRateLimited
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("librarything: RSS feed not found (HTTP 404)")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, fmt.Errorf("librarything: RSS returned HTTP %d", resp.StatusCode)
	}

	body, truncated, err := readLimited(resp.Body, responseBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("librarything: reading RSS body: %w", err)
	}
	if truncated {
		return nil, fmt.Errorf("librarything: RSS response exceeded %d MiB limit", responseBodyLimit/(1024*1024))
	}
	return body, nil
}
