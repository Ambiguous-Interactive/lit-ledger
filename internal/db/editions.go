package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// EditionsRepository provides CRUD operations for the cross-source-aware
// `editions` table. Added in PR-4 (Workstream 4c): editions now carry
// source_id / external_id / created_at columns so the dedupe path can fold
// a Calibre ebook and a LibraryThing paperback of the same work into a
// single Book row with two Editions.
//
// This repo is the canonical write path for editions: connectors and sync
// services MUST route edition writes through UpsertByBookSourceFormat rather
// than issuing ad-hoc INSERT statements. Raw inserts bypass the partial
// UNIQUE index editions_unique_bst and reintroduce the dual-write bug fixed
// in migration 021. See TestOnlyEditionsRepositoryInsertsEditions
// (editions_write_contract_test.go) for the CI guardrail.
//
// Format canonicalization contract (migration 022). On write the repo
// normalizes `format` through the canonical expression
//
//	COALESCE(NULLIF(TRIM(format), ''), 'other')
//
// so empty, whitespace-only, or NULL input canonicalizes to the
// sentinel "other". The partial UNIQUE index editions_unique_bst uses
// the identical expression, so a legacy NULL-format row and a new
// "other" row collide on the index instead of producing duplicates.
// Other invariants:
//
//   - `is_physical` is immutable-at-first-write like `external_id` and
//     `created_at`: UpsertByBookSourceFormat does NOT overwrite the stored
//     value on a hit. Callers that genuinely need to flip the bit must
//     issue a targeted UPDATE (and are subject to the repo-walk contract
//     test, which allows only is_physical/created_at updates outside the
//     three-column UNIQUE set).
//   - Create is a strict INSERT that enforces the same canonicalization
//     and also requires a non-empty source_id. It is NOT an alternative
//     write path that can bypass the UNIQUE-index constraint: it will
//     fail with a duplicate-key error if a conflicting row already
//     exists. UpsertByBookSourceFormat remains the only idempotent path.
type EditionsRepository struct {
	db *DB
}

// NewEditionsRepository returns an EditionsRepository backed by the given DB.
func NewEditionsRepository(db *DB) *EditionsRepository {
	return &EditionsRepository{db: db}
}

// Create inserts a new edition row and returns its id. The CreatedAt field
// is stamped to now when the caller passes a zero-value UnixTime; empty or
// whitespace-only format canonicalizes to "other" (matching the partial
// UNIQUE index expression from migration 022).
//
// Create enforces the same source_id guard as UpsertByBookSourceFormat:
// an empty or whitespace-only source_id is rejected with a validation
// error. This closes the historical loophole where a caller could bypass
// the idempotency contract by writing directly via Create. If the write
// collides with an existing (book_id, source_id, format) tuple, Create
// returns the underlying UNIQUE-constraint error — callers that want
// upsert semantics must use UpsertByBookSourceFormat.
//
// Create uses `INSERT ... RETURNING id` rather than `LastInsertId` so the
// same statement works under both SQLite (RETURNING since 3.35) and
// Postgres via lib/pq (which does not implement LastInsertId).
func (r *EditionsRepository) Create(ctx context.Context, e *models.Edition) (int64, error) {
	if strings.TrimSpace(e.SourceID) == "" {
		return 0, errors.New("create edition: source_id must not be empty")
	}
	if e.CreatedAt == nil || e.CreatedAt.Time.IsZero() {
		now := models.Now()
		e.CreatedAt = &now
	}
	format := canonicalEditionFormat(e.Format)
	// editions intentionally treats whitespace-only ExternalID as NULL; nullString would store "  ".
	var external any
	if strings.TrimSpace(e.ExternalID) != "" {
		external = e.ExternalID
	}

	isPhys := int64(0)
	if e.IsPhysical {
		isPhys = 1
	}

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; edition fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		e.BookID, e.SourceID, isPhys, format, external, e.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting edition: %w", err)
	}
	e.ID = id
	e.Format = format
	return id, nil
}

