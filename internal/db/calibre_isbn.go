package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CalibreISBNObservation carries a validated ISBN and the evidence linking
// its source to the catalog book.
type CalibreISBNObservation struct {
	Root, UUID, SourceKey, SourceTitle, CatalogDate, ISBN13 string
	FileHash                                                *string
	SameKnownYear                                           bool
}

// CreateBookMappingWithISBN commits a new Calibre mapping and any eligible
// catalog ISBN together so retries can safely finish publishing the mapping.
func (r *CalibreRepository) CreateBookMappingWithISBN(ctx context.Context, mapping *models.CalibreBookMapping, observation CalibreISBNObservation) error {
	return r.createBookMappingWithEvidence(ctx, mapping, observation, "", nil)
}

// CreateRecoveredLegacyBookMapping restores only independently verified files
// from a retained legacy source. The mapping and those files commit together.
func (r *CalibreRepository) CreateRecoveredLegacyBookMapping(ctx context.Context, mapping *models.CalibreBookMapping, observation CalibreISBNObservation, root string, formats []CalibreFormatAsset) error {
	return r.createBookMappingWithEvidence(ctx, mapping, observation, root, formats)
}

func (r *CalibreRepository) createBookMappingWithEvidence(ctx context.Context, mapping *models.CalibreBookMapping, observation CalibreISBNObservation, root string, formats []CalibreFormatAsset) error {
	if observation.ISBN13 == "" && len(formats) == 0 {
		_, err := r.CreateBookMapping(ctx, mapping)
		return err
	}
	if mapping.LastSyncAt.Time.IsZero() {
		mapping.LastSyncAt = models.Now()
	}
	id, err := withSerializableTx(ctx, r.db.Writer(), "Calibre mapping with source evidence", func(tx *sql.Tx) (int64, error) {
		id, err := r.insertBookMapping(ctx, tx, mapping)
		if err != nil {
			return 0, err
		}
		if observation.ISBN13 != "" {
			if _, err := r.fillMappedISBN(ctx, tx, id, observation, true); err != nil {
				return 0, err
			}
		}
		if len(formats) > 0 {
			state := calibreMappedBook{calibreMappedTitle: calibreMappedTitle{bookID: mapping.BookID, calibreID: mapping.CalibreBookID}}
			if _, err := r.refreshMappedAssets(ctx, tx, id, root, state, "", formats); err != nil {
				return 0, err
			}
		}
		return id, nil
	})
	if err != nil {
		return err
	}
	mapping.ID = id
	return nil
}

// FillMappedISBN records an ISBN for a verified source on a book without
// existing ISBNs and reports whether it added the identifier. Historic mappings
// need corroboration because earlier title matching could join distinct works.
func (r *CalibreRepository) FillMappedISBN(ctx context.Context, mappingID int64, observation CalibreISBNObservation) (bool, error) {
	if observation.ISBN13 == "" {
		return false, nil
	}
	return withSerializableTx(ctx, r.db.Writer(), "Calibre ISBN fill", func(tx *sql.Tx) (bool, error) {
		return r.fillMappedISBN(ctx, tx, mappingID, observation, false)
	})
}

