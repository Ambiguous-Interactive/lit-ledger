package services

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
	"github.com/wallstop/lit-ledger/internal/sources"
	ltapi "github.com/wallstop/lit-ledger/internal/sources/librarything/api"
)

// calibreNormalizePubDate is an alias for calibre.NormalizePubDate so the
// import service does not need to know about the calibre package beyond this
// shared date parser. LibraryThing TSV exports mostly use the same ISO
// shapes Calibre does (YYYY-MM-DD, YYYY-MM-DDTHH:MM:SS+00:00), so reusing
// one parser keeps behaviour consistent across both ingest paths.
func calibreNormalizePubDate(s string) string { return calibre.NormalizePubDate(s) }

// firstNonEmpty returns the first whitespace-trimmed non-empty string from
// its arguments, or "" if none are populated. Used by the LibraryThing
// importer to walk alternative column names (LT has exported under several
// schema variants across its history — e.g. "Publication date" vs "Date"
// vs "Publication") without repeating the if-ladder at every call site.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// libraryThingNumericTagRe matches a purely-digits tag of 6 or more digits.
// LibraryThing's "BCID" / "Work ID" values are 6+ digit integers and have
// historically leaked into the tag column in some export profiles; we reject
// them here to keep the user's tag taxonomy clean. Tags like "1984" (4
// digits, a legitimate genre/year marker) still pass through.
var libraryThingNumericTagRe = regexp.MustCompile(`^[0-9]{6,}$`)

// libraryThingSeriesRe captures the shapes LibraryThing uses in the Series
// column. Each alternative yields (name, position):
//
//	"Foundation (#2)" / "Foundation (2)"   — paren-wrapped, optional #
//	"Foundation, 2"                        — comma separator
//	"Foundation #2"                        — bare hash (no paren/comma)
//	"Foundation Book 2" / "Volume 2"       — case-insensitive word label
//
// All forms accept a decimal position (e.g. 1.5 for prequels / in-betweens).
// If no alternative matches, the caller uses the whole trimmed string as
// the series name with no position.
var libraryThingSeriesRe = regexp.MustCompile(
	`^(?i)(.*?)(?:\s*[\(,]\s*#?\s*|\s+#|\s+(?:book|volume|vol\.?)\s+)([0-9]+(?:\.[0-9]+)?)\s*\)?$`,
)

// libraryThingYearPrefixRe matches any string whose first four characters
// form a year-shaped number. Used to gate the raw-publication-string
// fallback so a LibraryThing "Publication" cell populated with a publisher
// name (e.g. "HarperCollins") cannot be written to books.publication_date
// when both "Publication date" and "Date" are empty.
var libraryThingYearPrefixRe = regexp.MustCompile(`^\d{4}`)

// libraryThingRatingRe constrains the accepted rating shape to bare decimal
// digits with an optional single decimal-point fraction. This deliberately
// rejects leading signs ("+3", "-1"), exponents ("3e0"), trailing dots
// ("3."), leading dots (".5"), and strconv.ParseFloat's accepted literals
// for "NaN" / "+Inf" / "-Inf" — all of which would otherwise pass
// ParseFloat's contract but produce a rating cell we do not want to persist.
var libraryThingRatingRe = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

// parseLibraryThingRating parses a LibraryThing rating cell into a 0.0–5.0
// score. LibraryThing exports ratings as either a decimal ("4.5") or an
// integer ("4"). Out-of-range, non-finite, or unparseable values return
// nil so the resulting book row keeps rating NULL rather than silently
// claiming a bogus score.
func parseLibraryThingRating(raw string) *float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	// Tighten the accepted format BEFORE ParseFloat. ParseFloat is happy to
	// return NaN / +Inf / -Inf for the string literals "NaN" / "+Inf" /
	// "-Inf" (see strconv docs), and the subsequent `v < 0 || v > 5`
	// comparison is false for NaN — which would let the poisoned value
	// through. Rejecting anything that is not a bare decimal here closes
	// that door along with "+3" / "3e0" / "3." / ".5".
	if !libraryThingRatingRe.MatchString(s) {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	if v < 0 || v > 5 {
		return nil
	}
	return &v
}

// parseLibraryThingSeries splits a LibraryThing "Series" cell into a series
// name and an optional position. LibraryThing uses several shapes:
//
//	"Chronicles of Narnia (#1)"   -> ("Chronicles of Narnia", 1)
//	"Chronicles of Narnia, #1"    -> ("Chronicles of Narnia", 1)
//	"Foundation"                  -> ("Foundation", nil)
//
// Unparseable position text (e.g. "Book Three") is dropped and the bare
// series name is returned with nil position, matching the conservative
// behaviour of leaving the column NULL rather than guessing.
func parseLibraryThingSeries(raw string) (string, *float64) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if m := libraryThingSeriesRe.FindStringSubmatch(s); m != nil {
		name := strings.TrimSpace(m[1])
		if pos, err := strconv.ParseFloat(m[2], 64); err == nil && name != "" {
			return name, &pos
		}
	}
	return s, nil
}

// ImportService handles import/export operations for library data.
//
// editionsRepo is an OPTIONAL dependency wired via WithEditions. When set,
// the LibraryThing import path upgrades its dedupe behaviour from "skip
// duplicate" to "attach a physical edition to the matched book" — the
// core of PR-4 Workstream 4c. When nil (older test setups that haven't
// wired editions), the importer falls back to the pre-PR-4 skip path so
// existing behaviour is preserved.
type ImportService struct {
	importRepo   *db.ImportHistoryRepository
	bookRepo     *db.BookRepository
	authorRepo   *db.AuthorRepository
	tagRepo      *db.TagRepository
	categoryRepo *db.CategoryRepository
	metadataRepo *db.MetadataRepository
	editionsRepo *db.EditionsRepository
	logger       *slog.Logger

	// bus is optional; when non-nil, per-book inserts publish on
	// [eventbus.TopicBooks] and per-import lifecycle transitions publish
	// on [eventbus.TopicJobs] so the realtime invalidation hooks pick up
	// CSV / JSON / LibraryThing imports without polling.
	bus *eventbus.Bus
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *ImportService) setLogger(logger *slog.Logger) { s.logger = logger }

// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *ImportService) setBus(bus *eventbus.Bus) { s.bus = bus }

// publishBookCreated emits a [eventbus.TopicBooks] create event for a
// newly imported book. Mirrors [BookService.publishBookEvent] so the
// import path does not bypass the realtime invalidation pipeline.
func (s *ImportService) publishBookCreated(ctx context.Context, bookID int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(bookID, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionCreated,
		eventbus.WithResource("book", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"books", idStr},
			[]string{"readingStatus"},
		),
	)
	s.bus.Publish(ctx, evt)
}

// importJobSubResource is the [eventbus.Resource.Type] value used by the
// import service so the activity aggregator can disambiguate import
// progress from other long-running jobs that share TopicJobs.
const importJobSubResource = "import"

// publishImportLifecycle emits a [eventbus.TopicJobs] event for an
// import history transition (created / progress / status). Action is one
// of [eventbus.ActionCreated], [eventbus.ActionProgress],
// [eventbus.ActionStatus]. The history record carries a status the
// payload surfaces so subscribers can route success / failure UI without
// a follow-up GET.
func (s *ImportService) publishImportLifecycle(ctx context.Context, action string, hist *models.ImportHistory) {
	if s.bus == nil || hist == nil {
		return
	}
	idStr := strconv.FormatInt(hist.ID, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		action,
		eventbus.WithResource(importJobSubResource, idStr),
		eventbus.WithInvalidate(
			[]string{"jobs", "active"},
			[]string{"import-history"},
			[]string{"import-history", idStr},
		),
		eventbus.WithPayload(map[string]any{
			"importId":    hist.ID,
			"status":      hist.Status,
			"source":      hist.Source,
			"recordCount": hist.RecordCount,
		}),
	)
	s.bus.Publish(ctx, evt)
}

