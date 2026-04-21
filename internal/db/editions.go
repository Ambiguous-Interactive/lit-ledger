package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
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
// returns the underlying SQLite UNIQUE-constraint error — callers that
// want upsert semantics must use UpsertByBookSourceFormat.
func (r *EditionsRepository) Create(ctx context.Context, e *models.Edition) (int64, error) {
	if strings.TrimSpace(e.SourceID) == "" {
		return 0, errors.New("create edition: source_id must not be empty")
	}
	if e.CreatedAt == nil || e.CreatedAt.Time.IsZero() {
		now := models.Now()
		e.CreatedAt = &now
	}
	format := canonicalEditionFormat(e.Format)
	var external any
	if strings.TrimSpace(e.ExternalID) != "" {
		external = e.ExternalID
	}

	isPhys := int64(0)
	if e.IsPhysical {
		isPhys = 1
	}

	res, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		e.BookID, e.SourceID, isPhys, format, external, e.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting edition: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("edition LastInsertId: %w", err)
	}
	e.ID = id
	e.Format = format
	return id, nil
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
// Uses INSERT OR IGNORE to eliminate the common TOCTOU race where
// concurrent callers both observe no row and then collide on INSERT.
// The fallback SELECT after a no-op INSERT OR IGNORE may still fail
// if a concurrent DELETE removes the row between the two statements;
// this is acceptable because re-sync paths that DELETE + re-INSERT
// should not run concurrently.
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
	if strings.TrimSpace(e.SourceID) == "" {
		return 0, errors.New("upsert edition: source_id must not be empty")
	}
	format := canonicalEditionFormat(e.Format)

	if e.CreatedAt == nil || e.CreatedAt.Time.IsZero() {
		now := models.Now()
		e.CreatedAt = &now
	}
	var external any
	if strings.TrimSpace(e.ExternalID) != "" {
		external = e.ExternalID
	}
	isPhys := int64(0)
	if e.IsPhysical {
		isPhys = 1
	}

	res, err := r.db.Writer().ExecContext(ctx,
		`INSERT OR IGNORE INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		e.BookID, e.SourceID, isPhys, format, external, e.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("upsert edition insert-or-ignore: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("upsert edition rows affected: %w", err)
	}

	e.Format = format

	if affected > 0 {
		id, err := res.LastInsertId()
		if err != nil {
			return 0, fmt.Errorf("upsert edition LastInsertId: %w", err)
		}
		e.ID = id
		return id, nil
	}

	// Row already existed; fetch its id. Use the same canonicalization
	// expression as migration 022's partial UNIQUE index so a legacy
	// NULL/empty-format row resolves to its canonicalized equivalent.
	var existingID int64
	err = r.db.Reader().QueryRowContext(ctx,
		`SELECT id FROM editions
		  WHERE book_id = ? AND source_id = ?
		    AND COALESCE(NULLIF(TRIM(format), ''), 'other') = ?
		  LIMIT 1`,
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
func (r *EditionsRepository) ListByBookID(ctx context.Context, bookID int64) ([]models.Edition, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, book_id, source_id, is_physical, format, external_id, created_at
		   FROM editions
		  WHERE book_id = ?
		  ORDER BY created_at ASC, id ASC`,
		bookID,
	)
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
	res, err := r.db.Writer().ExecContext(ctx,
		`DELETE FROM editions WHERE book_id = ? AND source_id = ?`,
		bookID, sourceID,
	)
	if err != nil {
		return 0, fmt.Errorf("deleting editions for book %d source %q: %w", bookID, sourceID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}
