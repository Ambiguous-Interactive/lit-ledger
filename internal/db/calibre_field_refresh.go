package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CalibreSourceFields carries the source-side metadata a mapped-book refresh
// compares against the catalog, observed the same way an import observation
// enriches its book. Observed marks that the sidecar read succeeded: an
// unobserved book skips the field stage instead of treating every field as
// removed.
type CalibreSourceFields struct {
	Observed       bool
	Authors        []CalibreSourceAuthor
	Rating         *float64
	Description    string
	Language       string
	Publisher      string
	Series         string
	SeriesSort     string
	SeriesPosition *float64
	// Tags is the observed source tag-name set. A nil Tags marks the tags
	// read as failed for this sync: the field then skips ownership instead
	// of treating every tag as removed. An empty non-nil slice is an
	// observed empty set and clears the links like any other source value.
	Tags []string
}

// CalibreSourceAuthor names one source author with its sort spelling.
type CalibreSourceAuthor struct {
	Name string
	Sort string
}

// calibreFieldsBaseline is the JSON document stored per mapping: the source
// values the last refresh or import observed. Every key is written on every
// observation — empty and null are baseline values, not absences — so a
// legacy mapping is exactly one whose column is NULL, and a stored document
// answers for all seven fields with per-key presence.
type calibreFieldsBaseline struct {
	Authors        []string `json:"authors"`
	Rating         *float64 `json:"rating"`
	Description    string   `json:"description"`
	Language       string   `json:"language"`
	Publisher      string   `json:"publisher"`
	Series         string   `json:"series"`
	SeriesPosition *float64 `json:"seriesPosition"`
	// Tags is pre-rendered JSON so a nil (unread) source set serializes as
	// an ABSENT key — per-key presence then reads it as never observed —
	// while an observed empty set still stores `[]`. A []string with
	// omitempty would collapse both states into one.
	Tags json.RawMessage `json:"tags,omitempty"`
}

// CalibreFieldRefresh describes the outcome of comparing the owned fields.
type CalibreFieldRefresh struct {
	Updated   bool
	Conflicts []models.CalibreFieldConflict
}

// calibreFieldNames orders the owned fields deterministically so conflicts
// and baseline diffs stay stable. Series position trails series so a series
// change can never pre-empt the position's own ownership decision, and tags
// trail every scalar field because their link refresh runs after the row
// writes they share the transaction with.
var calibreFieldNames = []string{
	models.CalibreFieldAuthors, models.CalibreFieldRating, models.CalibreFieldDescription,
	models.CalibreFieldLanguage, models.CalibreFieldPublisher, models.CalibreFieldSeries,
	models.CalibreFieldSeriesPosition, models.CalibreFieldTags,
}

// MarshalCalibreFieldsBaseline renders observed source fields as the mapping
// baseline JSON, so an import seeds field ownership from day one instead of
// adopting on the first re-sync.
func MarshalCalibreFieldsBaseline(source CalibreSourceFields) (string, error) {
	encoded, err := json.Marshal(baselineOf(source))
	if err != nil {
		return "", fmt.Errorf("encoding Calibre field baseline: %w", err)
	}
	return string(encoded), nil
}

// baselineOf renders the observed source fields as the stored baseline,
// writing every key: an empty or absent source value is a baseline value the
// next sync compares against, not a missing observation.
func baselineOf(source CalibreSourceFields) calibreFieldsBaseline {
	var baseline calibreFieldsBaseline
	baseline.Authors = make([]string, 0, len(source.Authors))
	for _, author := range source.Authors {
		baseline.Authors = append(baseline.Authors, author.Name)
	}
	baseline.Rating = source.Rating
	baseline.Description = source.Description
	baseline.Language = source.Language
	baseline.Publisher = source.Publisher
	baseline.Series = source.Series
	baseline.SeriesPosition = source.SeriesPosition
	if source.Tags != nil {
		// An observed set — including an empty one — stores its JSON; a
		// nil set (a failed tags read) leaves the key absent so the next
		// sync treats tags as never observed instead of observed-empty.
		encoded, err := json.Marshal(source.Tags)
		if err != nil {
			encoded = nil
		}
		baseline.Tags = encoded
	}
	return baseline
}