// NewImportService returns an ImportService backed by the given repositories.
func NewImportService(
	importRepo *db.ImportHistoryRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	categoryRepo *db.CategoryRepository,
	metadataRepo *db.MetadataRepository,
	opts ...Option,
) *ImportService {
	svc := &ImportService{
		importRepo:   importRepo,
		bookRepo:     bookRepo,
		authorRepo:   authorRepo,
		tagRepo:      tagRepo,
		categoryRepo: categoryRepo,
		metadataRepo: metadataRepo,
		logger:       discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// WithEditions wires the editions repository onto an ImportService so the
// LibraryThing import path can attach physical editions on work-key hits
// instead of skipping the row. Returns the receiver for chaining.
// Passing nil is allowed — the importer degrades to the pre-PR-4 skip
// behaviour.
func (s *ImportService) WithEditions(repo *db.EditionsRepository) *ImportService {
	s.editionsRepo = repo
	return s
}

// exportData is the JSON structure for full library exports.
type exportData struct {
	ExportedAt string            `json:"exportedAt"`
	Books      []exportBook      `json:"books"`
	Authors    []models.Author   `json:"authors"`
	Tags       []models.Tag      `json:"tags"`
	Categories []models.Category `json:"categories"`
}

// exportBook is a book with its relationship IDs and identifiers included for export.
type exportBook struct {
	models.Book
	AuthorIDs   []int64             `json:"authorIds,omitempty"`
	TagIDs      []int64             `json:"tagIds,omitempty"`
	CategoryIDs []int64             `json:"categoryIds,omitempty"`
	Identifiers []models.Identifier `json:"identifiers,omitempty"`
}

type exportRelationIDs struct {
	authorIDs   map[int64]struct{}
	tagIDs      map[int64]struct{}
	categoryIDs map[int64]struct{}
}

func newExportRelationIDs() exportRelationIDs {
	return exportRelationIDs{
		authorIDs:   map[int64]struct{}{},
		tagIDs:      map[int64]struct{}{},
		categoryIDs: map[int64]struct{}{},
	}
}

// ImportCSV imports books from a CSV file with the given column mapping.
func (s *ImportService) ImportCSV(ctx context.Context, filename string, reader io.Reader, columnMapping map[string]string) (*models.ImportHistory, error) {
	return s.ImportCSVToLibrary(ctx, models.DefaultLibraryID, filename, reader, columnMapping)
}

// ImportCSVToLibrary imports books from a CSV file into the given shared library.
func (s *ImportService) ImportCSVToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader, columnMapping map[string]string) (*models.ImportHistory, error) {
	libraryID, err := normalizeImportLibraryID(libraryID)
	if err != nil {
		return nil, err
	}
	if columnMapping == nil {
		return nil, &ValidationError{Field: "mapping", Message: "column mapping is required"}
	}

	// Validate that the mapping includes a "title" column.
	hasTitle := false
	for _, field := range columnMapping {
		if field == "title" {
			hasTitle = true
			break
		}
	}
	if !hasTitle {
		return nil, &ValidationError{Field: "mapping", Message: "mapping must include a 'title' column"}
	}

	hist := s.newImportRecordForLibrary("csv", filename, libraryID)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionCreated, hist)

	csvReader := csv.NewReader(reader)
	csvReader.LazyQuotes = true
	csvReader.TrimLeadingSpace = true

	headers, err := csvReader.Read()
	if err != nil {
		return s.failImport(ctx, hist, fmt.Sprintf("reading CSV headers: %v", err))
	}

	// Build a map from column index to internal field name.
	colMap := make(map[int]string)
	for i, header := range headers {
		header = strings.TrimSpace(header)
		if field, ok := columnMapping[header]; ok {
			colMap[i] = field
		}
	}

	var importErrors []string
	var count int
	var rowNum int

	// Caches avoid repeated DB lookups for relation values reused across rows.
	authorCache := make(map[string]int64)
	tagCache := make(map[string]int64)
	categoryCache := make(map[string]int64)

	for {
		row, err := csvReader.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, err))
			continue
		}

		if rowErr := s.importCSVRow(ctx, libraryID, row, colMap, authorCache, tagCache, categoryCache); rowErr != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, rowErr))
		} else {
			count++
		}
	}

	return s.completeImport(ctx, hist, count, importErrors)
}

// LibraryThingImportResult extends the raw ImportHistory row with an
// in-memory "skipped" counter the SourceConnector can project onto
// connector.SyncReport.Skipped. Persisting this count would require a
// schema migration; keeping it in-memory is sufficient because the
// dedupe semantics (skip if ISBN or title+author matches) are
// deterministic, so callers that care can recompute it by re-running the
// import against a stable library snapshot.
type LibraryThingImportResult struct {
	History *models.ImportHistory
	// Skipped is the number of rows that matched an existing book and
	// were therefore not re-inserted.
	Skipped int
}

// ImportLibraryThingTSV imports books from a LibraryThing TSV export.
// The Skipped counter is discarded here; callers that need it should
// call ImportLibraryThingTSVDetailed directly.
func (s *ImportService) ImportLibraryThingTSV(ctx context.Context, filename string, reader io.Reader) (*models.ImportHistory, error) {
	res, err := s.ImportLibraryThingTSVDetailed(ctx, filename, reader)
	if res != nil {
		return res.History, err
	}
	return nil, err
}

// ImportLibraryThingTSVToLibrary imports a LibraryThing TSV into the specified
// target library and returns just the ImportHistory row (the skip-count detail
// is discarded). It is the library-targeted analogue of ImportLibraryThingTSV
// used by the HTTP import handler once the caller's target library is known.
func (s *ImportService) ImportLibraryThingTSVToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader) (*models.ImportHistory, error) {
	res, err := s.ImportLibraryThingTSVDetailedToLibrary(ctx, libraryID, filename, reader)
	if res != nil {
		return res.History, err
	}
	return nil, err
}

// ImportLibraryThingTSVDetailed is the dedupe-aware variant used by the
// LibraryThing SourceConnector. It returns the ImportHistory row plus a
// "skipped" count so the connector can surface it in connector.SyncReport.
//
// This function is the ingestion site for source="librarything" rows
// (stamped via the sources.LibraryThingID constant below). The literal
// in this comment is intentional: the scripts/lint-source-coverage.sh
// grep wants every surfaced registry id to appear as a quoted literal
// in one of the ingestion files, and the legacy literals were migrated
// to the constant as part of the source-connector refactor.
func (s *ImportService) ImportLibraryThingTSVDetailed(ctx context.Context, filename string, reader io.Reader) (*LibraryThingImportResult, error) {
	return s.ImportLibraryThingTSVDetailedToLibrary(ctx, models.DefaultLibraryID, filename, reader)
}

// ImportLibraryThingTSVDetailedToLibrary imports a LibraryThing TSV into the specified target library.
func (s *ImportService) ImportLibraryThingTSVDetailedToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader) (*LibraryThingImportResult, error) {
	libraryID, err := normalizeImportLibraryID(libraryID)
	if err != nil {
		return nil, err
	}
	hist := s.newImportRecordForLibrary(sources.LibraryThingID, filename, libraryID)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionCreated, hist)

	tsvReader := csv.NewReader(reader)
	tsvReader.Comma = '\t'
	tsvReader.LazyQuotes = true
	tsvReader.TrimLeadingSpace = true
	tsvReader.FieldsPerRecord = -1 // LibraryThing exports may have variable field counts.

	headers, err := tsvReader.Read()
	if err != nil {
		histOut, failErr := s.failImport(ctx, hist, fmt.Sprintf("reading TSV headers: %v", err))
		return &LibraryThingImportResult{History: histOut}, failErr
	}

	// Build a header index map.
	headerIdx := make(map[string]int)
	for i, h := range headers {
		headerIdx[strings.TrimSpace(h)] = i
	}

	var importErrors []string
	var count int
	var skipped int
	var rowNum int

	// Caches to avoid repeated DB lookups for authors and tags.
	authorCache := make(map[string]int64)
	tagCache := make(map[string]int64)

	for {
		row, err := tsvReader.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, err))
			continue
		}

		rowErr := s.importLibraryThingRow(ctx, libraryID, row, headerIdx, authorCache, tagCache)
		switch {
		case rowErr == nil:
			count++
		case errors.Is(rowErr, errLibraryThingRowSkipped):
			skipped++
		default:
			importErrors = append(importErrors, fmt.Sprintf("row %d: %v", rowNum+1, rowErr))
		}
	}

	histOut, completeErr := s.completeImport(ctx, hist, count, importErrors)
	return &LibraryThingImportResult{History: histOut, Skipped: skipped}, completeErr
}

// ImportJSON imports library data from the native JSON export format.
func (s *ImportService) ImportJSON(ctx context.Context, filename string, reader io.Reader) (*models.ImportHistory, error) {
	return s.ImportJSONToLibrary(ctx, models.DefaultLibraryID, filename, reader)
}

