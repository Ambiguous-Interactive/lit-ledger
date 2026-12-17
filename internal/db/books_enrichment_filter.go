package db

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ListBookIDsForEnrichmentFilter resolves a bulk-enrichment filter to a
// stable, sorted list of book ids that match, CONSTRAINED to libraryID. The
// filter is the wire shape from the API and is resolved here (not in the
// worker) so a book added AFTER enqueue cannot be surprise-included.
//
// libraryID scopes every path (explicit BookIDs AND composite filter) to a
// single library. The shared default library also includes legacy rows whose
// stored library_id is 0, matching the read-side authorization compatibility
// boundary. This keeps a bulk job — which MUTATES book metadata — from
// reaching books outside the caller's authorized library: an explicit id from
// another library is silently dropped (intersection), and the composite filter
// never matches out-of-library rows. libraryID must be positive; the service
// resolves the caller's authorized target (defaulting to the shared default
// library) before calling.
//
// Filter semantics:
//   - MediaType / Source are exact-match filters (single value, not list);
//     empty means no filter on that axis.
//   - AuthorContains / TitleContains are case-insensitive substring filters.
//     Empty means no filter.
//   - Missing is a list of EnrichmentMissing* tokens; the book matches when
//     ANY of the listed fields is empty (logical OR within the missing
//     dimension; ANDed against the other dimensions).
//
// Lives in books_enrichment_filter.go (not books.go) so the bulk-job
// concern stays out of the per-book CRUD surface.
func (r *BookRepository) ListBookIDsForEnrichmentFilter(ctx context.Context, filter models.EnrichmentFilter, libraryID int64) ([]int64, error) {
	if err := requirePositiveLibraryID("enrichment filter", libraryID); err != nil {
		return nil, err
	}
	if len(filter.BookIDs) > 0 {
		explicitIDs := normalizedEnrichmentBookIDs(filter.BookIDs)
		if len(explicitIDs) == 0 {
			return []int64{}, nil
		}

		ids := make([]int64, 0, len(explicitIDs))
		if err := forEachInt64Batch(explicitIDs, func(batch []int64) error {
			placeholders, args := int64InClauseArgs(batch)
			// The library constraint is applied in Go (filtering the scanned
			// rows) rather than as an extra bound parameter so the
			// int64InClauseArgs output flows UNMODIFIED into QueryContext — the
			// batch-helper contract requires the placeholders/args pair to reach
			// the query in lockstep (TestBatchRepositoryMethodsUseSharedBatchHelper).
			// This is not a fetch-all-then-filter scan: the result set is bounded
			// by the caller's explicit id list (and the per-chunk IN clause), and
			// an id outside the library is dropped, so a caller cannot enrich a
			// book in a library they are not authorized for.
			query := r.rewrite("SELECT b.id, b.library_id FROM books b WHERE b.id IN (" + placeholders + ") ORDER BY b.id ASC")

			//#nosec G701 -- query is built from a normalized placeholder list and routed through the fixed dialect rewriter; IDs are still bound as parameters
			rows, err := r.db.Reader().QueryContext(ctx, query, args...)
			if err != nil {
				return fmt.Errorf("enrichment filter: list explicit ids: %w", err)
			}
			defer rows.Close()

			for rows.Next() {
				var id, rowLibraryID int64
				if err := rows.Scan(&id, &rowLibraryID); err != nil {
					return fmt.Errorf("enrichment filter: scan explicit id: %w", err)
				}
				if models.NormalizeLibraryIDForRead(rowLibraryID) != libraryID {
					continue
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				return fmt.Errorf("enrichment filter: iterate explicit ids: %w", err)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids, nil
	}

	// The library constraint is always the first condition, so even an
	// otherwise-empty filter resolves to "every book in THIS library" rather
	// than every book server-wide. conditions and args are kept in lockstep
	// (positional binding), so the library arg is prepended here alongside its
	// condition.
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", libraryID)
	conditions := []string{strings.TrimPrefix(libraryWhere, " AND ")}
	args := append([]any{}, libraryArgs...)
	var fromClause strings.Builder
	fromClause.WriteString(" FROM books b")

	joinAuthor := false
	if strings.TrimSpace(filter.AuthorContains) != "" {
		joinAuthor = true
	}
	if joinAuthor {
		fromClause.WriteString(
			" LEFT JOIN book_authors ba ON ba.book_id = b.id" +
				" LEFT JOIN authors a ON a.id = ba.author_id")
	}

	if mt := strings.TrimSpace(filter.MediaType); mt != "" {
		conditions = append(conditions, "b.media_type = ?")
		args = append(args, mt)
	}
	if src := strings.TrimSpace(filter.Source); src != "" {
		conditions = append(conditions, "b.source = ?")
		args = append(args, src)
	}
	if title := strings.TrimSpace(filter.TitleContains); title != "" {
		conditions = append(conditions, "LOWER(b.title) LIKE LOWER(?)")
		args = append(args, "%"+escapeLike(title)+"%")
	}
	if joinAuthor {
		conditions = append(conditions, "LOWER(a.name) LIKE LOWER(?)")
		args = append(args, "%"+escapeLike(strings.TrimSpace(filter.AuthorContains))+"%")
	}

	if len(filter.Missing) > 0 {
		missingClauses := make([]string, 0, len(filter.Missing))
		for _, m := range filter.Missing {
			switch m {
			case models.EnrichmentMissingCover:
				// Both path and url empty/null counts as missing.
				missingClauses = append(missingClauses,
					"(COALESCE(b.cover_image_path,'') = '' AND COALESCE(b.cover_image_url,'') = '')")
			case models.EnrichmentMissingDescription:
				missingClauses = append(missingClauses,
					"COALESCE(b.description,'') = ''")
			case models.EnrichmentMissingPageCount:
				missingClauses = append(missingClauses,
					"COALESCE(b.page_count, 0) = 0")
			case models.EnrichmentMissingPublicationDate:
				missingClauses = append(missingClauses,
					"COALESCE(b.publication_date,'') = ''")
			default:
				return nil, fmt.Errorf("unknown missing field %q", m)
			}
		}
		if len(missingClauses) > 0 {
			conditions = append(conditions, "("+strings.Join(missingClauses, " OR ")+")")
		}
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	// SELECT DISTINCT defends against the author join multiplying rows
	// when a book has multiple authors that all match the filter.
	query := r.rewrite("SELECT DISTINCT b.id" + fromClause.String() + whereClause + " ORDER BY b.id ASC")

	//#nosec G701 -- query is built from repository-owned fragments and routed through the fixed dialect rewriter; filter values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("enrichment filter: list ids: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("enrichment filter: scan id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("enrichment filter: iterate ids: %w", err)
	}
	return ids, nil
}

// escapeLike neutralises the SQL LIKE wildcard characters so a
// user-supplied substring is treated as literal text rather than a
// pattern. SQLite's LIKE supports an ESCAPE clause but the calling
// query would need the matching ESCAPE token to teach SQLite to
// recognise it; rather than thread that through every call site, we
// substitute the wildcards in-value with a single space so the
// substring still matches reasonably. Operationally a search for
// "10%" is a rounding-error case; flattening the wildcards to spaces
// degrades gracefully without smuggling pattern-language semantics
// into a substring filter. (Note: this is substitution, NOT escaping
// in the SQL sense — the comment used to say "escape" while the code
// substituted; the function keeps its historical name for caller
// compatibility.)
func escapeLike(s string) string {
	r := strings.NewReplacer("%", " ", "_", " ")
	return r.Replace(s)
}

// normalizedEnrichmentBookIDs deduplicates, removes non-positive values,
// and returns ids in ascending order for deterministic query planning and
// response ordering.
func normalizedEnrichmentBookIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