// metadata fields inside the mapped-book refresh transaction. The rule per
// field mirrors refreshMappedTitle: a field the curator never touched follows
// the source, a field only the curator touched keeps the curated value, a
// field both sides changed records a conflict, and a legacy mapping without a
// baseline adopts equal values and reports unequal ones. Tags join the same
// contract through the authors' link-model diff: the compared value is the
// sorted set of tag names, and a nil source set (a failed tags read) skips
// the field for that sync instead of treating every tag as removed.
func (r *CalibreRepository) refreshMappedFields(ctx context.Context, tx *sql.Tx, mappingID, bookID, calibreID int64, source CalibreSourceFields, uuidMatches bool) (CalibreFieldRefresh, error) {
	var result CalibreFieldRefresh
	if !source.Observed {
		return result, nil
	}
	var baselineRaw sql.NullString
	query := r.rewrite(`SELECT m.source_fields_baseline FROM calibre_book_mappings m WHERE m.id = ?`)
	//#nosec G701 -- mapping ID is passed as a bound parameter
	if err := tx.QueryRowContext(ctx, query, mappingID).Scan(&baselineRaw); err != nil {
		return result, fmt.Errorf("reading Calibre field baseline for mapping %d: %w", mappingID, err)
	}
	// Per-key presence keeps a legacy mapping's partial document meaningful:
	// a key absent from the stored JSON was never observed under the
	// ownership contract, while a present key is a baseline value even when
	// it holds an empty string or null.
	baseline := map[string]json.RawMessage{}
	if baselineRaw.Valid && strings.TrimSpace(baselineRaw.String) != "" {
		if err := json.Unmarshal([]byte(baselineRaw.String), &baseline); err != nil {
			return result, fmt.Errorf("decoding Calibre field baseline for mapping %d: %w", mappingID, err)
		}
	}

	catalog, err := r.readMappedCatalogFields(ctx, tx, bookID)
	if err != nil {
		return result, err
	}

	// The stored baseline survives untouched for conflicted fields — the
	// title machinery does the same, so a conflict keeps reporting on every
	// sync until the librarian reconciles the two sides.
	next := make(map[string]json.RawMessage, len(baseline))
	for key, value := range baseline {
		next[key] = value
	}
	for _, field := range calibreFieldNames {
		if field == models.CalibreFieldTags && source.Tags == nil {
			// A failed source tags read is not an empty source set: skip
			// ownership for this sync instead of treating every tag as
			// removed. The stored baseline survives untouched.
			continue
		}
		sourceValue, catalogValue := source.fieldValue(field), catalog.value(field)
		base, hasBaseline, baselineErr := baselineValue(baseline, field)
		if baselineErr != nil {
			return result, fmt.Errorf("reading Calibre field baseline for mapping %d: %w", mappingID, baselineErr)
		}
		if sourceValue == catalogValue {
			// Both sides agree: anchor the baseline, write nothing.
			next[field] = sourceBaselineValue(source, field)
			continue
		}
		if hasBaseline && sourceValue == base {
			// The curator owns this drift: the source never changed.
			continue
		}
		// The refresh path needs the source identity confirmed and the
		// catalog still holding the baseline the last sync recorded.
		canRefresh := uuidMatches && hasBaseline && catalogValue == base
		if !canRefresh {
			result.Conflicts = append(result.Conflicts, models.CalibreFieldConflict{
				CalibreBookID: calibreID, BookID: bookID, Field: field,
				SourceValue: sourceValue, CatalogValue: catalogValue,
			})
			continue
		}
		if err := r.applyMappedField(ctx, tx, bookID, field, source); err != nil {
			return result, err
		}
		next[field] = sourceBaselineValue(source, field)
		result.Updated = true
	}

	if encoded, err := json.Marshal(next); err != nil {
		return result, fmt.Errorf("encoding Calibre field baseline for mapping %d: %w", mappingID, err)
	} else if string(encoded) != baselineRaw.String {
		query := r.rewrite(`UPDATE calibre_book_mappings SET source_fields_baseline = ? WHERE id = ?`)
		//#nosec G701 -- baseline JSON and mapping ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, string(encoded), mappingID); err != nil {
			return result, fmt.Errorf("saving Calibre field baseline for mapping %d: %w", mappingID, err)
		}
	}
	return result, nil
}