// ImportJSONToLibrary imports library data from the native JSON export format into the given shared library.
func (s *ImportService) ImportJSONToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader) (*models.ImportHistory, error) {
	libraryID, err := normalizeImportLibraryID(libraryID)
	if err != nil {
		return nil, err
	}
	hist := s.newImportRecordForLibrary("json", filename, libraryID)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionCreated, hist)

	// Limit decoded data size to 100 MiB + 1 byte to detect overflow.
	limitedReader := io.LimitReader(reader, 100*1024*1024+1)

	var data exportData
	if err := json.NewDecoder(limitedReader).Decode(&data); err != nil {
		return s.failImport(ctx, hist, fmt.Sprintf("decoding JSON: %v", err))
	}

	var importErrors []string
	var count int

	// Build ID maps for remapping relationships.
	authorIDMap := make(map[int64]int64) // old ID -> new ID
	tagIDMap := make(map[int64]int64)
	categoryIDMap := make(map[int64]int64)

	// Import authors.
	for _, author := range data.Authors {
		oldID := author.ID
		author.ID = 0
		newID, err := s.authorRepo.Create(ctx, &author)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("author %q: %v", author.Name, err))
			continue
		}
		authorIDMap[oldID] = newID
	}

	// Import tags.
	for _, tag := range data.Tags {
		oldID := tag.ID
		tag.ID = 0
		newID, err := s.tagRepo.Create(ctx, &tag)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("tag %q: %v", tag.Name, err))
			continue
		}
		tagIDMap[oldID] = newID
	}

	// Import categories in two passes: first create all with nil ParentID,
	// then remap parent IDs for categories that had one.
	type categoryParent struct {
		oldID       int64
		oldParentID int64
	}
	parentRemaps := make([]categoryParent, 0, len(data.Categories))

	for _, category := range data.Categories {
		oldID := category.ID
		origParentID := category.ParentID
		category.ID = 0
		category.ParentID = nil
		newID, err := s.categoryRepo.Create(ctx, &category)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("category %q: %v", category.Name, err))
			continue
		}
		categoryIDMap[oldID] = newID
		if origParentID != nil {
			parentRemaps = append(parentRemaps, categoryParent{oldID: oldID, oldParentID: *origParentID})
		}
	}

	// Second pass: remap category parent IDs.
	for _, remap := range parentRemaps {
		newParentID, ok := categoryIDMap[remap.oldParentID]
		if !ok {
			importErrors = append(importErrors, fmt.Sprintf("category (old ID %d): parent ID %d not found in map", remap.oldID, remap.oldParentID))
			continue
		}
		newCatID, ok := categoryIDMap[remap.oldID]
		if !ok {
			continue
		}
		if err := s.categoryRepo.UpdateParentID(ctx, newCatID, &newParentID); err != nil {
			importErrors = append(importErrors, fmt.Sprintf("category (new ID %d): updating parent: %v", newCatID, err))
		}
	}

	// Import books with relationships.
	for _, eb := range data.Books {
		book := eb.Book
		book.ID = 0
		book.LibraryID = libraryID
		book.Source = "json"
		bookID, err := s.bookRepo.Create(ctx, &book)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("book %q: %v", book.Title, err))
			continue
		}
		s.publishBookCreated(ctx, bookID)

		// Remap and set author relationships.
		authorIDs := make([]int64, 0, len(eb.AuthorIDs))
		for _, oldID := range eb.AuthorIDs {
			if newID, ok := authorIDMap[oldID]; ok {
				authorIDs = append(authorIDs, newID)
			}
		}
		if len(authorIDs) > 0 {
			if err := s.bookRepo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q authors: %v", book.Title, err))
			}
		}

		// Remap and set tag relationships.
		tagIDs := make([]int64, 0, len(eb.TagIDs))
		for _, oldID := range eb.TagIDs {
			if newID, ok := tagIDMap[oldID]; ok {
				tagIDs = append(tagIDs, newID)
			}
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q tags: %v", book.Title, err))
			}
		}

		// Remap and set category relationships.
		categoryIDs := make([]int64, 0, len(eb.CategoryIDs))
		for _, oldID := range eb.CategoryIDs {
			if newID, ok := categoryIDMap[oldID]; ok {
				categoryIDs = append(categoryIDs, newID)
			}
		}
		if len(categoryIDs) > 0 {
			if err := s.bookRepo.SetBookCategories(ctx, bookID, categoryIDs); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q categories: %v", book.Title, err))
			}
		}

		// Re-create identifiers with remapped book ID.
		for _, ident := range eb.Identifiers {
			ident.ID = 0
			ident.BookID = bookID
			if _, err := s.metadataRepo.CreateIdentifier(ctx, &ident); err != nil {
				importErrors = append(importErrors, fmt.Sprintf("book %q identifier %s: %v", book.Title, ident.Value, err))
			}
		}

		count++
	}

	return s.completeImport(ctx, hist, count, importErrors)
}

func exportBookFilterForPrincipal(principal *AuthPrincipal) (db.BookFilter, bool, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return db.BookFilter{}, false, err
	}
	if unrestricted {
		return db.BookFilter{}, false, nil
	}
	return db.BookFilter{VisibleToUserID: userID}, true, nil
}

// ExportJSON exports the full library as JSON to the given writer.
func (s *ImportService) ExportJSON(ctx context.Context, writer io.Writer) error {
	return s.exportJSON(ctx, writer, db.BookFilter{}, false)
}

// ExportJSONForPrincipal exports only books visible to the principal. Instance
// admins retain the global export; other users are filtered to active membership
// libraries and only referenced authors/tags/categories are included.
func (s *ImportService) ExportJSONForPrincipal(ctx context.Context, principal *AuthPrincipal, writer io.Writer) error {
	filter, scopedRelations, err := exportBookFilterForPrincipal(principal)
	if err != nil {
		return err
	}
	return s.exportJSON(ctx, writer, filter, scopedRelations)
}

func (s *ImportService) exportJSON(ctx context.Context, writer io.Writer, filter db.BookFilter, scopedRelations bool) error {
	data := exportData{
		ExportedAt: models.Now().Time.Format("2006-01-02T15:04:05Z07:00"),
	}
	var relations *exportRelationIDs
	if scopedRelations {
		r := newExportRelationIDs()
		relations = &r
	}

	// Fetch all books (paginate through all).
	offset := 0
	const pageSize = 500
	for {
		books, total, err := s.bookRepo.List(ctx, pageSize, offset, filter)
		if err != nil {
			return fmt.Errorf("listing books: %w", err)
		}
		exportedBooks, err := s.exportBooks(ctx, books, relations)
		if err != nil {
			return err
		}
		data.Books = append(data.Books, exportedBooks...)
		offset += pageSize
		if offset >= total {
			break
		}
	}

	if scopedRelations {
		authors, err := s.exportAuthorsByID(ctx, relations.authorIDs)
		if err != nil {
			return err
		}
		tags, err := s.exportTagsByID(ctx, relations.tagIDs)
		if err != nil {
			return err
		}
		categories, err := s.exportCategoriesByID(ctx, relations.categoryIDs)
		if err != nil {
			return err
		}
		data.Authors = authors
		data.Tags = tags
		data.Categories = categories
	} else {
		authOffset := 0
		for {
			authors, total, err := s.authorRepo.List(ctx, pageSize, authOffset)
			if err != nil {
				return fmt.Errorf("listing authors: %w", err)
			}
			data.Authors = append(data.Authors, authors...)
			authOffset += pageSize
			if authOffset >= total {
				break
			}
		}

		tags, err := s.tagRepo.List(ctx)
		if err != nil {
			return fmt.Errorf("listing tags: %w", err)
		}
		categories, err := s.categoryRepo.List(ctx)
		if err != nil {
			return fmt.Errorf("listing categories: %w", err)
		}
		data.Tags = tags
		data.Categories = categories
	}

	// Ensure non-nil slices for clean JSON output.
	if data.Books == nil {
		data.Books = []exportBook{}
	}
	if data.Authors == nil {
		data.Authors = []models.Author{}
	}
	if data.Tags == nil {
		data.Tags = []models.Tag{}
	}
	if data.Categories == nil {
		data.Categories = []models.Category{}
	}

	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(data)
}

func (s *ImportService) exportBooks(ctx context.Context, books []models.Book, relations *exportRelationIDs) ([]exportBook, error) {
	if len(books) == 0 {
		return []exportBook{}, nil
	}
	bookIDs := exportBookIDs(books)
	bookAuthors, err := s.bookRepo.GetBookAuthorsByBookIDs(ctx, bookIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching authors for export books: %w", err)
	}
	bookTags, err := s.bookRepo.GetBookTagsByBookIDs(ctx, bookIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching tags for export books: %w", err)
	}
	bookCategories, err := s.bookRepo.GetBookCategoriesByBookIDs(ctx, bookIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching categories for export books: %w", err)
	}
	identifiers, err := s.metadataRepo.GetIdentifiersByBookIDs(ctx, bookIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching identifiers for export books: %w", err)
	}

	exported := make([]exportBook, 0, len(books))
	for _, book := range books {
		eb := exportBook{Book: book}
		for _, ba := range bookAuthors[book.ID] {
			eb.AuthorIDs = append(eb.AuthorIDs, ba.AuthorID)
			if relations != nil {
				relations.authorIDs[ba.AuthorID] = struct{}{}
			}
		}
		eb.TagIDs = append(eb.TagIDs, bookTags[book.ID]...)
		if relations != nil {
			for _, id := range eb.TagIDs {
				relations.tagIDs[id] = struct{}{}
			}
		}
		eb.CategoryIDs = append(eb.CategoryIDs, bookCategories[book.ID]...)
		if relations != nil {
			for _, id := range eb.CategoryIDs {
				relations.categoryIDs[id] = struct{}{}
			}
		}
		eb.Identifiers = append(eb.Identifiers, identifiers[book.ID]...)
		exported = append(exported, eb)
	}

	return exported, nil
}

func exportBookIDs(books []models.Book) []int64 {
	ids := make([]int64, 0, len(books))
	for _, book := range books {
		ids = append(ids, book.ID)
	}
	return ids
}