// createUploadEdition records an explicitly distinct EPUB. Its provenance is
// the storage asset row, so it has no source connector identity to deduplicate.
func (r *EditionsRepository) createUploadEdition(ctx context.Context, tx *sql.Tx, bookID int64, at models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO editions (book_id, is_physical, format, created_at)
		VALUES (?, 0, 'epub', ?) RETURNING id`)
	var editionID int64
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound book ID and timestamp
	if err := tx.QueryRowContext(ctx, query, bookID, at).Scan(&editionID); err != nil {
		return 0, fmt.Errorf("creating reviewed EPUB edition: %w", err)
	}
	return editionID, nil
}

// canonicalEditionFormat normalizes a caller-supplied format string to
// the sentinel "other" when empty or whitespace-only. This matches the
// partial-UNIQUE-index expression
//
//	COALESCE(NULLIF(TRIM(format), ''), 'other')
//
// introduced by migration 022 so a new upsert cannot produce a
// free-standing row next to a legacy NULL/empty-format row.
func canonicalEditionFormat(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "other"
	}
	return trimmed
}

// UpsertByBookSourceFormat inserts an edition or leaves the existing row
// alone when a matching (book_id, source_id, canonical-format) tuple
// exists, where canonical-format is
//
//	COALESCE(NULLIF(TRIM(format), ''), 'other')
//
// — i.e. empty / whitespace-only / NULL format all map to the sentinel
// "other" for comparison. This expression mirrors migration 022's
// partial UNIQUE index so new writes cannot create a free-standing row
// next to a legacy NULL/empty-format row.
//
// Uses portable `INSERT ... ON CONFLICT (...) WHERE source_id IS NOT NULL
// DO NOTHING RETURNING id` to eliminate the common TOCTOU race where
// concurrent callers both observe no row and then collide on INSERT. The
// conflict target restates migration 022's partial UNIQUE index
// expression (and its WHERE predicate) so both SQLite (≥ 3.24 for
// ON CONFLICT, ≥ 3.35 for RETURNING) and Postgres can infer the partial
// index. On conflict the RETURNING row is suppressed (documented behavior
// of `DO NOTHING` in both engines), so a fallback `SELECT id FROM
// editions WHERE ...` resolves the existing id. The fallback SELECT after
// a no-op upsert may still fail if a concurrent DELETE removes the row
// between the two statements; this is acceptable because re-sync paths
// that DELETE + re-INSERT should not run concurrently.
// Returns the id of the resulting row (existing or newly-inserted).
//
// If an existing row is found, ExternalID, CreatedAt, AND IsPhysical on
// the input are NOT propagated to the stored row — edition identity is
// fixed at first write. In particular, once a (book_id, source_id,
// format) edition exists with is_physical=true, a subsequent upsert with
// is_physical=false will NOT flip the stored value. Callers that need to
// refresh external_id or change is_physical must issue a direct UPDATE;
// UpsertByBookSourceFormat's contract is "resolve to a stable id", not
// "merge metadata".
func (r *EditionsRepository) UpsertByBookSourceFormat(ctx context.Context, e *models.Edition) (int64, error) {
	return r.upsertByBookSourceFormat(ctx, e, r.db.Writer(), r.db.Reader())
}

type editionQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *EditionsRepository) upsertByBookSourceFormat(ctx context.Context, e *models.Edition, writer, reader editionQueryer) (int64, error) {
	if strings.TrimSpace(e.SourceID) == "" {
		return 0, errors.New("upsert edition: source_id must not be empty")
	}
	format := canonicalEditionFormat(e.Format)

	if e.CreatedAt == nil || e.CreatedAt.Time.IsZero() {
		now := models.Now()
		e.CreatedAt = &now
	}
	// editions intentionally treats whitespace-only ExternalID as NULL; nullString would store "  ".
	var external any
	if strings.TrimSpace(e.ExternalID) != "" {
		external = e.ExternalID
	}
	isPhys := int64(0)
	if e.IsPhysical {
		isPhys = 1
	}

	insertQuery := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ` + r.db.Dialect().OnConflictDoNothing(" (book_id, source_id, COALESCE(NULLIF(TRIM(format), ''), 'other')) WHERE source_id IS NOT NULL") + `
		 RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; edition fields are still bound as parameters
	err := writer.QueryRowContext(ctx,
		insertQuery,
		e.BookID, e.SourceID, isPhys, format, external, e.CreatedAt,
	).Scan(&id)

	e.Format = format

	if err == nil {
		e.ID = id
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("upsert edition insert: %w", err)
	}

	// Row already existed; the ON CONFLICT DO NOTHING branch fires and
	// suppresses the RETURNING row. Resolve the existing id with the same
	// canonicalization expression as migration 022's partial UNIQUE index
	// so a legacy NULL/empty-format row resolves to its canonicalized
	// equivalent.
	selectQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id FROM editions
		  WHERE book_id = ? AND source_id = ?
		    AND COALESCE(NULLIF(TRIM(format), ''), 'other') = ?
		  LIMIT 1`)
	var existingID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; edition coordinates are still bound as parameters
	err = reader.QueryRowContext(ctx,
		selectQuery,
		e.BookID, e.SourceID, format,
	).Scan(&existingID)
	if err != nil {
		return 0, fmt.Errorf("looking up existing edition: %w", err)
	}
	e.ID = existingID
	return existingID, nil
}

// ListByBookID returns every edition attached to a book, ordered by
// created_at then id for stable output. Legacy rows with NULL created_at
// sort first.
//
// The explicit `NULLS FIRST` clause is required for portability: SQLite
// defaults to NULLS-FIRST in ASC ordering while Postgres defaults to
// NULLS-LAST. Both engines support the explicit clause (SQLite ≥ 3.30,
// October 2019; all supported Postgres versions), so naming it keeps the
// "Legacy rows with NULL created_at sort first" docstring contract honest
// under both dialects.
func (r *EditionsRepository) ListByBookID(ctx context.Context, bookID int64) ([]models.Edition, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, source_id, is_physical, format, external_id, created_at
		   FROM editions
		  WHERE book_id = ?
		  ORDER BY created_at ASC NULLS FIRST, id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing editions for book %d: %w", bookID, err)
	}
	defer rows.Close()

	var out []models.Edition
	for rows.Next() {
		var e models.Edition
		var srcID, external, format sql.NullString
		var createdAt sql.NullInt64
		var isPhys int64
		if err := rows.Scan(&e.ID, &e.BookID, &srcID, &isPhys, &format, &external, &createdAt); err != nil {
			return nil, fmt.Errorf("scanning edition row: %w", err)
		}
		e.IsPhysical = isPhys == 1
		if srcID.Valid {
			e.SourceID = srcID.String
		}
		if external.Valid {
			e.ExternalID = external.String
		}
		if format.Valid {
			e.Format = format.String
		}
		if createdAt.Valid {
			t := models.UnixTime{}
			if err := t.Scan(createdAt.Int64); err == nil {
				e.CreatedAt = &t
			}
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating edition rows: %w", err)
	}
	return out, nil
}

// DeleteByBookAndSource removes every edition belonging to a book that was
// produced by a given source. Used by re-sync paths that want to wipe the
// source's prior contribution before re-writing it. Returns the number of
// rows deleted.
func (r *EditionsRepository) DeleteByBookAndSource(ctx context.Context, bookID int64, sourceID string) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`DELETE FROM editions WHERE book_id = ? AND source_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id and source id are still bound as parameters
	res, err := r.db.Writer().ExecContext(ctx, query, bookID, sourceID)
	if err != nil {
		return 0, fmt.Errorf("deleting editions for book %d source %q: %w", bookID, sourceID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}