// sourceBaselineValue renders one observed field as its baseline JSON value.
func sourceBaselineValue(source CalibreSourceFields, field string) json.RawMessage {
	switch field {
	case models.CalibreFieldAuthors:
		names := make([]string, 0, len(source.Authors))
		for _, author := range source.Authors {
			names = append(names, author.Name)
		}
		encoded, _ := json.Marshal(names)
		return encoded
	case models.CalibreFieldTags:
		encoded, _ := json.Marshal(source.Tags)
		return encoded
	case models.CalibreFieldRating:
		encoded, _ := json.Marshal(source.Rating)
		return encoded
	case models.CalibreFieldSeriesPosition:
		encoded, _ := json.Marshal(source.SeriesPosition)
		return encoded
	default:
		encoded, _ := json.Marshal(source.fieldValue(field))
		return encoded
	}
}

// baselineValue reads one field's stored source value; a missing key has no
// baseline, which is the legacy mapping's shape. A malformed value is an
// error, not an empty baseline: writing fields against a baseline the server
// cannot read would overwrite the catalog on guesswork.
func baselineValue(baseline map[string]json.RawMessage, field string) (string, bool, error) {
	raw, ok := baseline[field]
	if !ok {
		return "", false, nil
	}
	switch field {
	case models.CalibreFieldAuthors:
		var names []string
		if err := json.Unmarshal(raw, &names); err != nil {
			return "", true, fmt.Errorf("decoding Calibre baseline authors: %w", err)
		}
		// Author links carry no per-book order: the catalog derives the
		// display order from author sort names, so ownership compares the set.
		slices.Sort(names)
		return strings.Join(names, "\x00"), true, nil
	case models.CalibreFieldTags:
		var names []string
		if err := json.Unmarshal(raw, &names); err != nil {
			return "", true, fmt.Errorf("decoding Calibre baseline tags: %w", err)
		}
		// Tag links carry no per-book order, so ownership compares the set.
		slices.Sort(names)
		return strings.Join(names, "\x00"), true, nil
	case models.CalibreFieldRating, models.CalibreFieldSeriesPosition:
		var value *float64
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", true, fmt.Errorf("decoding Calibre baseline %s: %w", field, err)
		}
		if value == nil {
			return "", true, nil
		}
		return strconv.FormatFloat(*value, 'f', -1, 64), true, nil
	default:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", true, fmt.Errorf("decoding Calibre baseline %s: %w", field, err)
		}
		return value, true, nil
	}
}

// fieldValue renders one owned field's source value as its comparison and
// display string.
func (s CalibreSourceFields) fieldValue(field string) string {
	switch field {
	case models.CalibreFieldAuthors:
		names := make([]string, 0, len(s.Authors))
		for _, author := range s.Authors {
			names = append(names, author.Name)
		}
		slices.Sort(names)
		return strings.Join(names, "\x00")
	case models.CalibreFieldTags:
		names := sortedTagNames(s.Tags)
		return strings.Join(names, "\x00")
	case models.CalibreFieldRating:
		if s.Rating == nil {
			return ""
		}
		return strconv.FormatFloat(*s.Rating, 'f', -1, 64)
	case models.CalibreFieldSeriesPosition:
		if s.SeriesPosition == nil {
			return ""
		}
		return strconv.FormatFloat(*s.SeriesPosition, 'f', -1, 64)
	case models.CalibreFieldDescription:
		return s.Description
	case models.CalibreFieldLanguage:
		return s.Language
	case models.CalibreFieldPublisher:
		return s.Publisher
	case models.CalibreFieldSeries:
		return s.Series
	}
	return ""
}