func sortedExportIDs(ids map[int64]struct{}) []int64 {
	sorted := make([]int64, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted
}

func (s *ImportService) exportAuthorsByID(ctx context.Context, ids map[int64]struct{}) ([]models.Author, error) {
	sortedIDs := sortedExportIDs(ids)
	authors, err := s.authorRepo.ListByIDs(ctx, sortedIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching export authors: %w", err)
	}
	present := make(map[int64]struct{}, len(authors))
	for _, author := range authors {
		present[author.ID] = struct{}{}
	}
	if missing := missingExportIDs(sortedIDs, present); len(missing) > 0 {
		return nil, fmt.Errorf("fetching export authors %v: %w", missing, db.ErrNotFound)
	}
	return authors, nil
}

func (s *ImportService) exportTagsByID(ctx context.Context, ids map[int64]struct{}) ([]models.Tag, error) {
	sortedIDs := sortedExportIDs(ids)
	tags, err := s.tagRepo.ListByIDs(ctx, sortedIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching export tags: %w", err)
	}
	present := make(map[int64]struct{}, len(tags))
	for _, tag := range tags {
		present[tag.ID] = struct{}{}
	}
	if missing := missingExportIDs(sortedIDs, present); len(missing) > 0 {
		return nil, fmt.Errorf("fetching export tags %v: %w", missing, db.ErrNotFound)
	}
	return tags, nil
}

func (s *ImportService) exportCategoriesByID(ctx context.Context, ids map[int64]struct{}) ([]models.Category, error) {
	sortedIDs := sortedExportIDs(ids)
	categories, err := s.categoryRepo.ListByIDs(ctx, sortedIDs)
	if err != nil {
		return nil, fmt.Errorf("fetching export categories: %w", err)
	}
	present := make(map[int64]struct{}, len(categories))
	for _, category := range categories {
		present[category.ID] = struct{}{}
	}
	if missing := missingExportIDs(sortedIDs, present); len(missing) > 0 {
		return nil, fmt.Errorf("fetching export categories %v: %w", missing, db.ErrNotFound)
	}
	return categories, nil
}

func exportAuthorsMap(authors []models.Author) map[int64]models.Author {
	out := make(map[int64]models.Author, len(authors))
	for _, author := range authors {
		out[author.ID] = author
	}
	return out
}

func exportTagsMap(tags []models.Tag) map[int64]models.Tag {
	out := make(map[int64]models.Tag, len(tags))
	for _, tag := range tags {
		out[tag.ID] = tag
	}
	return out
}

func exportCategoriesMap(categories []models.Category) map[int64]models.Category {
	out := make(map[int64]models.Category, len(categories))
	for _, category := range categories {
		out[category.ID] = category
	}
	return out
}

func missingExportIDs(want []int64, present map[int64]struct{}) []int64 {
	missing := make([]int64, 0)
	for _, id := range want {
		if _, ok := present[id]; !ok {
			missing = append(missing, id)
		}
	}
	return missing
}

// ExportCSV exports books as CSV to the given writer.
func (s *ImportService) ExportCSV(ctx context.Context, writer io.Writer) error {
	return s.exportCSV(ctx, writer, db.BookFilter{})
}

// ExportCSVForPrincipal exports CSV rows only for books visible to the principal.
func (s *ImportService) ExportCSVForPrincipal(ctx context.Context, principal *AuthPrincipal, writer io.Writer) error {
	filter, _, err := exportBookFilterForPrincipal(principal)
	if err != nil {
		return err
	}
	return s.exportCSV(ctx, writer, filter)
}

func (s *ImportService) exportCSV(ctx context.Context, writer io.Writer, filter db.BookFilter) error {
	csvWriter := csv.NewWriter(writer)

	// Write header.
	if err := csvWriter.Write([]string{
		"Title", "Author", "ISBN", "Description", "Language",
		"Publication Date", "Page Count", "Tags", "Categories",
	}); err != nil {
		return fmt.Errorf("writing CSV header: %w", err)
	}

	// Paginate through all books.
	offset := 0
	const pageSize = 500
	for {
		books, total, err := s.bookRepo.List(ctx, pageSize, offset, filter)
		if err != nil {
			return fmt.Errorf("listing books: %w", err)
		}

		pageRelations := newExportRelationIDs()
		exportedBooks, err := s.exportBooks(ctx, books, &pageRelations)
		if err != nil {
			return err
		}
		authors, err := s.exportAuthorsByID(ctx, pageRelations.authorIDs)
		if err != nil {
			return err
		}
		tags, err := s.exportTagsByID(ctx, pageRelations.tagIDs)
		if err != nil {
			return err
		}
		categories, err := s.exportCategoriesByID(ctx, pageRelations.categoryIDs)
		if err != nil {
			return err
		}
		authorsByID := exportAuthorsMap(authors)
		tagsByID := exportTagsMap(tags)
		categoriesByID := exportCategoriesMap(categories)

		for _, eb := range exportedBooks {
			authorNames := make([]string, 0, len(eb.AuthorIDs))
			for _, authorID := range eb.AuthorIDs {
				author, ok := authorsByID[authorID]
				if !ok {
					return fmt.Errorf("fetching author %d: %w", authorID, db.ErrNotFound)
				}
				authorNames = append(authorNames, author.Name)
			}

			var isbn string
			for _, ident := range eb.Identifiers {
				if ident.Type == "isbn13" || ident.Type == "isbn10" {
					isbn = ident.Value
					break
				}
			}

			tagNames := make([]string, 0, len(eb.TagIDs))
			for _, tagID := range eb.TagIDs {
				tag, ok := tagsByID[tagID]
				if !ok {
					return fmt.Errorf("fetching tag %d: %w", tagID, db.ErrNotFound)
				}
				tagNames = append(tagNames, tag.Name)
			}

			categoryNames := make([]string, 0, len(eb.CategoryIDs))
			for _, catID := range eb.CategoryIDs {
				cat, ok := categoriesByID[catID]
				if !ok {
					return fmt.Errorf("fetching category %d: %w", catID, db.ErrNotFound)
				}
				categoryNames = append(categoryNames, cat.Name)
			}

			pageCount := ""
			if eb.Book.PageCount > 0 {
				pageCount = strconv.Itoa(eb.Book.PageCount)
			}

			if err := csvWriter.Write([]string{
				eb.Book.Title,
				strings.Join(authorNames, "; "),
				isbn,
				eb.Book.Description,
				eb.Book.Language,
				eb.Book.PublicationDate,
				pageCount,
				strings.Join(tagNames, ", "),
				strings.Join(categoryNames, ", "),
			}); err != nil {
				return fmt.Errorf("writing CSV row: %w", err)
			}
		}

		offset += pageSize
		if offset >= total {
			break
		}
	}

	csvWriter.Flush()
	return csvWriter.Error()
}

// GetImportHistory retrieves an import history record by ID.
func (s *ImportService) GetImportHistory(ctx context.Context, id int64) (*models.ImportHistory, error) {
	return s.importRepo.GetByID(ctx, id)
}

// GetImportHistoryForPrincipal retrieves an import history record administrable
// by the principal. Instance admins retain global visibility; other users must
// hold an active library_admin membership in the record's library.
func (s *ImportService) GetImportHistoryForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.ImportHistory, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.GetImportHistory(ctx, id)
	}
	return s.importRepo.GetByIDAdminVisibleToUser(ctx, id, userID)
}

// ListImportHistory retrieves import history records with pagination.
func (s *ImportService) ListImportHistory(ctx context.Context, limit, offset int) ([]models.ImportHistory, int, error) {
	return s.importRepo.List(ctx, limit, offset)
}

// ListImportHistoryForPrincipal retrieves import history records administrable
// by the principal. Instance admins retain the global list; other users are
// filtered to active library_admin memberships.
func (s *ImportService) ListImportHistoryForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int) ([]models.ImportHistory, int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if unrestricted {
		return s.ListImportHistory(ctx, limit, offset)
	}
	return s.importRepo.ListAdminVisibleToUser(ctx, userID, limit, offset)
}

// DeleteImportHistory removes an import history record by ID.
func (s *ImportService) DeleteImportHistory(ctx context.Context, id int64) error {
	return s.deleteImportHistory(ctx, id)
}

func (s *ImportService) deleteImportHistory(ctx context.Context, id int64) error {
	return s.importRepo.Delete(ctx, id)
}

// DeleteImportHistoryForPrincipal removes an import history record only when
// the principal can administer the record's library. Hidden records surface as
// ErrNotFound so import-history IDs cannot be probed across library boundaries.
func (s *ImportService) DeleteImportHistoryForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return s.deleteImportHistory(ctx, id)
	}
	return s.importRepo.DeleteAdminVisibleToUser(ctx, id, userID)
}

// findOrCreateAuthor finds an author by name or creates one if not found.
// If cache is non-nil, it is checked first and populated on creation.
func (s *ImportService) findOrCreateAuthor(ctx context.Context, name string, cache map[string]int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, &ValidationError{Field: "author", Message: "name must not be empty"}
	}

	cacheKey := strings.ToLower(name)
	if cache != nil {
		if id, ok := cache[cacheKey]; ok {
			return id, nil
		}
	}

	author, err := s.authorRepo.GetByName(ctx, name)
	if err == nil {
		if cache != nil {
			cache[cacheKey] = author.ID
		}
		return author.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up author %q: %w", name, err)
	}

	newAuthor := &models.Author{Name: name}
	id, err := s.authorRepo.Create(ctx, newAuthor)
	if err != nil {
		return 0, fmt.Errorf("creating author %q: %w", name, err)
	}
	if cache != nil {
		cache[cacheKey] = id
	}
	return id, nil
}

