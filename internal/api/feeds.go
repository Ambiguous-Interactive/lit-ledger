package api

import (
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// Atom feed XML types

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	XMLNS   string      `xml:"xmlns,attr"`
	Title   string      `xml:"title"`
	Link    atomLink    `xml:"link"`
	Updated string      `xml:"updated"`
	ID      string      `xml:"id"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

type atomEntry struct {
	Title   string   `xml:"title"`
	Link    atomLink `xml:"link"`
	ID      string   `xml:"id"`
	Updated string   `xml:"updated"`
	Summary string   `xml:"summary,omitempty"`
}

// FeedHandler handles Atom feed generation.
type FeedHandler struct {
	bookSvc           *services.BookService
	trustProxyHeaders bool
}

// NewFeedHandler returns a FeedHandler.
func NewFeedHandler(trustProxyHeaders bool) *FeedHandler {
	return &FeedHandler{trustProxyHeaders: trustProxyHeaders}
}

// WithBookService wires principal-aware catalog filtering for feed entries.
func (h *FeedHandler) WithBookService(bookSvc *services.BookService) *FeedHandler {
	h.bookSvc = bookSvc
	return h
}

// RecentBooks returns an Atom feed of recently added books.
func (h *FeedHandler) RecentBooks(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if h.bookSvc == nil {
		return handleError(c, services.ErrForbidden)
	}
	books, _, err := h.bookSvc.ListForPrincipal(c.Request().Context(), principal, 50, 0, db.BookFilter{Sort: "-created"})
	if err != nil {
		return handleError(c, err)
	}

	if books == nil {
		books = []models.Book{}
	}

	updated := time.Now().UTC().Format(time.RFC3339)
	if len(books) > 0 {
		updated = books[0].CreatedAt.Time.Format(time.RFC3339)
	}

	baseURL := requestBaseURLWithTrust(c, h.trustProxyHeaders)

	feed := atomFeed{
		XMLNS:   "http://www.w3.org/2005/Atom",
		Title:   "Lit Ledger - Recent Books",
		Link:    atomLink{Href: baseURL + "/api/feeds/recent.xml", Rel: "self", Type: "application/atom+xml"},
		Updated: updated,
		ID:      "urn:lit-ledger:feeds:recent",
	}

	for _, book := range books {
		bookIDStr := strconv.FormatInt(book.ID, 10)
		entry := atomEntry{
			Title:   book.Title,
			Link:    atomLink{Href: fmt.Sprintf("%s/books/%s", baseURL, bookIDStr)},
			ID:      "urn:lit-ledger:book:" + bookIDStr,
			Updated: book.CreatedAt.Time.Format(time.RFC3339),
			Summary: book.Description,
		}
		feed.Entries = append(feed.Entries, entry)
	}

	output, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		return handleError(c, err)
	}

	xmlHeader := []byte(xml.Header)
	result := append(xmlHeader, output...)

	return c.Blob(http.StatusOK, "application/atom+xml; charset=utf-8", result)
}

func requestBaseURL(c *echo.Context) string {
	return requestBaseURLWithTrust(c, false)
}

func requestBaseURLWithTrust(c *echo.Context, trustProxyHeaders bool) string {
	request := c.Request()

	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	}

	host := strings.TrimSpace(request.Host)
	rawForwardedProto := request.Header.Get("X-Forwarded-Proto")
	if len(rawForwardedProto) > maxForwardedHeaderBytes {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"feed request had oversized X-Forwarded-Proto header length=%d limit=%d; ignoring value",
			len(rawForwardedProto),
			maxForwardedHeaderBytes,
		))
		rawForwardedProto = ""
	}

	rawForwardedHost := request.Header.Get("X-Forwarded-Host")
	if len(rawForwardedHost) > maxForwardedHeaderBytes {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"feed request had oversized X-Forwarded-Host header length=%d limit=%d; ignoring value",
			len(rawForwardedHost),
			maxForwardedHeaderBytes,
		))
		rawForwardedHost = ""
	}

	forwardedProto := firstHeaderValue(rawForwardedProto)
	forwardedHost := firstHeaderValue(rawForwardedHost)

	if trustProxyHeaders {
		if forwardedProto != "" {
			normalizedProto := strings.ToLower(forwardedProto)
			if normalizedProto == "http" || normalizedProto == "https" {
				scheme = normalizedProto
			} else {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("feed request had unsupported X-Forwarded-Proto value %q; keeping detected scheme %q", forwardedProto, scheme))
			}
		}

		if forwardedHost != "" {
			if isValidForwardedHost(forwardedHost) {
				host = forwardedHost
			} else {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("feed request had invalid X-Forwarded-Host value %q; keeping request host %q", forwardedHost, host))
			}
		}
	} else if forwardedProto != "" || forwardedHost != "" {
		c.Logger().Debug("feed request included forwarded headers, but TRUST_PROXY_HEADERS is disabled; ignoring forwarded values")
	}

	if host == "" {
		c.Logger().Warn("feed request missing host header; defaulting absolute links to localhost")
		host = "localhost"
	}

	return fmt.Sprintf("%s://%s", scheme, host)
}

func firstHeaderValue(value string) string {
	first := value
	if comma := strings.IndexByte(first, ','); comma >= 0 {
		first = first[:comma]
	}
	return strings.TrimSpace(first)
}

func isValidForwardedHost(host string) bool {
	if host == "" {
		return false
	}

	if strings.Contains(host, "%") {
		return false
	}

	if strings.ContainsAny(host, " /\\\t\r\n@?#") {
		return false
	}

	parsed, err := url.Parse("http://" + host)
	if err != nil {
		return false
	}
	if parsed.User != nil {
		return false
	}

	if parsed.Host != host {
		return false
	}

	hostname := parsed.Hostname()
	if hostname == "" {
		return false
	}
	if !isValidForwardedHostname(hostname) {
		return false
	}

	if port := parsed.Port(); port != "" {
		portNum, err := strconv.Atoi(port)
		if err != nil || portNum < 1 || portNum > 65535 {
			return false
		}
	}

	return true
}

func isValidForwardedHostname(hostname string) bool {
	if ip := net.ParseIP(hostname); ip != nil {
		return true
	}

	if strings.HasSuffix(hostname, ".") {
		return false
	}
	if len(hostname) > 253 {
		return false
	}

	labels := strings.Split(hostname, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for _, ch := range label {
			isUpper := ch >= 'A' && ch <= 'Z'
			isLower := ch >= 'a' && ch <= 'z'
			isDigit := ch >= '0' && ch <= '9'
			if isUpper || isLower || isDigit || ch == '-' {
				continue
			}
			return false
		}
	}

	return true
}