// sortedTagNames renders a tag-name set in the deterministic compare order.
// Tag links carry no per-book order, so ownership compares the set; callers
// normalize (trim, dedupe) before storing, the way the import's tag links do.
func sortedTagNames(names []string) []string {
	sorted := make([]string, len(names))
	copy(sorted, names)
	slices.Sort(sorted)
	return sorted
}

// calibreCatalogFields holds the catalog-side values of the owned fields.
type calibreCatalogFields struct {
	description    string
	language       string
	rating         string
	publisher      string
	series         string
	seriesPosition string
	authors        []string
	tags           []string
}

func (c calibreCatalogFields) value(field string) string {
	switch field {
	case models.CalibreFieldAuthors:
		return strings.Join(c.authors, "\x00")
	case models.CalibreFieldTags:
		return strings.Join(c.tags, "\x00")
	case models.CalibreFieldRating:
		return c.rating
	case models.CalibreFieldSeriesPosition:
		return c.seriesPosition
	case models.CalibreFieldDescription:
		return c.description
	case models.CalibreFieldLanguage:
		return c.language
	case models.CalibreFieldPublisher:
		return c.publisher
	case models.CalibreFieldSeries:
		return c.series
	}
	return ""
}

// readMappedCatalogFields reads the catalog side of every owned field in one
// pass before any write, so ownership decisions see the pre-refresh state.
func (r *CalibreRepository) readMappedCatalogFields(ctx context.Context, tx *sql.Tx, bookID int64) (calibreCatalogFields, error) {
	var catalog calibreCatalogFields
	var rating, position sql.NullFloat64
	var publisher, series, description, language sql.NullString
	query := r.rewrite(`SELECT b.description, b.language, b.rating, p.name, s.name, b.series_position
		FROM books b
		LEFT JOIN publishers p ON p.id = b.publisher_id
		LEFT JOIN series s ON s.id = b.series_id
		WHERE b.id = ?`)
	//#nosec G701 -- book ID is passed as a bound parameter
	if err := tx.QueryRowContext(ctx, query, bookID).Scan(
		&description, &language, &rating, &publisher, &series, &position); err != nil {
		return catalog, fmt.Errorf("reading catalog fields for book %d: %w", bookID, err)
	}
	catalog.description, catalog.language = description.String, language.String
	if rating.Valid {
		catalog.rating = strconv.FormatFloat(rating.Float64, 'f', -1, 64)
	}
	if position.Valid {
		catalog.seriesPosition = strconv.FormatFloat(position.Float64, 'f', -1, 64)
	}
	catalog.publisher, catalog.series = publisher.String, series.String
	authors, err := r.readMappedCatalogAuthors(ctx, tx, bookID)
	if err != nil {
		return catalog, err
	}
	catalog.authors = authors
	tags, err := r.readMappedCatalogTags(ctx, tx, bookID)
	if err != nil {
		return catalog, err
	}
	catalog.tags = tags
	return catalog, nil
}

func (r *CalibreRepository) readMappedCatalogTags(ctx context.Context, tx *sql.Tx, bookID int64) ([]string, error) {
	query := r.rewrite(`SELECT t.name FROM book_tags bt JOIN tags t ON t.id = bt.tag_id
		WHERE bt.book_id = ?`)
	//#nosec G701 -- book ID is passed as a bound parameter
	rows, err := tx.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("reading catalog tags for book %d: %w", bookID, err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning catalog tags for book %d: %w", bookID, err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading catalog tags for book %d: %w", bookID, err)
	}
	// Tag links carry no per-book order: ownership compares the set.
	return sortedTagNames(names), nil
}

func (r *CalibreRepository) readMappedCatalogAuthors(ctx context.Context, tx *sql.Tx, bookID int64) ([]string, error) {
	query := r.rewrite(`SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id = ? AND ba.role = 'author'`)
	//#nosec G701 -- book ID is passed as a bound parameter
	rows, err := tx.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("reading catalog authors for book %d: %w", bookID, err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning catalog authors for book %d: %w", bookID, err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading catalog authors for book %d: %w", bookID, err)
	}
	// Author links carry no per-book order: the catalog derives the display
	// order from author sort names, so ownership compares the set.
	slices.Sort(names)
	return names, nil
}