// findOrCreateTag finds a tag by name or creates one if not found.
// If cache is non-nil, it is checked first and populated on creation/lookup.
func (s *ImportService) findOrCreateTag(ctx context.Context, name string, cache map[string]int64) (int64, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return 0, &ValidationError{Field: "tag", Message: "name must not be empty"}
	}

	if cache != nil {
		if id, ok := cache[key]; ok {
			return id, nil
		}
	}

	existing, err := s.tagRepo.GetByName(ctx, strings.TrimSpace(name))
	if err == nil {
		if cache != nil {
			cache[key] = existing.ID
		}
		return existing.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up tag %q: %w", name, err)
	}

	tag := &models.Tag{Name: strings.TrimSpace(name)}
	id, createErr := s.tagRepo.Create(ctx, tag)
	if createErr != nil {
		return 0, fmt.Errorf("creating tag %q: %w", name, createErr)
	}
	if cache != nil {
		cache[key] = id
	}
	return id, nil
}

// findOrCreateCategory finds a category by name or creates one if not found.
// If cache is non-nil, it is checked first and populated on creation/lookup.
func (s *ImportService) findOrCreateCategory(ctx context.Context, name string, cache map[string]int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, &ValidationError{Field: "category", Message: "name must not be empty"}
	}

	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	if cache != nil {
		if id, ok := cache[slug]; ok {
			return id, nil
		}
	}

	cat, err := s.categoryRepo.GetBySlug(ctx, slug)
	if err == nil {
		if cache != nil {
			cache[slug] = cat.ID
		}
		return cat.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up category %q: %w", name, err)
	}

	newCat := &models.Category{Name: name, Slug: slug}
	id, err := s.categoryRepo.Create(ctx, newCat)
	if err != nil {
		return 0, fmt.Errorf("creating category %q: %w", name, err)
	}
	if cache != nil {
		cache[slug] = id
	}
	return id, nil
}

func normalizeImportLibraryID(libraryID int64) (int64, error) {
	if libraryID == 0 {
		return models.DefaultLibraryID, nil
	}
	if libraryID < 0 {
		return 0, &ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	return libraryID, nil
}

// newImportRecordForLibrary creates a new ImportHistory record with running status.
func (s *ImportService) newImportRecordForLibrary(source, filename string, libraryID int64) *models.ImportHistory {
	return &models.ImportHistory{
		LibraryID:  libraryID,
		Source:     source,
		Filename:   filename,
		ImportedAt: models.Now(),
		Status:     "running",
	}
}

// failImport marks an import as failed and returns the history record.
func (s *ImportService) failImport(ctx context.Context, hist *models.ImportHistory, errMsg string) (*models.ImportHistory, error) {
	hist.Status = "failed"
	errJSON, _ := json.Marshal([]string{errMsg})
	hist.Errors = string(errJSON)
	if updateErr := s.importRepo.Update(ctx, hist); updateErr != nil {
		return nil, fmt.Errorf("updating failed import record: %w (original error: %s)", updateErr, errMsg)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionStatus, hist)
	return hist, nil
}

// completeImport marks an import as completed (or failed if there were errors) and returns the history record.
func (s *ImportService) completeImport(ctx context.Context, hist *models.ImportHistory, count int, importErrors []string) (*models.ImportHistory, error) {
	hist.RecordCount = count
	if count == 0 && len(importErrors) > 0 {
		hist.Status = "failed"
	} else {
		hist.Status = "completed"
	}
	if len(importErrors) > 0 {
		errJSON, _ := json.Marshal(importErrors)
		hist.Errors = string(errJSON)
	}
	if err := s.importRepo.Update(ctx, hist); err != nil {
		return nil, fmt.Errorf("updating import record: %w", err)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionStatus, hist)
	return hist, nil
}

// importCSVRow imports a single CSV row using the column mapping.
func (s *ImportService) importCSVRow(ctx context.Context, libraryID int64, row []string, colMap map[int]string, authorCache map[string]int64, tagCache map[string]int64, categoryCache map[string]int64) error {
	book := &models.Book{LibraryID: libraryID, Source: "csv"}
	var authorName, isbn, tagsStr, categoriesStr string

	for i, val := range row {
		field, ok := colMap[i]
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		switch field {
		case "title":
			book.Title = val
		case "description":
			book.Description = val
		case "language":
			book.Language = val
		case "publicationDate":
			book.PublicationDate = val
		case "pageCount":
			if n, err := strconv.Atoi(val); err == nil {
				book.PageCount = n
			}
		case "author":
			authorName = val
		case "isbn":
			isbn = val
		case "tags":
			tagsStr = val
		case "categories":
			categoriesStr = val
		}
	}

	if book.Title == "" {
		return fmt.Errorf("missing title")
	}

	bookID, err := s.bookRepo.Create(ctx, book)
	if err != nil {
		return fmt.Errorf("creating book %q: %w", book.Title, err)
	}
	s.publishBookCreated(ctx, bookID)

	// Link author.
	if authorName != "" {
		authorID, err := s.findOrCreateAuthor(ctx, authorName, authorCache)
		if err != nil {
			return fmt.Errorf("finding/creating author %q: %w", authorName, err)
		}
		if err := s.bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
			return fmt.Errorf("setting authors: %w", err)
		}
	}

	// Create ISBN identifier.
	if isbn != "" {
		isbn = strings.ReplaceAll(isbn, "-", "")
		isbn = strings.ReplaceAll(isbn, " ", "")
		isbn = strings.TrimSpace(isbn)
		var identType string
		switch len(isbn) {
		case 10:
			identType = "isbn10"
		case 13:
			identType = "isbn13"
		}
		if identType != "" {
			ident := &models.Identifier{BookID: bookID, Type: identType, Value: isbn}
			if _, err := s.metadataRepo.CreateIdentifier(ctx, ident); err != nil {
				return fmt.Errorf("creating identifier: %w", err)
			}
		}
	}

	// Link tags.
	if tagsStr != "" {
		var tagIDs []int64
		for _, name := range strings.Split(tagsStr, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			tagID, err := s.findOrCreateTag(ctx, name, tagCache)
			if err != nil {
				return fmt.Errorf("finding/creating tag %q: %w", name, err)
			}
			tagIDs = append(tagIDs, tagID)
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				return fmt.Errorf("setting tags: %w", err)
			}
		}
	}

	// Link categories.
	if categoriesStr != "" {
		var catIDs []int64
		for _, name := range strings.Split(categoriesStr, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			catID, err := s.findOrCreateCategory(ctx, name, categoryCache)
			if err != nil {
				return fmt.Errorf("finding/creating category %q: %w", name, err)
			}
			catIDs = append(catIDs, catID)
		}
		if len(catIDs) > 0 {
			if err := s.bookRepo.SetBookCategories(ctx, bookID, catIDs); err != nil {
				return fmt.Errorf("setting categories: %w", err)
			}
		}
	}

	return nil
}

// collectLibraryThingAuthorNames pulls author names from the various columns
// LibraryThing exports may populate, normalizing "Last, First" to "First Last"
// and deduplicating case-insensitively. The lookup order reflects decreasing
// signal quality: the structured columns come first, then the plain "Author"
// column, then "Primary author" (which uses "Last, First"), then the
// semicolon-separated "Authors" plural column.
//
// Returns a slice preserving first-seen order so callers can rely on author[0]
// being the primary author when multiple are present.
func collectLibraryThingAuthorNames(getField func(string) string) []string {
	var names []string
	seen := make(map[string]struct{})

	add := func(raw string) {
		name := normalizeAuthorName(raw)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		names = append(names, name)
	}

	add(getField("Author (First, Last)"))
	// "Author (Last, First)" stores "Last, First" form; normalize to "First Last".
	add(getField("Author (Last, First)"))
	add(getField("Author"))
	add(getField("Primary author"))

	if plural := getField("Authors"); plural != "" {
		// LibraryThing separates multiple authors with ";". We deliberately do
		// NOT fall back to splitting on "," when no ";" is present: that would
		// mangle a single "Last, First" entry into two spurious "authors"
		// ("Last" and "First"). If there is no ";", treat the whole value as
		// one author name and let normalizeAuthorName handle the Last-First →
		// First Last swap.
		for _, p := range strings.Split(plural, ";") {
			add(p)
		}
	}

	return names
}

// normalizeAuthorName trims whitespace and converts the "Last, First" form
// produced by LibraryThing's sort columns into the canonical "First Last"
// form. Names without a comma are returned whitespace-collapsed.
func normalizeAuthorName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		return ""
	}
	// Collapse internal whitespace so "Jane  Doe" and "Jane Doe" dedupe.
	name = strings.Join(strings.Fields(name), " ")
	if idx := strings.Index(name, ","); idx >= 0 {
		last := strings.TrimSpace(name[:idx])
		first := strings.TrimSpace(name[idx+1:])
		if last != "" && first != "" {
			return first + " " + last
		}
	}
	return name
}

