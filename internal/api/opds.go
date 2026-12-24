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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
)

const (
	opdsUsername        = "lit-ledger"
	opdsTokenPrefix     = "ll_opds_"
	opdsFeedMediaType   = "application/atom+xml;profile=opds-catalog;kind=acquisition"
	opdsBrowseMediaType = "application/atom+xml;profile=opds-catalog;kind=navigation"
	opdsSearchMediaType = "application/opensearchdescription+xml"
	opdsSearchMaxBytes  = 1024
	opdsFacetRel        = "http://opds-spec.org/facet"
	opdsRecentSort      = "recent"
	opdsAcquisitionRel  = "http://opds-spec.org/acquisition"
	opdsImageRel        = "http://opds-spec.org/image"
	opdsCoverMediaType  = "image/jpeg"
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
		LibraryID    int64  `json:"libraryId"`
		Label        string `json:"label"`
		ProgressSync bool   `json:"progressSync"`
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
	var koReaderHash string
	if request.ProgressSync {
		koReaderHash, err = koReaderPasswordHash(password)
		if err != nil {
			return handleError(c, err)
		}
	}
	item := models.OPDSCredential{ID: uuid.NewString(), LibraryID: request.LibraryID, Label: label, CreatedAt: models.Now(), ProgressSync: request.ProgressSync}
	if err := h.repo.Issue(c.Request().Context(), item, principal.User.ID, principal.Session.ID, hash, koReaderHash); err != nil {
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
	ID      string           `xml:"id"`
	Title   string           `xml:"title"`
	Authors []opdsAuthorName `xml:"author"`
	Updated string           `xml:"updated"`
	Links   []opdsLink       `xml:"link"`
	Content *opdsTextContent `xml:"content,omitempty"`
}

// opdsAuthorName is one Atom author element; KOReader joins the names.
type opdsAuthorName struct {
	Name string `xml:"name"`
}

type opdsTextContent struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type opdsFeed struct {
	XMLName   xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	XMLNSOPDS string   `xml:"xmlns:opds,attr,omitempty"`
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

func opdsCollectionParam(params url.Values) (int64, error) {
	if !params.Has("collection") {
		return 0, nil
	}
	id, err := strconv.ParseInt(params.Get("collection"), 10, 64)
	if err != nil || id <= 0 {
		return 0, &services.ValidationError{Field: "collection", Message: "must be a positive collection ID"}
	}
	return id, nil
}

func opdsSortParam(params url.Values) (string, error) {
	sort := params.Get("sort")
	if sort != "" && sort != opdsRecentSort {
		return "", &services.ValidationError{Field: "sort", Message: "must be recent or empty"}
	}
	return sort, nil
}

func (h opdsHandler) Browse(c *echo.Context) error {
	access, err := h.authenticate(c)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	_, offset := parsePagination(c)
	collections, err := h.repo.ListCollections(c.Request().Context(), access, opdsPageSize+1, offset)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	pageURL := func(offset int) string {
		if offset == 0 {
			return opdsBrowsePath
		}
		return opdsBrowsePath + "?offset=" + strconv.Itoa(offset)
	}
	id := fmt.Sprintf("urn:lit-ledger:opds:%d:browse", access.LibraryID)
	updated := time.Unix(0, 0)
	feed := opdsFeed{
		ID: id, Title: access.LibraryName,
		Links: []opdsLink{
			{Rel: "self", Href: pageURL(offset), Type: opdsBrowseMediaType},
			{Rel: "start", Href: opdsBrowsePath, Type: opdsBrowseMediaType},
			{Rel: "search", Href: opdsSearchPath, Type: opdsSearchMediaType},
		},
	}
	if len(collections) > opdsPageSize {
		feed.Links = append(feed.Links, opdsLink{Rel: "next", Href: pageURL(offset + opdsPageSize), Type: opdsBrowseMediaType})
		collections = collections[:opdsPageSize]
	}
	if offset == 0 {
		feed.Entries = append(feed.Entries, opdsEntry{
			ID: id + ":all", Title: "All EPUBs", Updated: updated.UTC().Format(time.RFC3339),
			Links:   []opdsLink{{Rel: "subsection", Href: opdsCatalogPath, Type: opdsFeedMediaType}},
			Content: &opdsTextContent{Type: "text", Text: "Browse every published EPUB in this library."},
		})
	}
	for _, collection := range collections {
		if collection.UpdatedAt.Time.After(updated) {
			updated = collection.UpdatedAt.Time
		}
		feed.Entries = append(feed.Entries, opdsEntry{
			ID: id + ":" + strconv.FormatInt(collection.ID, 10), Title: "Collection: " + collection.Name,
			Updated: collection.UpdatedAt.Time.UTC().Format(time.RFC3339),
			Links:   []opdsLink{{Rel: "subsection", Href: opdsPageURL(0, "", "", collection.ID), Type: opdsFeedMediaType}},
			Content: &opdsTextContent{Type: "text", Text: "Browse published EPUBs in this collection."},
		})
	}
	return writeOPDSFeed(c, feed, updated, opdsBrowseMediaType)
}

// SearchDescription advertises title search to an authenticated reading device.
func (h opdsHandler) SearchDescription(c *echo.Context) error {
	if _, err := h.authenticate(c); err != nil {
		return handleOPDSAuthError(c, err)
	}
	params, err := url.ParseQuery(c.Request().URL.RawQuery)
	if err != nil {
		return handleError(c, &services.ValidationError{Message: "query parameters must be URL-encoded"})
	}
	collectionID, err := opdsCollectionParam(params)
	if err != nil {
		return handleError(c, err)
	}
	sort, err := opdsSortParam(params)
	if err != nil {
		return handleError(c, err)
	}
	const searchTerms = "{searchTerms}"
	query := opdsQuery(0, searchTerms, sort, collectionID)
	template := cmp.Or(h.publicCatalogURL, opdsCatalogPath) +
		strings.Replace(query, url.QueryEscape(searchTerms), searchTerms, 1)
	// Only the configured origin may supply an absolute destination for Basic credentials.
	document, err := xml.Marshal(opdsSearchDescription{
		ShortName:   "Lit Ledger",
		Description: "Find published EPUBs by title in your library.",
		URL: opdsSearchURL{
			Type:     opdsFeedMediaType,
			Template: template,
		},
	})
	if err != nil {
		return handleError(c, err)
	}
	return writeOPDSBody(c, opdsSearchMediaType, append([]byte(xml.Header), document...))
}

func opdsPageURL(offset int, titleQuery, sort string, collectionID int64) string {
	return opdsCatalogPath + opdsQuery(offset, titleQuery, sort, collectionID)
}

func opdsQuery(offset int, titleQuery, sort string, collectionID int64) string {
	params := url.Values{}
	if collectionID != 0 {
		params.Set("collection", strconv.FormatInt(collectionID, 10))
	}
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
		return ""
	}
	return "?" + params.Encode()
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

func opdsEntryAuthors(names []string) []opdsAuthorName {
	if len(names) == 0 {
		return nil
	}
	authors := make([]opdsAuthorName, len(names))
	for i, name := range names {
		authors[i] = opdsAuthorName{Name: name}
	}
	return authors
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
	sort, err := opdsSortParam(params)
	if err != nil {
		return handleError(c, err)
	}
	collectionID, err := opdsCollectionParam(params)
	if err != nil {
		return handleError(c, err)
	}
	recentlyAdded := sort == opdsRecentSort
	_, offset := parsePagination(c)
	page, err := h.repo.ListEPUBs(c.Request().Context(), access, db.OPDSAcquisitionFilter{
		CollectionID: collectionID, TitleQuery: titleQuery, RecentlyAdded: recentlyAdded,
	}, opdsPageSize+1, offset)
	if errors.Is(err, db.ErrOPDSCollectionNotFound) {
		return handleError(c, db.ErrNotFound)
	}
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	feed := opdsFeed{
		ID:        fmt.Sprintf("urn:lit-ledger:opds:%d", access.LibraryID),
		Title:     access.LibraryName,
		XMLNSOPDS: "http://opds-spec.org/2010/catalog",
		Links: []opdsLink{
			{Rel: "self", Href: opdsPageURL(offset, titleQuery, sort, collectionID), Type: opdsFeedMediaType},
			{Rel: "start", Href: opdsBrowsePath, Type: opdsBrowseMediaType},
			{Rel: "search", Href: opdsSearchPath + opdsQuery(0, "", sort, collectionID), Type: opdsSearchMediaType},
			{Rel: opdsFacetRel, Href: opdsPageURL(0, titleQuery, "", collectionID), Type: opdsFeedMediaType, Title: "Title", FacetGroup: "Sort", ActiveFacet: !recentlyAdded},
			{Rel: opdsFacetRel, Href: opdsPageURL(0, titleQuery, opdsRecentSort, collectionID), Type: opdsFeedMediaType, Title: "Recently added", FacetGroup: "Sort", ActiveFacet: recentlyAdded},
		},
	}
	if collectionID != 0 {
		feed.ID += ":collection:" + strconv.FormatInt(collectionID, 10)
		feed.Title = page.CollectionName
	}
	if titleQuery != "" {
		feed.ID += ":search:" + url.PathEscape(titleQuery)
	}
	items := page.Entries
	if len(items) > opdsPageSize {
		feed.Links = append(feed.Links, opdsLink{Rel: "next", Href: opdsPageURL(offset+opdsPageSize, titleQuery, sort, collectionID), Type: opdsFeedMediaType})
		items = items[:opdsPageSize]
	}
	updated := time.Unix(0, 0)
	for _, item := range items {
		if item.PublishedAt.Time.After(updated) {
			updated = item.PublishedAt.Time
		}
		copyPath := "/opds/epubs/" + item.AssetID
		links := []opdsLink{{Rel: opdsAcquisitionRel, Href: copyPath, Type: "application/epub+zip"}}
		if item.HasCover {
			links = append(links, opdsLink{Rel: opdsImageRel, Href: copyPath + "/cover", Type: opdsCoverMediaType})
		}
		feed.Entries = append(feed.Entries, opdsEntry{
			ID: "urn:uuid:" + item.AssetID, Title: opdsEntryTitle(item.Title, item.AssetID),
			Authors: opdsEntryAuthors(item.Authors),
			Updated: item.PublishedAt.Time.UTC().Format(time.RFC3339),
			Links:   links,
		})
	}
	return writeOPDSFeed(c, feed, updated, opdsFeedMediaType)
}

func writeOPDSFeed(c *echo.Context, feed opdsFeed, updated time.Time, mediaType string) error {
	feed.Author.Name = "Lit Ledger"
	feed.Updated = updated.UTC().Format(time.RFC3339)
	document, err := xml.Marshal(feed)
	if err != nil {
		return handleError(c, err)
	}
	return writeOPDSBody(c, mediaType, append([]byte(xml.Header), document...))
}

func writeOPDSBody(c *echo.Context, mediaType string, body []byte) error {
	header := c.Response().Header()
	header.Set(echo.HeaderXContentTypeOptions, "nosniff")
	header.Set(echo.HeaderContentLength, strconv.Itoa(len(body)))
	if c.Request().Method == http.MethodHead {
		header.Set(echo.HeaderContentType, mediaType)
		return c.NoContent(http.StatusOK)
	}
	return c.Blob(http.StatusOK, mediaType, body)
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
	if c.Request().Method == http.MethodGet && !media.KOReaderIndexed {
		ctx := c.Request().Context()
		document, err := services.VerifiedKOReaderDocument(ctx, file, media)
		if err != nil {
			_ = file.Close()
			c.Logger().WarnContext(ctx, "verifying acquired EPUB for KOReader", "assetID", id.String(), "error", err)
			return handleUploadError(c, err)
		}
		if err := h.repo.RegisterKOReaderDocument(ctx, access, id.String(), media.SHA256, document); err != nil {
			c.Logger().WarnContext(ctx, "indexing acquired EPUB for KOReader", "assetID", id.String(), "error", err)
		}
	}
	return h.uploads.servePublishedEPUB(c, file, media, id, access)
}

func (h opdsHandler) Cover(c *echo.Context) error {
	access, err := h.authenticate(c)
	if err != nil {
		return handleOPDSAuthError(c, err)
	}
	id, err := parseOPDSID(c.Param("id"))
	if err != nil {
		return handleError(c, err)
	}
	body, err := h.uploads.service.ReadOPDSEPUBCover(c.Request().Context(), access, id)
	if err != nil {
		return handleUploadError(c, err)
	}
	return writeOPDSBody(c, opdsCoverMediaType, body)
}