// applyMappedField writes one refreshed field into the catalog. Series writes
// only the series reference — the position is its own owned field — and a
// removed publisher clears the reference instead of naming an empty row.
func (r *CalibreRepository) applyMappedField(ctx context.Context, tx *sql.Tx, bookID int64, field string, source CalibreSourceFields) error {
	books := NewBookRepository(r.db)
	switch field {
	case models.CalibreFieldDescription:
		return r.updateMappedBookColumn(ctx, tx, bookID, "description", source.Description)
	case models.CalibreFieldLanguage:
		return r.updateMappedBookColumn(ctx, tx, bookID, "language", source.Language)
	case models.CalibreFieldRating:
		var value any
		if source.Rating != nil {
			value = *source.Rating
		}
		return r.updateMappedBookColumn(ctx, tx, bookID, "rating", value)
	case models.CalibreFieldPublisher:
		if source.Publisher == "" {
			return r.updateMappedBookColumn(ctx, tx, bookID, "publisher_id", nil)
		}
		publisherID, err := books.UpsertPublisher(ctx, tx, source.Publisher)
		if err != nil {
			return err
		}
		return r.updateMappedBookColumn(ctx, tx, bookID, "publisher_id", publisherID)
	case models.CalibreFieldSeries:
		if source.Series == "" {
			return r.updateMappedBookColumn(ctx, tx, bookID, "series_id", nil)
		}
		seriesID, err := books.UpsertSeries(ctx, tx, source.Series, source.SeriesSort)
		if err != nil {
			return err
		}
		return r.updateMappedBookColumn(ctx, tx, bookID, "series_id", seriesID)
	case models.CalibreFieldSeriesPosition:
		var position any
		if source.SeriesPosition != nil {
			position = *source.SeriesPosition
		}
		return r.updateMappedBookColumn(ctx, tx, bookID, "series_position", position)
	case models.CalibreFieldAuthors:
		return r.replaceMappedBookAuthors(ctx, tx, bookID, source.Authors)
	case models.CalibreFieldTags:
		return r.replaceMappedBookTags(ctx, tx, bookID, source.Tags)
	}
	return fmt.Errorf("unknown Calibre field %q", field)
}

// replaceMappedBookTags swaps the book's tag links for the source set. The
// set arrives normalized by the service layer (trimmed, deduplicated), and
// this write re-checks the same rules so a defensive call cannot create
// blank or duplicate rows.
func (r *CalibreRepository) replaceMappedBookTags(ctx context.Context, tx *sql.Tx, bookID int64, tags []string) error {
	query := r.rewrite(`DELETE FROM book_tags WHERE book_id = ?`)
	//#nosec G701 -- book ID is passed as a bound parameter
	if _, err := tx.ExecContext(ctx, query, bookID); err != nil {
		return fmt.Errorf("clearing tag links for book %d: %w", bookID, err)
	}
	seen := make(map[string]struct{}, len(tags))
	for _, raw := range tags {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		tagID, err := r.findOrCreateCalibreTag(ctx, tx, name)
		if err != nil {
			return err
		}
		query := r.rewrite(`INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)`)
		//#nosec G701 -- link values are bound parameters
		if _, err := tx.ExecContext(ctx, query, bookID, tagID); err != nil {
			return fmt.Errorf("linking tag %d to book %d: %w", tagID, bookID, err)
		}
	}
	return nil
}