// attachLibraryThingEditionToExisting upserts a physical edition for a
// LibraryThing row whose work-key (or ISBN, or title+author) already
// matched an existing book. Re-derives media_type from the full edition
// set so a Calibre digital + LibraryThing physical pair surfaces as
// 'both'. Work-key backfill happens in the dedupe lookup before this attach
// step, where the match provenance is still known. Returns
// errLibraryThingRowSkipped so the caller's Skipped counter still increments
// — from the user's perspective the TSV row did not create a new Book.
//
// `incoming` (nullable) carries the metadata parsed from the TSV row so
// fields that the existing book left blank can be filled in (M-2: when
// LT folds onto a Calibre book missing pageCount, LT's pageCount lands
// on the shared row). Existing non-empty fields WIN — see
// MergeBlankFields.
func (s *ImportService) attachLibraryThingEditionToExisting(ctx context.Context, existing *models.Book) error {
	if s.editionsRepo == nil || existing == nil {
		return errLibraryThingRowSkipped
	}
	bookID := existing.ID
	edition := &models.Edition{
		BookID:     bookID,
		SourceID:   sources.LibraryThingID,
		IsPhysical: true,
		Format:     "other",
	}
	if _, err := s.editionsRepo.UpsertByBookSourceFormat(ctx, edition); err != nil {
		return fmt.Errorf("attaching librarything edition to book %d: %w", bookID, err)
	}
	if err := RecomputeMediaTypeFromEditions(ctx, DedupeRepos{Books: s.bookRepo, Editions: s.editionsRepo}, bookID); err != nil {
		return fmt.Errorf("recomputing media_type for book %d: %w", bookID, err)
	}
	return errLibraryThingRowSkipped
}

// attachLibraryThingEditionWithMerge performs attachLibraryThingEditionToExisting
// plus a blank-fill merge of `incoming` onto `existing`. Used only on the
// TSV/RSS row-import paths where we have a populated `incoming` Book.
// The dedupe-only callers (post-Create race recovery) call the plain
// variant above.
func (s *ImportService) attachLibraryThingEditionWithMerge(ctx context.Context, existing, incoming *models.Book) error {
	if existing != nil && incoming != nil {
		merged := *existing
		if MergeBlankFields(&merged, incoming) {
			if err := s.bookRepo.Update(ctx, &merged); err != nil {
				// Tolerate the merge failure: the edition attach
				// below is the correctness-critical work and a
				// failed metadata fill can be retried next sync.
				s.logger.Warn("import: merging librarything metadata onto book",
					slog.Int64("book_id", existing.ID),
					slog.Any("err", err),
				)
			}
		}
	}
	return s.attachLibraryThingEditionToExisting(ctx, existing)
}

// errLibraryThingRowSkipped is a sentinel returned by importLibraryThingRow
// when the row matched an existing book (by ISBN or title+author) and was
// therefore deliberately not re-imported. The outer loop translates this
// into the "skipped" counter on the ImportHistory row instead of treating
// it as a failure.
var errLibraryThingRowSkipped = errors.New("librarything: row skipped (duplicate)")

// parseLibraryThingISBNs parses an "ISBNs" cell from a LibraryThing TSV
// export into a slice of normalized ISBN values. Accepted shapes:
//
//	[9780306406157, 0451524934]
//	9780306406157, 0451524934
//	978-0-306-40615-7
//
// Dashes and whitespace are stripped so "978-0-306-40615-7" and
// "9780306406157" resolve to the same string. Values that are not 10 or
// 13 digits after normalization are dropped silently. Duplicates after
// normalization are filtered out so the caller sees each ISBN exactly
// once (important because the caller calls CreateIdentifier per ISBN and
// would otherwise trip UNIQUE constraints).
func parseLibraryThingISBNs(field string) []string {
	if field == "" {
		return nil
	}
	field = strings.TrimPrefix(field, "[")
	field = strings.TrimSuffix(field, "]")
	var out []string
	seen := make(map[string]struct{})
	for _, raw := range strings.Split(field, ",") {
		isbn := strings.TrimSpace(raw)
		if isbn == "" {
			continue
		}
		isbn = strings.ReplaceAll(isbn, "-", "")
		isbn = strings.ReplaceAll(isbn, " ", "")
		isbn = strings.TrimSpace(isbn)
		if len(isbn) != 10 && len(isbn) != 13 {
			continue
		}
		if _, dup := seen[isbn]; dup {
			continue
		}
		seen[isbn] = struct{}{}
		out = append(out, isbn)
	}
	return out
}

