package api

import (
	"cmp"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

const (
	opdsUsername        = "lit-ledger"
	opdsTokenPrefix     = "ll_opds_"
	opdsFeedMediaType   = "application/atom+xml;profile=opds-catalog;kind=acquisition"
	opdsSearchMediaType = "application/opensearchdescription+xml"
	opdsSearchMaxBytes  = 1024
	opdsFacetRel        = "http://opds-spec.org/facet"
	opdsRecentSort      = "recent"
	opdsAcquisitionRel  = "http://opds-spec.org/acquisition"
	opdsPageSize        = 50
	opdsFilenameBytes   = 240
	opdsShortTitleBytes = 160
)

type opdsHandler struct {
	repo             *db.OPDSRepository
	uploads          uploadSessionHandler
	publicCatalogURL string
}

type issuedOPDSCredential struct {
	models.OPDSCredential
	Username   string `json:"username"`
	Token      string `json:"token"`
	CatalogURL string `json:"catalogUrl,omitempty"`
}

func (h opdsHandler) IssueCredential(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var request struct {
		LibraryID int64  `json:"libraryId"`
		Label     string `json:"label"`
	}
	if err := c.Bind(&request); err != nil {
		return handleError(c, &services.ValidationError{Message: "a valid OPDS credential request is required"})
	}
	if request.LibraryID <= 0 {
		return handleError(c, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"})
	}
	label := strings.TrimSpace(request.Label)
	if label == "" || utf8.RuneCountInString(label) > 120 || strings.ContainsRune(label, 0) {
		return handleError(c, &services.ValidationError{Field: "label", Message: "must contain 1 to 120 characters"})
	}
	password := opdsTokenPrefix + rand.Text()
	hash, err := models.HashOPDSCredential(password)
	if err != nil {
		return handleError(c, err)
	}
	item := models.OPDSCredential{ID: uuid.NewString(), LibraryID: request.LibraryID, Label: label, CreatedAt: models.Now()}
	if err := h.repo.Issue(c.Request().Context(), item, principal.User.ID, principal.Session.ID, hash); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[issuedOPDSCredential]{Data: issuedOPDSCredential{
		OPDSCredential: item,
		Username:       opdsUsername,
		Token:          password,
		CatalogURL:     h.publicCatalogURL,
	}})
}

func (h opdsHandler) ListCredentials(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	items, total, err := h.repo.ListForUser(c.Request().Context(), principal.User.ID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ListResponse[models.OPDSCredential]{
		Data: items, Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

func (h opdsHandler) RevokeCredential(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseOPDSID(c.QueryParam("credentialId"))
	if err != nil {
		return handleError(c, err)
	}
	if err := h.repo.Revoke(c.Request().Context(), id.String(), principal.User.ID, principal.Session.ID); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func parseOPDSID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 || id == uuid.Nil {
		return uuid.Nil, db.ErrNotFound
	}
	return id, nil
}

func (h opdsHandler) authenticate(c *echo.Context) (db.OPDSAccess, error) {
	c.Response().Header().Set(echo.HeaderCacheControl, epubDownloadCachePolicy)
	user, password, ok := c.Request().BasicAuth()
	if !ok || user != opdsUsername || !strings.HasPrefix(password, opdsTokenPrefix) || len(password) > 128 {
		return db.OPDSAccess{}, services.ErrUnauthenticated
	}
	hash, err := models.HashOPDSCredential(password)
	if err != nil {
		return db.OPDSAccess{}, err
	}
	return h.repo.Authenticate(c.Request().Context(), hash)
}

func handleOPDSAuthError(c *echo.Context, err error) error {
	if errors.Is(err, db.ErrNotFound) {
		err = services.ErrUnauthenticated
	}
	if errors.Is(err, services.ErrUnauthenticated) {
		c.Response().Header().Set("WWW-Authenticate", `Basic realm="Lit Ledger OPDS", charset="UTF-8"`)
	}
	return handleError(c, err)
}

// KOReader reads the facet attributes with the literal opds prefix.
type opdsLink struct {
	Rel         string `xml:"rel,attr"`
	Href        string `xml:"href,attr"`
	Type        string `xml:"type,attr"`
	Title       string `xml:"title,attr,omitempty"`
	FacetGroup  string `xml:"opds:facetGroup,attr,omitempty"`
	ActiveFacet bool   `xml:"opds:activeFacet,attr,omitempty"`
}

type opdsEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Links   []opdsLink `xml:"link"`
}

type opdsFeed struct {
	XMLName   xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	XMLNSOPDS string   `xml:"xmlns:opds,attr"`
	ID        string   `xml:"id"`
	Title     string   `xml:"title"`
	Updated   string   `xml:"updated"`
	Author    struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Links   []opdsLink  `xml:"link"`
	Entries []opdsEntry `xml:"entry"`
}

type opdsSearchDescription struct {
	XMLName     xml.Name      `xml:"http://a9.com/-/spec/opensearch/1.1/ OpenSearchDescription"`
	ShortName   string        `xml:"ShortName"`
	Description string        `xml:"Description"`
	URL         opdsSearchURL `xml:"Url"`
}

type opdsSearchURL struct {
	Type     string `xml:"type,attr"`
	Template string `xml:"template,attr"`
}

// SearchDescription advertises title search to an authenticated reading device.
func (h opdsHandler) SearchDescription(c *echo.Context) error {
	if _, err := h.authenticate(c); err != nil {
		return handleOPDSAuthError(c, err)
	}
	// Only the configured origin may supply an absolute destination for Basic credentials.
	document, err := xml.Marshal(opdsSearchDescription{
		ShortName:   "Lit Ledger",
		Description: "Find published EPUBs by title in your library.",
		URL: opdsSearchURL{
			Type:     opdsFeedMediaType,
			Template: cmp.Or(h.publicCatalogURL, opdsCatalogPath) + "?q={searchTerms}",
		},
	})
	if err != nil {
		return handleError(c, err)
	}
	return opdsXMLResponse(c, opdsSearchMediaType, append([]byte(xml.Header), document...))
}

func opdsPageURL(offset int, titleQuery, sort string) string {
	params := url.Values{}
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	if titleQuery != "" {
		params.Set("q", titleQuery)
	}
	if sort != "" {
		params.Set("sort", sort)
	}
	if len(params) == 0 {
		return opdsCatalogPath
	}
	return opdsCatalogPath + "?" + params.Encode()
}

func opdsEntryTitle(title, assetID string) string {
	// KOReader prepends a localized author label and truncates its filename.
	// Appending for short titles leaves room for that label. Prefixing for
	// longer titles keeps the asset ID before the truncation point.
	if len(title) <= opdsShortTitleBytes {
		return title + " - " + assetID
	}
	return assetID + " - " + title
}

func (h opdsHandler) Catalog(c *echo.Context) error {
	access, err := h.authenticate(c)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	params, err := url.ParseQuery(c.Request().URL.RawQuery)
	if err != nil {
		return handleError(c, &services.ValidationError{Message: "query parameters must be URL-encoded"})
	}
	titleQuery := strings.TrimSpace(params.Get("q"))
	if len(titleQuery) > opdsSearchMaxBytes || !utf8.ValidString(titleQuery) || strings.ContainsRune(titleQuery, 0) {
		return handleError(c, &services.ValidationError{Field: "q", Message: "must be valid UTF-8 text of at most 1024 bytes without null characters"})
	}
	sort := params.Get("sort")
	if sort != "" && sort != opdsRecentSort {
		return handleError(c, &services.ValidationError{Field: "sort", Message: "must be recent or empty"})
	}
	recentlyAdded := sort == opdsRecentSort
	_, offset := parsePagination(c)
	items, err := h.repo.ListEPUBs(c.Request().Context(), access, titleQuery, recentlyAdded, opdsPageSize+1, offset)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	feed := opdsFeed{
		ID:        fmt.Sprintf("urn:lit-ledger:opds:%d", access.LibraryID),
		Title:     access.LibraryName,
		XMLNSOPDS: "http://opds-spec.org/2010/catalog",
		Links: []opdsLink{
			{Rel: "self", Href: opdsPageURL(offset, titleQuery, sort), Type: opdsFeedMediaType},
			{Rel: "start", Href: opdsCatalogPath, Type: opdsFeedMediaType},
			{Rel: "search", Href: opdsSearchPath, Type: opdsSearchMediaType},
			{Rel: opdsFacetRel, Href: opdsPageURL(0, titleQuery, ""), Type: opdsFeedMediaType, Title: "Title", FacetGroup: "Sort", ActiveFacet: !recentlyAdded},
			{Rel: opdsFacetRel, Href: opdsPageURL(0, titleQuery, opdsRecentSort), Type: opdsFeedMediaType, Title: "Recently added", FacetGroup: "Sort", ActiveFacet: recentlyAdded},
		},
	}
	if titleQuery != "" {
		feed.ID += ":search:" + url.PathEscape(titleQuery)
	}
	feed.Author.Name = "Lit Ledger"
	if len(items) > opdsPageSize {
		feed.Links = append(feed.Links, opdsLink{Rel: "next", Href: opdsPageURL(offset+opdsPageSize, titleQuery, sort), Type: opdsFeedMediaType})
		items = items[:opdsPageSize]
	}
	updated := time.Unix(0, 0)
	for _, item := range items {
		if item.PublishedAt.Time.After(updated) {
			updated = item.PublishedAt.Time
		}
		feed.Entries = append(feed.Entries, opdsEntry{
			ID: "urn:uuid:" + item.AssetID, Title: opdsEntryTitle(item.Title, item.AssetID),
			Updated: item.PublishedAt.Time.UTC().Format(time.RFC3339),
			Links:   []opdsLink{{Rel: opdsAcquisitionRel, Href: "/opds/epubs/" + item.AssetID, Type: "application/epub+zip"}},
		})
	}
	feed.Updated = updated.UTC().Format(time.RFC3339)
	document, err := xml.Marshal(feed)
	if err != nil {
		return handleError(c, err)
	}
	return opdsXMLResponse(c, opdsFeedMediaType, append([]byte(xml.Header), document...))
}

func opdsXMLResponse(c *echo.Context, mediaType string, document []byte) error {
	c.Response().Header().Set(echo.HeaderXContentTypeOptions, "nosniff")
	if c.Request().Method == http.MethodHead {
		c.Response().Header().Set(echo.HeaderContentType, mediaType)
		c.Response().Header().Set(echo.HeaderContentLength, strconv.Itoa(len(document)))
		return c.NoContent(http.StatusOK)
	}
	return c.Blob(http.StatusOK, mediaType, document)
}

func opdsEPUBFilename(title string, assetID uuid.UUID) (string, string) {
	suffix := " - " + assetID.String() + ".epub"
	stem := strings.TrimSuffix(sanitizeDownloadFilename(title, "epub"), ".epub")
	if budget := opdsFilenameBytes - len(suffix); len(stem) > budget {
		for !utf8.RuneStart(stem[budget]) {
			budget--
		}
		stem = stem[:budget]
	}
	filename := stem + suffix
	// KOReader raw-name mode reads filename= and URL-decodes its contents.
	// Keep this fallback portable and reserve filename*= for the original spelling.
	fallback := strings.Map(func(r rune) rune {
		if r > '~' || strings.ContainsRune(`<>:|?*%`, r) {
			return '_'
		}
		return r
	}, filename)
	params := map[string]string{"filename": fallback}
	if fallback != filename {
		params["filename*"] = "UTF-8''" + strings.ReplaceAll(url.QueryEscape(filename), "+", "%20")
	}
	return filename, mime.FormatMediaType("attachment", params)
}

func (h opdsHandler) Download(c *echo.Context) error {
	access, err := h.authenticate(c)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	id, err := parseOPDSID(c.Param("id"))
	if err != nil {
		return handleError(c, err)
	}
	file, media, err := h.uploads.service.OpenOPDSEPUB(c.Request().Context(), access, id)
	if err != nil {
		return handleUploadError(c, err)
	}
	return h.uploads.servePublishedEPUB(c, file, media, id, access)
}