// findOrCreateCalibreTag resolves a tag row by exact name, creating one when
// no row exists yet — the same rule the import path applies through the tag
// repository, kept inside the refresh transaction.
func (r *CalibreRepository) findOrCreateCalibreTag(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	var tagID int64
	query := r.rewrite(`SELECT id FROM tags WHERE name = ? ORDER BY id LIMIT 1`)
	//#nosec G701 -- tag name is passed as a bound parameter
	err := tx.QueryRowContext(ctx, query, name).Scan(&tagID)
	if err == nil {
		return tagID, nil
	}
	if err != sql.ErrNoRows {
		return 0, fmt.Errorf("reading tag %q: %w", name, err)
	}
	insert := r.rewrite(`INSERT INTO tags (name) VALUES (?)`)
	//#nosec G701 -- tag name is a bound parameter
	if err := tx.QueryRowContext(ctx, insert+" RETURNING id", name).Scan(&tagID); err != nil {
		return 0, fmt.Errorf("creating tag %q: %w", name, err)
	}
	return tagID, nil
}

func (r *CalibreRepository) updateMappedBookColumn(ctx context.Context, tx *sql.Tx, bookID int64, column string, value any) error {
	return r.updateMappedBookColumns(ctx, tx, bookID, [][2]any{{column, value}})
}

// updateMappedBookColumns writes refreshed catalog columns plus updated_at in
// one statement. The column names come from the field switch above, never
// from caller input.
func (r *CalibreRepository) updateMappedBookColumns(ctx context.Context, tx *sql.Tx, bookID int64, assignments [][2]any) error {
	sets := make([]string, 0, len(assignments)+1)
	args := make([]any, 0, len(assignments)+1)
	for _, assignment := range assignments {
		sets = append(sets, assignment[0].(string)+" = ?")
		args = append(args, assignment[1])
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, models.Now(), bookID)
	query := r.rewrite(`UPDATE books SET ` + strings.Join(sets, ", ") + ` WHERE id = ?`)
	//#nosec G701 -- fixed columns with bound values and book ID
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("refreshing book %d fields: %w", bookID, err)
	}
	return nil
}

// replaceMappedBookAuthors swaps the book's author-role links for the source
// set, keeping each author's stored sort spelling on first creation.
func (r *CalibreRepository) replaceMappedBookAuthors(ctx context.Context, tx *sql.Tx, bookID int64, authors []CalibreSourceAuthor) error {
	query := r.rewrite(`DELETE FROM book_authors WHERE book_id = ? AND role = 'author'`)
	//#nosec G701 -- book ID is passed as a bound parameter
	if _, err := tx.ExecContext(ctx, query, bookID); err != nil {
		return fmt.Errorf("clearing author links for book %d: %w", bookID, err)
	}
	for _, author := range authors {
		name := strings.TrimSpace(author.Name)
		if name == "" {
			continue
		}
		authorID, err := r.findOrCreateCalibreAuthor(ctx, tx, name, author.Sort)
		if err != nil {
			return err
		}
		query := r.rewrite(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')`)
		//#nosec G701 -- link values are bound parameters
		if _, err := tx.ExecContext(ctx, query, bookID, authorID); err != nil {
			return fmt.Errorf("linking author %d to book %d: %w", authorID, bookID, err)
		}
	}
	return nil
}

// findOrCreateCalibreAuthor resolves an author row by exact name, creating
// one with the source sort spelling when no row exists yet.
func (r *CalibreRepository) findOrCreateCalibreAuthor(ctx context.Context, tx *sql.Tx, name, sortName string) (int64, error) {
	var authorID int64
	query := r.rewrite(`SELECT id FROM authors WHERE name = ? ORDER BY id LIMIT 1`)
	//#nosec G701 -- author name is passed as a bound parameter
	err := tx.QueryRowContext(ctx, query, name).Scan(&authorID)
	if err == nil {
		return authorID, nil
	}
	if err != sql.ErrNoRows {
		return 0, fmt.Errorf("reading author %q: %w", name, err)
	}
	insert := r.rewrite(`INSERT INTO authors (name, sort_name) VALUES (?, ?)`)
	//#nosec G701 -- author values are bound parameters
	if err := tx.QueryRowContext(ctx, insert+" RETURNING id", name, nullString(strings.TrimSpace(sortName))).Scan(&authorID); err != nil {
		return 0, fmt.Errorf("creating author %q: %w", name, err)
	}
	return authorID, nil
}