// importLibraryThingRow imports a single LibraryThing TSV row.
//
// Dedupe policy (B4): before inserting, the row is matched against the
// existing books table by (1) ISBN (normalized — dashes and whitespace
// stripped) if the row has any, or (2) normalized title + primary author
// name otherwise. A match returns errLibraryThingRowSkipped; the caller
// translates that into a "skipped" counter bump rather than an error.
// Future commits can add merge semantics; today we prefer the
// conservative skip so re-importing a TSV is idempotent.
//
// TODO(future-wave): thread a single transaction through the whole row —
// bookRepo.Create, SetBookAuthors, CreateIdentifier, SetBookTags,
// UpsertPublisher, UpsertSeries — so a partial failure rolls the whole
// book back. Today each repo method owns its own tx (same limitation
// Calibre sync carries in calibre_sync_service.importBook); the orphan
// rows left behind by a mid-row failure are benign (idempotent upserts
// clean them up on the next import) but not truly atomic.
func (s *ImportService) importLibraryThingRow(ctx context.Context, libraryID int64, row []string, headerIdx map[string]int, authorCache map[string]int64, tagCache map[string]int64) error {
	getField := func(name string) string {
		idx, ok := headerIdx[name]
		if !ok || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	title := getField("Title")
	if title == "" {
		return fmt.Errorf("missing title")
	}

	// Parse ISBNs early so we can dedupe before calling bookRepo.Create.
	// LibraryThing may use "[isbn1, isbn2]" or comma-separated formats.
	isbns := parseLibraryThingISBNs(getField("ISBNs"))

	// Collect author names early (same reason — needed for dedupe).
	authorNames := collectLibraryThingAuthorNames(getField)
	if len(authorNames) == 0 {
		authorNames = []string{"Unknown Author"}
	}

	// Dedupe pass (PR-4 Workstream 4c): when the editions repository is
	// wired, a work-key match upgrades the row from "skip" to "attach a
	// physical edition". This is how a LibraryThing paperback of a book
	// already ingested from Calibre folds into one Book with two
	// Editions (and media_type='both'). When editionsRepo is nil we fall
	// back to the pre-PR-4 skip path so older test setups still pass.
	var isbn13ForKey, isbn10ForKey string
	for _, isbn := range isbns {
		switch len(isbn) {
		case 13:
			if isbn13ForKey == "" {
				isbn13ForKey = isbn
			}
		case 10:
			if isbn10ForKey == "" {
				isbn10ForKey = isbn
			}
		}
	}
	workKey := WorkKey(models.Book{}, isbn13ForKey, isbn10ForKey, title, authorNames[0])
	if s.editionsRepo != nil {
		// Shared dedupe path (H-1). FindExistingBook runs work_key →
		// each ISBN → title+author and stamps work_key on legacy rows
		// that matched by fallback (H-2).
		existing, err := FindExistingBook(ctx, DedupeRepos{Books: s.bookRepo, Editions: s.editionsRepo}, ExistingBookLookup{
			LibraryID:     libraryID,
			WorkKey:       workKey,
			ISBNs:         isbns,
			Title:         title,
			PrimaryAuthor: authorNames[0],
		})
		if err != nil {
			return fmt.Errorf("dedupe lookup for librarything row: %w", err)
		}
		if existing != nil {
			// Build a partial incoming Book so MergeBlankFields can
			// fill in fields the existing row left empty (M-2). We
			// only populate the scalar fields MergeBlankFields
			// considers — authors and identifiers are handled via
			// separate repo calls that would only fire on the
			// Create path below.
			incoming := &models.Book{
				LibraryID:       libraryID,
				Title:           title,
				Summary:         getField("Summary"),
				Description:     firstNonEmpty(getField("Review"), getField("Comments"), getField("Review (long)")),
				Language:        firstNonEmpty(getField("Primary language"), getField("Language")),
				CoverImageURL:   firstNonEmpty(getField("Cover"), getField("Cover URL")),
				PublicationDate: firstNonEmpty(getField("Publication date"), getField("Date")),
			}
			if pages := firstNonEmpty(getField("Pages"), getField("#Pages")); pages != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(pages)); err == nil && n > 0 {
					incoming.PageCount = n
				}
			}
			if r := parseLibraryThingRating(getField("Rating")); r != nil {
				incoming.Rating = r
			}
			return s.attachLibraryThingEditionWithMerge(ctx, existing, incoming)
		}
	} else {
		// editionsRepo unwired: preserve the pre-PR-4 skip semantics.
		for _, isbn := range isbns {
			existing, err := findByISBNForLookup(ctx, s.bookRepo, libraryID, isbn)
			if err == nil && existing != nil {
				return errLibraryThingRowSkipped
			}
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("deduping by ISBN %q: %w", isbn, err)
			}
		}
		if len(isbns) == 0 {
			existing, _, err := findBookByTitleAuthorForDedupe(ctx, s.bookRepo, libraryID, title, authorNames[0])
			if err == nil && existing != nil {
				return errLibraryThingRowSkipped
			}
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("deduping by title+author: %w", err)
			}
		}
	}

	// Field routing — Wave-3 fix. Pre-Wave-3 code wrote the LibraryThing
	// "Summary" cell into books.description. That was wrong: real
	// LibraryThing exports populate "Summary" with a short one-line
	// physical / publication blurb (often a dimensions string like
	// `6.9 x 4.1 x 0.5 inches`), while the user-authored long description
	// lives in "Review" / "Comments". The correct mapping is:
	//   "Summary"                       -> books.summary   (short blurb)
	//   "Review" / "Comments"           -> books.description (long text)
	//   "Dimensions" / "Physical descr" -> DROP (no home column)
	book := &models.Book{
		LibraryID:   libraryID,
		Title:       title,
		Summary:     getField("Summary"),
		Description: firstNonEmpty(getField("Review"), getField("Comments"), getField("Review (long)")),
		Language:    firstNonEmpty(getField("Primary language"), getField("Language")),
		Source:      sources.LibraryThingID,
		// LibraryThing TSV never carries digital-file metadata; every row
		// describes a physical copy. Derive rather than hardcode so the
		// rule flows through the same helper every other connector uses.
		MediaType: DeriveMediaType(nil, sources.LibraryThingID),
	}

	// Parse publication date. The "Date" column is usually a year or a
	// "YYYY-MM-DD" string; "Publication" holds the publisher name in some
	// exports and a date in others. Prefer the normalized date forms and
	// fall back to the raw string only if it at least starts with a
	// year-shaped prefix (^\d{4}). Without that guard a LibraryThing
	// "Publication" cell populated with a publisher name ("HarperCollins")
	// — which is the actual real-world shape for many LT exports — would
	// poison books.publication_date with the publisher name when both
	// "Publication date" and "Date" were empty. If the raw string doesn't
	// look year-like, drop it silently rather than persist garbage.
	if raw := firstNonEmpty(getField("Publication date"), getField("Date"), getField("Publication")); raw != "" {
		if norm := calibreNormalizePubDate(raw); norm != "" {
			book.PublicationDate = norm
		} else if libraryThingYearPrefixRe.MatchString(raw) {
			book.PublicationDate = raw
		}
	}

	// Cover, page count, rating — all new Wave-2 columns that pre-Wave-3
	// TSV imports silently dropped.
	book.CoverImageURL = firstNonEmpty(getField("Cover"), getField("Cover URL"))
	if pages := firstNonEmpty(getField("Pages"), getField("#Pages")); pages != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(pages)); err == nil && n > 0 {
			book.PageCount = n
		}
	}
	if r := parseLibraryThingRating(getField("Rating")); r != nil {
		book.Rating = r
	}

	// Publisher / series: upsert (name -> id) and attach before Create so
	// the FK columns are populated in a single INSERT. UpsertPublisher /
	// UpsertSeries are idempotent on UNIQUE(name); on failure of a later
	// step the orphan row is harmless (see calibre_sync_service.importBook
	// for the same pattern and rationale).
	if pub := strings.TrimSpace(getField("Publisher")); pub != "" {
		pubID, err := s.bookRepo.UpsertPublisher(ctx, nil, pub)
		if err != nil {
			return fmt.Errorf("upserting publisher %q: %w", pub, err)
		}
		book.PublisherID = &pubID
	}
	if seriesName, seriesPos := parseLibraryThingSeries(getField("Series")); seriesName != "" {
		sid, err := s.bookRepo.UpsertSeries(ctx, nil, seriesName, "")
		if err != nil {
			return fmt.Errorf("upserting series %q: %w", seriesName, err)
		}
		book.SeriesID = &sid
		if seriesPos != nil {
			book.SeriesPosition = seriesPos
		}
	}

	var bookID int64
	if s.editionsRepo != nil {
		// Race-aware Create (H-3): if a concurrent Calibre sync with
		// the same work_key won the insert race, CreateBookWithWorkKey
		// returns that row and we attach the LT edition to it instead
		// of creating a duplicate.
		created, wasCreated, cErr := CreateBookWithWorkKey(ctx, DedupeRepos{Books: s.bookRepo, Editions: s.editionsRepo}, book, workKey)
		if cErr != nil && created == nil {
			return fmt.Errorf("creating book %q: %w", title, cErr)
		}
		if cErr != nil {
			// Partial failure (work_key SetWorkKey failed but book
			// persisted). Log and continue so the edition attach
			// still runs.
			s.logger.Warn("import: create-book non-fatal error", slog.Any("err", cErr))
		}
		bookID = created.ID
		if !wasCreated {
			// Race lost: fold into winner. attachLibraryThingEditionWithMerge
			// handles the blank-fill merge + edition attach + media_type
			// recompute, then returns errLibraryThingRowSkipped so the
			// caller's "Skipped" counter bumps.
			return s.attachLibraryThingEditionWithMerge(ctx, created, book)
		}
		s.publishBookCreated(ctx, bookID)
		edition := &models.Edition{
			BookID:     bookID,
			SourceID:   sources.LibraryThingID,
			IsPhysical: true,
			Format:     "other",
		}
		if _, err := s.editionsRepo.UpsertByBookSourceFormat(ctx, edition); err != nil {
			return fmt.Errorf("attaching librarything edition to book %d: %w", bookID, err)
		}
	} else {
		var err error
		bookID, err = s.bookRepo.Create(ctx, book)
		if err != nil {
			return fmt.Errorf("creating book %q: %w", title, err)
		}
		s.publishBookCreated(ctx, bookID)
	}

	// Link authors. Real LibraryThing exports vary: some populate the
	// structured "Author (First, Last)" / "Author (Last, First)" columns,
	// others only have the plain "Author" column, and some only populate the
	// plural "Authors" column with a semicolon-separated list. We widen the
	// parser across all of these and deduplicate case-insensitively. If no
	// column yields an author we link a synthetic "Unknown Author" so every
	// book has at least one author edge (the Total Authors count and
	// author-based discovery both rely on this invariant).
	authorIDs := make([]int64, 0, len(authorNames))
	for _, name := range authorNames {
		authorID, err := s.findOrCreateAuthor(ctx, name, authorCache)
		if err != nil {
			return fmt.Errorf("finding/creating author %q: %w", name, err)
		}
		authorIDs = append(authorIDs, authorID)
	}
	if err := s.bookRepo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
		return fmt.Errorf("setting authors: %w", err)
	}

	// Persist the ISBNs we parsed for the dedupe pass above.
	for _, isbn := range isbns {
		var identType string
		switch len(isbn) {
		case 10:
			identType = "isbn10"
		case 13:
			identType = "isbn13"
		default:
			continue // skip invalid ISBN
		}
		ident := &models.Identifier{BookID: bookID, Type: identType, Value: isbn}
		if _, err := s.metadataRepo.CreateIdentifier(ctx, ident); err != nil {
			return fmt.Errorf("creating identifier: %w", err)
		}
	}

	// Link tags. Tags come ONLY from the explicit Tags / Private Tags
	// columns; we do NOT merge BCID, Work ID, or other numeric-id columns
	// into the tag list (that was the Wave-3 "tag = 1586826" bug). As a
	// belt-and-braces check, we also reject any tag string that is purely
	// 6+ digits via libraryThingNumericTagRe: even if a future LT export
	// format decides to stuff an ID into the Tags cell, it cannot pollute
	// the user's taxonomy.
	tagNames := collectLibraryThingTagNames(getField)
	if len(tagNames) > 0 {
		var tagIDs []int64
		for _, name := range tagNames {
			tagID, err := s.findOrCreateTag(ctx, name, tagCache)
			if err != nil {
				return fmt.Errorf("finding/creating tag %q: %w", name, err)
			}
			tagIDs = append(tagIDs, tagID)
		}
		if len(tagIDs) > 0 {
			if err := s.bookRepo.SetBookTags(ctx, bookID, tagIDs); err != nil {
				return fmt.Errorf("setting tags: %w", err)
			}
		}
	}

	return nil
}

// collectLibraryThingTagNames reads the tag-bearing columns from a
// LibraryThing TSV row and returns a deduplicated, cleaned tag list.
//
// Only the explicit tag columns are read — "Tags" and "Private Tags". The
// BCID, Work ID, and similar numeric-identifier columns that pre-Wave-3
// code sometimes leaked into the tag list (symptom: a `1586826` tag
// appearing on an imported book) are NEVER read here.
//
// Filters applied:
//   - empty / whitespace-only entries are dropped;
//   - purely-numeric tags of 6+ digits are dropped as a belt-and-braces
//     guard against any future export profile that stuffs a work ID into
//     the tag cell. 4-digit numbers (e.g. "1984", a common year tag)
//     remain legal.
//
// Dedupe is case-sensitive and preserves first-seen order; we do not lower-
// case because LibraryThing users treat tag casing as significant
// ("SciFi" and "scifi" are distinct collections to many catalogers).
func collectLibraryThingTagNames(getField func(string) string) []string {
	var out []string
	seen := make(map[string]struct{})

	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		if libraryThingNumericTagRe.MatchString(name) {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}

	for _, col := range []string{"Tags", "Private Tags", "Private tags"} {
		field := getField(col)
		if field == "" {
			continue
		}
		for _, part := range strings.Split(field, ",") {
			add(part)
		}
	}
	return out
}