func (r *CalibreRepository) fillMappedISBN(ctx context.Context, tx *sql.Tx, mappingID int64, observation CalibreISBNObservation, newMapping bool) (bool, error) {
	var fileWorkKey, pendingFileWorkKey sql.NullString
	if observation.FileHash != nil {
		fileWorkKey = sql.NullString{String: CalibreFileWorkKey(*observation.FileHash), Valid: true}
		pendingFileWorkKey = sql.NullString{String: PendingCalibreFileWorkKey(*observation.FileHash, observation.SourceKey), Valid: true}
	}
	query := r.rewrite(`SELECT b.id, m.library_id, m.calibre_book_id,
		EXISTS (SELECT 1 FROM calibre_source_keys k
			WHERE k.library_id = b.library_id AND k.book_id = b.id AND k.source_key = ?),
		b.title = ?, COALESCE(b.work_key IN (?, ?, ?), FALSE)
		FROM calibre_book_mappings m
		JOIN calibre_libraries l ON l.id = m.library_id
		JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
		WHERE m.id = ? AND l.library_path = ? AND m.source_book_uuid = ?
			AND COALESCE(b.publication_date, '') = ?
			AND NOT EXISTS (SELECT 1 FROM identifiers i WHERE i.book_id = b.id
				AND i.type IN ('isbn10', 'isbn13'))
			AND (b.work_key IN (?, ?) OR (
				NOT EXISTS (SELECT 1 FROM calibre_book_mappings other
					WHERE other.book_id = b.id AND other.id <> m.id)
				AND NOT EXISTS (SELECT 1 FROM calibre_source_keys other
					WHERE other.book_id = b.id AND other.library_id = b.library_id AND other.source_key <> ?)))`)
	var bookID, libraryID, calibreBookID int64
	var bound, titleMatches, workKeyMatches bool
	isbnWorkKey := "isbn:" + observation.ISBN13
	//#nosec G701 -- source coordinates and catalog evidence are bound parameters
	err := tx.QueryRowContext(ctx, query, observation.SourceKey, observation.SourceTitle,
		fileWorkKey, pendingFileWorkKey, isbnWorkKey,
		mappingID, observation.Root, observation.UUID, observation.CatalogDate, fileWorkKey, pendingFileWorkKey, observation.SourceKey).
		Scan(&bookID, &libraryID, &calibreBookID, &bound, &titleMatches, &workKeyMatches)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking catalog binding for Calibre ISBN: %w", err)
	}
	if !bound && !(observation.SameKnownYear && titleMatches) {
		return false, nil
	}
	// A UUID-less binding needs a catalog work key anchored to the
	// ISBN or bytes. An archived source key can survive ID reuse and
	// be followed by completed snapshots of the replacement.
	if observation.UUID == "" && (newMapping || bound) && !workKeyMatches {
		return false, nil
	}
	if !newMapping && (observation.UUID == "" || !bound) {
		verified, err := r.matchesOriginalCalibreISBNFile(ctx, tx, libraryID, calibreBookID, bookID, observation.FileHash)
		if err != nil || !verified {
			return false, err
		}
	}
	query = r.rewrite(`INSERT INTO identifiers (book_id, type, value) VALUES (?, 'isbn13', ?)`)
	//#nosec G701 -- book ID and ISBN are bound parameters
	if _, err := tx.ExecContext(ctx, query, bookID, observation.ISBN13); err != nil {
		return false, fmt.Errorf("recording Calibre ISBN for book %d: %w", bookID, err)
	}
	return true, nil
}

func (r *CalibreRepository) matchesOriginalCalibreISBNFile(ctx context.Context, tx *sql.Tx, libraryID, calibreBookID, bookID int64, observed *string) (bool, error) {
	if observed == nil || *observed == emptyCalibreFileHash {
		return false, nil
	}
	// Later snapshots can include a replacement with the same UUID-less ID.
	query := r.rewrite(`SELECT CASE WHEN ` + verifiedCalibreRepresentativeSQL + ` THEN p.file_hash END
		FROM calibre_book_presence p
		JOIN calibre_sync_log s ON s.id = p.sync_log_id AND s.library_id = p.library_id
		JOIN calibre_libraries l ON l.id = p.library_id
		WHERE p.library_id = ? AND p.calibre_book_id = ? AND p.book_id = ? AND s.status = 'completed'
		ORDER BY p.sync_log_id, p.id LIMIT 1`)
	var original sql.NullString
	//#nosec G701 -- source coordinates and the catalog book ID are bound parameters
	err := tx.QueryRowContext(ctx, query, libraryID, calibreBookID, bookID).Scan(&original)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading original Calibre file hash: %w", err)
	}
	return original.Valid && original.String == *observed, nil
}
