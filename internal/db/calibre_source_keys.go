package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"path/filepath"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
)

const (
	calibreFileKeyPrefix        = "calibre-file:"
	pendingCalibreFileKeyPrefix = "calibre-file-pending:"
)

// CalibreFileWorkKey returns the work key for completed exact-file evidence.
func CalibreFileWorkKey(hash string) string {
	return calibreFileKeyPrefix + hash
}

// PendingCalibreFileWorkKey reserves a source-specific file key until a sync verifies it.
func PendingCalibreFileWorkKey(hash, sourceKey string) string {
	return pendingCalibreFileKeyPrefix + sourceKey + ":" + hash
}

// NormalizeCalibreSourceRoot puts stored and observed root paths into the
// same form when deriving Calibre source keys.
func NormalizeCalibreSourceRoot(root string) (string, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolving Calibre library root: %w", err)
	}
	return pathutil.NormalizeKey(absolute), nil
}

// CalibreSourceKey hashes the normalized root and source row identity. Legacy
// source rows without UUIDs require additional metadata to distinguish reuse.
func CalibreSourceKey(root string, calibreBookID int64, uuid string, legacyFields ...string) string {
	identity := fmt.Appendf(nil, "%q %d %q", root, calibreBookID, uuid)
	if uuid == "" {
		identity = fmt.Appendf(identity, " %q", legacyFields)
	}
	return fmt.Sprintf("calibre-source:%x", sha256.Sum256(identity))
}

func calibreSourceKeyInsert(d dialect.Dialect) string {
	return d.RewritePlaceholders(`INSERT INTO calibre_source_keys (library_id, source_key, book_id) VALUES (?, ?, ?)` +
		d.OnConflictDoNothing(" (library_id, source_key)"))
}

func insertCalibreSourceKey(ctx context.Context, writer execer, query string, libraryID, bookID int64, sourceKey string) (bool, error) {
	//#nosec G701 -- repository SQL uses bound owner, source key, and book ID
	result, err := writer.ExecContext(ctx, query, libraryID, sourceKey, bookID)
	if err != nil {
		return false, fmt.Errorf("binding Calibre source key: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("counting Calibre source bindings: %w", err)
	}
	return count > 0, nil
}

// FindByCalibreSourceKey retrieves the book bound to a Calibre source in its
// owner library. The binding survives removal of the Calibre registration.
func (r *BookRepository) FindByCalibreSourceKey(ctx context.Context, libraryID int64, sourceKey string) (*models.Book, error) {
	query := r.rewrite(`SELECT ` + bookSelectColumnsAliased + `
		FROM calibre_source_keys k
		JOIN books b ON b.id = k.book_id AND b.library_id = k.library_id
		WHERE k.library_id = ? AND k.source_key = ?`)
	//#nosec G701 -- owner and source key are bound parameters
	return scanBook(r.db.Reader().QueryRowContext(ctx, query, libraryID, sourceKey))
}

// BindCalibreSourceKey records a source for an already matched book and fills
// missing author and tag links together. Existing links and bindings win.
func (r *BookRepository) BindCalibreSourceKey(ctx context.Context, libraryID, bookID int64, sourceKey string, authorIDs, tagIDs []int64) (bool, error) {
	return withSerializableTx(ctx, r.db.Writer(), "Calibre source binding", func(tx *sql.Tx) (bool, error) {
		inserted, err := insertCalibreSourceKey(ctx, tx, calibreSourceKeyInsert(r.db.Dialect()), libraryID, bookID, sourceKey)
		if err != nil || !inserted || (len(authorIDs) == 0 && len(tagIDs) == 0) {
			return inserted, err
		}
		query := r.rewrite(`SELECT
			EXISTS (SELECT 1 FROM book_authors WHERE book_id = ? AND role = 'author'),
			EXISTS (SELECT 1 FROM book_tags WHERE book_id = ?)`)
		var hasAuthors, hasTags bool
		//#nosec G701 -- book IDs are bound parameters
		if err := tx.QueryRowContext(ctx, query, bookID, bookID).Scan(&hasAuthors, &hasTags); err != nil {
			return false, fmt.Errorf("checking Calibre book relationships: %w", err)
		}
		if !hasAuthors {
			if err := r.insertBookAuthorLinks(ctx, tx, bookID, authorIDs); err != nil {
				return false, err
			}
		}
		if !hasTags {
			if err := r.insertBookTagLinks(ctx, tx, bookID, tagIDs); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// CreateCalibreImport saves a book with its initial author and tag links, work
// key, and persistent source binding. A failed link or competing key rolls
// back the new book.
func (r *BookRepository) CreateCalibreImport(ctx context.Context, book *models.Book, workKey, sourceKey string, authorIDs, tagIDs []int64) (*models.Book, error) {
	return withSerializableTx(ctx, r.db.Writer(), "Calibre import identity", func(tx *sql.Tx) (*models.Book, error) {
		candidate := *book
		id, err := r.CreateInTx(ctx, tx, &candidate)
		if err != nil {
			return nil, err
		}
		if err := r.setWorkKey(ctx, tx, id, workKey); err != nil {
			if IsUniqueConstraintErr(err) {
				return nil, fmt.Errorf("%w: %w", ErrDuplicate, err)
			}
			return nil, err
		}
		inserted, err := insertCalibreSourceKey(ctx, tx, calibreSourceKeyInsert(r.db.Dialect()), candidate.LibraryID, id, sourceKey)
		if err != nil {
			return nil, err
		}
		if !inserted {
			return nil, fmt.Errorf("reserving Calibre source key: %w", ErrDuplicate)
		}
		if err := r.insertBookAuthorLinks(ctx, tx, id, authorIDs); err != nil {
			return nil, err
		}
		if err := r.insertBookTagLinks(ctx, tx, id, tagIDs); err != nil {
			return nil, err
		}
		return &candidate, nil
	})
}

func (r *CalibreRepository) archiveVerifiedSourceKeys(ctx context.Context, tx *sql.Tx, libraryID int64) error {
	query := r.rewrite(`SELECT b.library_id, b.id, m.calibre_book_id, m.asset_root, m.source_book_uuid
		FROM calibre_book_mappings m
		JOIN calibre_libraries l ON l.id = m.library_id
		JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
		WHERE m.library_id = ? AND m.asset_root <> '' AND m.source_book_uuid <> ''`)
	//#nosec G701 -- Calibre registration ID is a bound parameter
	rows, err := tx.QueryContext(ctx, query, libraryID)
	if err != nil {
		return fmt.Errorf("reading verified Calibre sources: %w", err)
	}
	defer rows.Close()

	type sourceBinding struct {
		libraryID int64
		bookID    int64
		key       string
	}
	var bindings []sourceBinding
	for rows.Next() {
		var binding sourceBinding
		var calibreBookID int64
		var root, uuid string
		if err := rows.Scan(&binding.libraryID, &binding.bookID, &calibreBookID, &root, &uuid); err != nil {
			return fmt.Errorf("scanning verified Calibre source: %w", err)
		}
		normalizedRoot, err := NormalizeCalibreSourceRoot(root)
		if err != nil {
			return err
		}
		binding.key = CalibreSourceKey(normalizedRoot, calibreBookID, uuid)
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading verified Calibre sources: %w", err)
	}

	insert := calibreSourceKeyInsert(r.db.Dialect())
	for _, binding := range bindings {
		if _, err := insertCalibreSourceKey(ctx, tx, insert, binding.libraryID, binding.bookID, binding.key); err != nil {
			return err
		}
	}
	return nil
}