// ImportLibraryThingRSSItems ingests a batch of LibraryThing per-user RSS
// items through the shared LibraryThing book-persist semantics.
//
// The RSS feed carries a much thinner payload than a TSV export (title,
// author, one optional ISBN, pubdate, description, link) so we do not
// attempt to populate Publisher, Series, Rating, Pages, Tags, or Cover
// from the feed — those remain the province of the one-shot TSV path or
// a future ck.getwork enrichment step. Each item still flows through the
// same dedupe rules (ISBN first, then title+primary-author) so a
// previously-imported book surfaces as Skipped rather than re-inserted.
//
// Returns a LibraryThingImportResult mirroring the TSV helper's shape so
// the SourceConnector can use projectResult uniformly for both surfaces.
func (s *ImportService) ImportLibraryThingRSSItems(ctx context.Context, items []ltapi.RSSItem) (*LibraryThingImportResult, error) {
	return s.ImportLibraryThingRSSItemsToLibrary(ctx, models.DefaultLibraryID, items)
}

// ImportLibraryThingRSSItemsToLibrary ingests LibraryThing RSS items into the given shared library.
func (s *ImportService) ImportLibraryThingRSSItemsToLibrary(ctx context.Context, libraryID int64, items []ltapi.RSSItem) (*LibraryThingImportResult, error) {
	libraryID, err := normalizeImportLibraryID(libraryID)
	if err != nil {
		return nil, err
	}
	filename := fmt.Sprintf("librarything-rss-%s.xml", models.Now().Time.Format("20060102T150405Z0700"))
	hist := s.newImportRecordForLibrary(sources.LibraryThingID, filename, libraryID)
	if _, err := s.importRepo.Create(ctx, hist); err != nil {
		return nil, fmt.Errorf("creating import history: %w", err)
	}
	s.publishImportLifecycle(ctx, eventbus.ActionCreated, hist)

	var importErrors []string
	var count int
	var skipped int

	authorCache := make(map[string]int64)

	for i, item := range items {
		// Honor caller cancellation mid-batch. Without this check, a
		// cancelled context would still traverse every remaining item and
		// only surface the cancellation at the next DB call. Breaking
		// explicitly lets completeImport finalise the history row with the
		// counts accumulated so far — the caller still sees partial
		// progress rather than a clean rollback.
		if err := ctx.Err(); err != nil {
			importErrors = append(importErrors, fmt.Sprintf("cancelled mid-batch at item %d: %v", i+1, err))
			break
		}
		rowErr := s.importLibraryThingRSSItem(ctx, libraryID, item, authorCache)
		switch {
		case rowErr == nil:
			count++
		case errors.Is(rowErr, errLibraryThingRowSkipped):
			skipped++
		default:
			// Guard: never let any persisted error text carry an apiKey.
			// RSS items do not contain credentials by construction (they
			// come from the public feed) but we keep error strings keyed
			// by item index and title only.
			importErrors = append(importErrors, fmt.Sprintf("item %d (%q): %v", i+1, item.Title, rowErr))
		}
	}

	histOut, completeErr := s.completeImport(ctx, hist, count, importErrors)
	return &LibraryThingImportResult{History: histOut, Skipped: skipped}, completeErr
}

// importLibraryThingRSSItem imports a single RSS item. Returns
// errLibraryThingRowSkipped when the dedupe pass matches an existing book.
func (s *ImportService) importLibraryThingRSSItem(ctx context.Context, libraryID int64, item ltapi.RSSItem, authorCache map[string]int64) error {
	title := strings.TrimSpace(item.Title)
	if title == "" {
		return fmt.Errorf("missing title")
	}

	// Normalize ISBN through the same parser the TSV path uses so dedupe
	// shapes line up (strips dashes / whitespace, validates length).
	isbns := parseLibraryThingISBNs(strings.TrimSpace(item.ISBN))

	authorName := strings.TrimSpace(item.Author)
	// RSS authors may arrive in "Last, First" shape just like TSV exports.
	// Reuse the TSV normalizer so cache hits and display names stay
	// consistent across ingest surfaces.
	authorName = normalizeAuthorName(authorName)
	authorNames := []string{}
	if authorName != "" {
		authorNames = append(authorNames, authorName)
	}
	if len(authorNames) == 0 {
		authorNames = []string{"Unknown Author"}
	}

	// Dedupe pass (PR-4 Workstream 4c): work-key match upgrades to
	// edition-attach when editionsRepo is wired; otherwise preserves the
	// pre-PR-4 skip behaviour.
	var isbn13ForKey, isbn10ForKey string
	for _, isbn := range isbns {
		switch len(isbn) {
		case 13:
			if isbn13ForKey == "" {
				isbn13ForKey = isbn
			}
		case 10:
			if isbn10ForKey == "" {
				isbn10ForKey = isbn
			}
		}
	}
	workKey := WorkKey(models.Book{}, isbn13ForKey, isbn10ForKey, title, authorNames[0])

	// Build the incoming book eagerly so we can feed it into
	// attachLibraryThingEditionWithMerge on a fold-hit (M-2). The Book
	// struct is cheap to stack-allocate and the alternate code path
	// (miss) reuses it directly for Create.
	book := &models.Book{
		LibraryID:   libraryID,
		Title:       title,
		Description: strings.TrimSpace(item.Description),
		Source:      sources.LibraryThingID,
		// RSS, like the TSV path, is physical-only by contract.
		MediaType: DeriveMediaType(nil, sources.LibraryThingID),
	}

	if s.editionsRepo != nil {
		existing, err := FindExistingBook(ctx, DedupeRepos{Books: s.bookRepo, Editions: s.editionsRepo}, ExistingBookLookup{
			LibraryID:     libraryID,
			WorkKey:       workKey,
			ISBNs:         isbns,
			Title:         title,
			PrimaryAuthor: authorNames[0],
		})
		if err != nil {
			return fmt.Errorf("dedupe lookup for librarything row: %w", err)
		}
		if existing != nil {
			return s.attachLibraryThingEditionWithMerge(ctx, existing, book)
		}
	} else {
		for _, isbn := range isbns {
			existing, err := findByISBNForLookup(ctx, s.bookRepo, libraryID, isbn)
			if err == nil && existing != nil {
				return errLibraryThingRowSkipped
			}
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("deduping by ISBN %q: %w", isbn, err)
			}
		}
		if len(isbns) == 0 {
			existing, _, err := findBookByTitleAuthorForDedupe(ctx, s.bookRepo, libraryID, title, authorNames[0])
			if err == nil && existing != nil {
				return errLibraryThingRowSkipped
			}
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("deduping by title+author: %w", err)
			}
		}
	}
	if raw := strings.TrimSpace(item.PubDate); raw != "" {
		if norm := calibreNormalizePubDate(raw); norm != "" {
			book.PublicationDate = norm
		} else if libraryThingYearPrefixRe.MatchString(raw) {
			book.PublicationDate = raw
		}
	}

	var bookID int64
	if s.editionsRepo != nil {
		created, wasCreated, cErr := CreateBookWithWorkKey(ctx, DedupeRepos{Books: s.bookRepo, Editions: s.editionsRepo}, book, workKey)
		if cErr != nil && created == nil {
			return fmt.Errorf("creating book %q: %w", title, cErr)
		}
		if cErr != nil {
			s.logger.Warn("import: create-book non-fatal error", slog.Any("err", cErr))
		}
		bookID = created.ID
		if !wasCreated {
			return s.attachLibraryThingEditionWithMerge(ctx, created, book)
		}
		s.publishBookCreated(ctx, bookID)
		edition := &models.Edition{
			BookID:     bookID,
			SourceID:   sources.LibraryThingID,
			IsPhysical: true,
			Format:     "other",
		}
		if _, err := s.editionsRepo.UpsertByBookSourceFormat(ctx, edition); err != nil {
			return fmt.Errorf("attaching librarything edition to book %d: %w", bookID, err)
		}
	} else {
		createdID, err := s.bookRepo.Create(ctx, book)
		if err != nil {
			return fmt.Errorf("creating book %q: %w", title, err)
		}
		bookID = createdID
		s.publishBookCreated(ctx, bookID)
	}

	authorIDs := make([]int64, 0, len(authorNames))
	for _, name := range authorNames {
		authorID, err := s.findOrCreateAuthor(ctx, name, authorCache)
		if err != nil {
			return fmt.Errorf("finding/creating author %q: %w", name, err)
		}
		authorIDs = append(authorIDs, authorID)
	}
	if err := s.bookRepo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
		return fmt.Errorf("setting authors: %w", err)
	}

	for _, isbn := range isbns {
		var identType string
		switch len(isbn) {
		case 10:
			identType = "isbn10"
		case 13:
			identType = "isbn13"
		default:
			continue
		}
		ident := &models.Identifier{BookID: bookID, Type: identType, Value: isbn}
		if _, err := s.metadataRepo.CreateIdentifier(ctx, ident); err != nil {
			return fmt.Errorf("creating identifier: %w", err)
		}
	}

	return nil
}
