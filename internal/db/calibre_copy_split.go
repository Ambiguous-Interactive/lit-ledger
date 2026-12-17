package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

// ErrCalibreCopySplitChanged reports that the confirmed Calibre repair preview no longer applies.
var ErrCalibreCopySplitChanged = errors.New("calibre copy evidence changed while confirming the preview")

// ErrCalibreCopySplitISBN reports that the selected source claims an ISBN already anchored to the original.
var ErrCalibreCopySplitISBN = errors.New("selected Calibre copy shares the original book's catalog ISBN")

// A NULL destination is a retired match, distinct from a never-moved observation.
const effectiveCalibrePresenceBookSQL = `CASE WHEN repair.presence_id IS NULL THEN p.book_id ELSE repair.destination_book_id END`

// CalibreCopySplitAsset records the catalog attachment the proposed split would transfer.
type CalibreCopySplitAsset struct {
	ID, BookID, EditionID, Size       int64
	Format, EditionFormat, Path, Hash string
	Available                         bool
}

// CalibreCopySplitSnapshot binds a catalog repair to the scoped source and its current attachments.
type CalibreCopySplitSnapshot struct {
	OwnerID, OriginalID int64
	Source              CalibreCopyRepairSource
	Assets              []CalibreCopySplitAsset
	Peers               []CalibreCopySplitPeer
	ISBNAnchors         []string
}

// CalibreCopySplitPeer records a retained source and its catalog attachments.
type CalibreCopySplitPeer struct {
	Source CalibreCopyRepairSource
	Assets []CalibreCopySplitAsset
}

// GetCopySplitSnapshot reads the current tracked Calibre attachments for one source mapping.
func (r *CalibreRepository) GetCopySplitSnapshot(ctx context.Context, ownerID, originalID, mappingID int64) (CalibreCopySplitSnapshot, error) {
	return r.copySplitSnapshot(ctx, r.db.Reader(), ownerID, originalID, mappingID)
}

type calibreCopySplitReader interface {
	editionQueryer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (r *CalibreRepository) copySplitSnapshot(ctx context.Context, reader calibreCopySplitReader, ownerID, originalID, mappingID int64) (CalibreCopySplitSnapshot, error) {
	snapshot := CalibreCopySplitSnapshot{OwnerID: ownerID, OriginalID: originalID}
	sources, err := r.listCopyRepairSources(ctx, reader, ownerID, originalID)
	if err != nil {
		return snapshot, err
	}
	for _, source := range sources {
		if !source.Active || source.SourceUUID == "" || source.AssetRoot == "" || source.AssetRoot != source.LibraryPath {
			return snapshot, ErrCalibreCopySplitChanged
		}
		assets, err := r.copySplitAssets(ctx, reader, originalID, source.MappingID)
		if err != nil {
			return snapshot, err
		}
		if !slices.ContainsFunc(assets, func(asset CalibreCopySplitAsset) bool { return asset.Available }) {
			return snapshot, ErrCalibreCopySplitChanged
		}
		if source.MappingID == mappingID {
			snapshot.Source, snapshot.Assets = source, assets
		} else {
			snapshot.Peers = append(snapshot.Peers, CalibreCopySplitPeer{Source: source, Assets: assets})
		}
	}
	if snapshot.Source.MappingID == 0 || len(snapshot.Peers) == 0 {
		return snapshot, ErrCalibreCopySplitChanged
	}
	snapshot.ISBNAnchors, err = r.copySplitISBNAnchors(ctx, reader, originalID)
	return snapshot, err
}

func (r *CalibreRepository) copySplitISBNAnchors(ctx context.Context, reader calibreCopySplitReader, bookID int64) ([]string, error) {
	query := r.rewrite(`SELECT SUBSTR(work_key, 6) FROM books WHERE id = ? AND work_key LIKE 'isbn:%'
		UNION ALL SELECT value FROM identifiers WHERE book_id = ? AND type IN ('isbn', 'isbn10', 'isbn13')`)
	//#nosec G701 -- the original book ID is bound
	rows, err := reader.QueryContext(ctx, query, bookID, bookID)
	if err != nil {
		return nil, fmt.Errorf("reading Calibre split catalog ISBNs: %w", err)
	}
	defer rows.Close()
	var anchors []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("reading Calibre split catalog ISBN: %w", err)
		}
		if isbn := metadata.CanonicalISBN13(value); isbn != "" {
			anchors = append(anchors, isbn)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating Calibre split catalog ISBNs: %w", err)
	}
	slices.Sort(anchors)
	return slices.Compact(anchors), nil
}

func (r *CalibreRepository) copySplitAssets(ctx context.Context, reader calibreCopySplitReader, originalID, mappingID int64) ([]CalibreCopySplitAsset, error) {
	var assets []CalibreCopySplitAsset
	query := r.rewrite(`SELECT f.id, e.book_id, e.id, COALESCE(f.file_size, 0),
		f.calibre_format, e.format, f.file_path, COALESCE(f.file_hash, ''), f.calibre_available
		FROM digital_files f
		JOIN editions e ON e.id = f.edition_id
		WHERE f.calibre_mapping_id = ?
		ORDER BY f.id`)
	//#nosec G701 -- mapping ID is bound
	rows, err := reader.QueryContext(ctx, query, mappingID)
	if err != nil {
		return nil, fmt.Errorf("reading Calibre split attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var asset CalibreCopySplitAsset
		if err := rows.Scan(&asset.ID, &asset.BookID, &asset.EditionID, &asset.Size, &asset.Format,
			&asset.EditionFormat, &asset.Path, &asset.Hash, &asset.Available); err != nil {
			return nil, fmt.Errorf("reading Calibre split attachment: %w", err)
		}
		if asset.BookID != originalID {
			return nil, ErrCalibreCopySplitChanged
		}
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating Calibre split attachments: %w", err)
	}
	return assets, nil
}

// GetCompletedCopySplit finds the prior result when a librarian retries an applied proposal.
func (r *CalibreRepository) GetCompletedCopySplit(ctx context.Context, ownerID, originalID, mappingID int64, token string) (int64, error) {
	return r.completedCopySplit(ctx, r.db.Reader(), ownerID, originalID, mappingID, token)
}

func (r *CalibreRepository) completedCopySplit(ctx context.Context, reader editionQueryer, ownerID, originalID, mappingID int64, token string) (int64, error) {
	query := r.rewrite(`SELECT repair.new_book_id, repair.proposal_token FROM calibre_copy_splits repair
		JOIN books origin ON origin.id = repair.original_book_id AND origin.library_id = ?
		JOIN books destination ON destination.id = repair.new_book_id AND destination.library_id = origin.library_id
		JOIN calibre_book_mappings m ON m.id = repair.source_mapping_id AND m.book_id = destination.id
		WHERE repair.original_book_id = ? AND repair.source_mapping_id = ?`)
	var newBookID int64
	var appliedToken string
	//#nosec G701 -- library, book, and mapping IDs are bound
	err := reader.QueryRowContext(ctx, query, ownerID, originalID, mappingID).Scan(&newBookID, &appliedToken)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("reading completed Calibre copy split: %w", err)
	}
	if token != appliedToken {
		return 0, ErrCalibreCopySplitChanged
	}
	return newBookID, nil
}

// CalibreCopySplit describes the confirmed source move and the new catalog metadata.
type CalibreCopySplit struct {
	Snapshot                 CalibreCopySplitSnapshot
	Token, SourceKey, ISBN13 string
	Book                     models.Book
	Authors                  []models.Author
	Tags                     []string
}

// SplitTrackedCopy moves one verified source and its attached files in one transaction.
func (r *CalibreRepository) SplitTrackedCopy(ctx context.Context, split CalibreCopySplit) (int64, error) {
	snapshot := split.Snapshot
	return withSerializableTx(ctx, r.db.Writer(), "Calibre copy split", func(tx *sql.Tx) (int64, error) {
		newBookID, err := r.completedCopySplit(ctx, tx, snapshot.OwnerID, snapshot.OriginalID, snapshot.Source.MappingID, split.Token)
		if !errors.Is(err, ErrNotFound) {
			return newBookID, err
		}
		current, err := r.copySplitSnapshot(ctx, tx, snapshot.OwnerID, snapshot.OriginalID, snapshot.Source.MappingID)
		if err != nil {
			return 0, err
		}
		if split.ISBN13 != "" && slices.Contains(current.ISBNAnchors, split.ISBN13) {
			return 0, ErrCalibreCopySplitISBN
		}
		peersUnchanged := slices.EqualFunc(current.Peers, snapshot.Peers, func(a, b CalibreCopySplitPeer) bool {
			return a.Source == b.Source && slices.Equal(a.Assets, b.Assets)
		})
		if current.Source != snapshot.Source || !slices.Equal(current.Assets, snapshot.Assets) || !peersUnchanged || !slices.Equal(current.ISBNAnchors, snapshot.ISBNAnchors) {
			return 0, ErrCalibreCopySplitChanged
		}

		book := split.Book
		book.LibraryID = snapshot.OwnerID
		books := NewBookRepository(r.db)
		newBookID, err = books.CreateInTx(ctx, tx, &book)
		if err != nil {
			return 0, err
		}
		if err := r.linkCopySplitMetadata(ctx, tx, books, newBookID, split); err != nil {
			return 0, err
		}
		if err := r.transferCopySplitBinding(ctx, tx, split, newBookID); err != nil {
			return 0, err
		}
		if err := r.transferCopySplitFiles(ctx, tx, split, newBookID); err != nil {
			return 0, err
		}
		if err := r.transferCopySplitPresence(ctx, tx, snapshot, newBookID); err != nil {
			return 0, err
		}
		// Source removal can delete the receipt. Keep download availability
		// scoped to live mappings for both books even after that cascade.
		markParticipants := r.rewrite(`UPDATE books SET calibre_split_participant = 1 WHERE id IN (?, ?) AND library_id = ?`)
		//#nosec G701 -- catalog book IDs and their owning library are bound
		if _, err := tx.ExecContext(ctx, markParticipants, snapshot.OriginalID, newBookID, snapshot.OwnerID); err != nil {
			return 0, fmt.Errorf("recording Calibre split participants: %w", err)
		}
		query := r.rewrite(`INSERT INTO calibre_copy_splits (original_book_id, source_mapping_id, new_book_id, proposal_token)
			VALUES (?, ?, ?, ?)`)
		//#nosec G701 -- repair coordinates and token are bound parameters
		if _, err := tx.ExecContext(ctx, query, snapshot.OriginalID, snapshot.Source.MappingID, newBookID, split.Token); err != nil {
			return 0, fmt.Errorf("recording Calibre copy split: %w", err)
		}
		return newBookID, nil
	})
}

func (r *CalibreRepository) transferCopySplitPresence(ctx context.Context, tx *sql.Tx, snapshot CalibreCopySplitSnapshot, newBookID int64) error {
	query := r.rewrite(`INSERT INTO calibre_copy_split_presence (presence_id, destination_book_id)
		SELECT p.id, ? FROM calibre_book_presence p
		LEFT JOIN calibre_copy_split_presence repair ON repair.presence_id = p.id
		WHERE p.library_id = ? AND p.calibre_book_id = ? AND ` + effectiveCalibrePresenceBookSQL + ` = ? ` +
		r.db.Dialect().OnConflictDoUpdate(" (presence_id)",
			`destination_book_id = excluded.destination_book_id
			WHERE calibre_copy_split_presence.destination_book_id = ?`))
	//#nosec G701 -- book and source coordinates are bound parameters
	if _, err := tx.ExecContext(ctx, query, newBookID, snapshot.Source.CalibreLibraryID,
		snapshot.Source.CalibreBookID, snapshot.OriginalID, snapshot.OriginalID); err != nil {
		return fmt.Errorf("retaining Calibre split file evidence: %w", err)
	}
	return nil
}

func (r *CalibreRepository) linkCopySplitMetadata(ctx context.Context, tx *sql.Tx, books *BookRepository, bookID int64, split CalibreCopySplit) error {
	authors := NewAuthorRepository(r.db)
	authorIDs := make([]int64, 0, len(split.Authors))
	for _, input := range split.Authors {
		author, err := authors.getByName(ctx, tx, input.Name)
		if errors.Is(err, ErrNotFound) {
			author = &input
			_, err = authors.create(ctx, tx, author)
		}
		if err != nil {
			return err
		}
		authorIDs = append(authorIDs, author.ID)
	}
	if err := books.insertBookAuthorLinks(ctx, tx, bookID, authorIDs); err != nil {
		return err
	}

	tags := NewTagRepository(r.db)
	tagIDs := make([]int64, 0, len(split.Tags))
	seenTags := make(map[string]struct{}, len(split.Tags))
	for _, raw := range split.Tags {
		name := strings.TrimSpace(raw)
		if _, seen := seenTags[name]; name == "" || seen {
			continue
		}
		seenTags[name] = struct{}{}
		tag, err := tags.getByName(ctx, tx, name)
		if errors.Is(err, ErrNotFound) {
			tag = &models.Tag{Name: name}
			_, err = tags.create(ctx, tx, tag)
		}
		if err != nil {
			return err
		}
		tagIDs = append(tagIDs, tag.ID)
	}
	return books.insertBookTagLinks(ctx, tx, bookID, tagIDs)
}

func (r *CalibreRepository) transferCopySplitBinding(ctx context.Context, tx *sql.Tx, split CalibreCopySplit, newBookID int64) error {
	snapshot := split.Snapshot
	transferKey := r.rewrite(
		`INSERT INTO calibre_source_keys (library_id, source_key, book_id) VALUES (?, ?, ?) ` +
			r.db.Dialect().OnConflictDoUpdate(" (library_id, source_key)",
				`book_id = excluded.book_id WHERE calibre_source_keys.book_id = ?`))
	//#nosec G701 -- owner, source key and book IDs are bound
	result, err := tx.ExecContext(ctx, transferKey, snapshot.OwnerID, split.SourceKey, newBookID, snapshot.OriginalID)
	if err != nil {
		return fmt.Errorf("transferring Calibre source key: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting transferred Calibre source keys: %w", err)
	}
	if count != 1 {
		return ErrCalibreCopySplitChanged
	}
	// Clear a source-owned cover selection before the mapping points elsewhere.
	clearCover := r.rewrite(`UPDATE books SET
		cover_image_path = CASE WHEN COALESCE(cover_image_url, '') = ''
			AND cover_image_path = (SELECT source_cover_path FROM calibre_book_mappings WHERE id = ?)
			THEN NULL ELSE cover_image_path END,
		cover_calibre_mapping_id = NULL, cover_generation = cover_generation + 1
		WHERE id = ? AND (cover_calibre_mapping_id = ? OR (
			cover_calibre_mapping_id IS NULL AND COALESCE(cover_image_url, '') = ''
			AND cover_image_path <> '' AND cover_image_path =
				(SELECT source_cover_path FROM calibre_book_mappings WHERE id = ?)
			AND NOT EXISTS (SELECT 1 FROM calibre_book_mappings peer
				WHERE peer.book_id = books.id AND peer.id <> ? AND peer.source_cover_path = books.cover_image_path)
		))`)
	//#nosec G701 -- book and mapping IDs are bound
	if _, err := tx.ExecContext(ctx, clearCover, snapshot.Source.MappingID, snapshot.OriginalID,
		snapshot.Source.MappingID, snapshot.Source.MappingID, snapshot.Source.MappingID); err != nil {
		return fmt.Errorf("clearing moved Calibre cover selection: %w", err)
	}
	move := r.rewrite(`UPDATE calibre_book_mappings SET book_id = ?, source_title_baseline = ? WHERE id = ? AND book_id = ?`)
	//#nosec G701 -- source mapping, catalog IDs and title are bound
	if _, err := tx.ExecContext(ctx, move, newBookID, split.Book.Title, snapshot.Source.MappingID, snapshot.OriginalID); err != nil {
		return fmt.Errorf("transferring Calibre mapping: %w", err)
	}
	if split.Book.CoverImagePath != "" {
		selectCover := r.rewrite(`UPDATE books SET cover_calibre_mapping_id = ?
			WHERE id = ? AND cover_image_path = (SELECT source_cover_path FROM calibre_book_mappings WHERE id = ?)`)
		//#nosec G701 -- book and source mapping IDs are bound
		if _, err := tx.ExecContext(ctx, selectCover, snapshot.Source.MappingID, newBookID, snapshot.Source.MappingID); err != nil {
			return fmt.Errorf("selecting cover for the split Calibre source: %w", err)
		}
	}
	if split.ISBN13 != "" {
		identifier := r.rewrite(`INSERT INTO identifiers (book_id, type, value) VALUES (?, 'isbn13', ?)`)
		//#nosec G701 -- catalog ID and observed ISBN are bound
		if _, err := tx.ExecContext(ctx, identifier, newBookID, split.ISBN13); err != nil {
			return fmt.Errorf("recording split Calibre ISBN: %w", err)
		}
	}
	return nil
}

func (r *CalibreRepository) transferCopySplitFiles(ctx context.Context, tx *sql.Tx, split CalibreCopySplit, newBookID int64) error {
	editions := NewEditionsRepository(r.db)
	transfer := r.rewrite(`UPDATE digital_files SET edition_id = ? WHERE id = ? AND calibre_mapping_id = ?`)
	insertFormat := r.rewrite(insertBookFormat)
	for _, asset := range split.Snapshot.Assets {
		editionID, err := editions.upsertByBookSourceFormat(ctx, &models.Edition{
			BookID: newBookID, SourceID: sources.CalibreID, Format: asset.EditionFormat,
			ExternalID: strconv.FormatInt(split.Snapshot.Source.CalibreBookID, 10),
		}, tx, tx)
		if err != nil {
			return err
		}
		//#nosec G701 -- edition, file and mapping IDs are bound
		if _, err := tx.ExecContext(ctx, transfer, editionID, asset.ID, split.Snapshot.Source.MappingID); err != nil {
			return fmt.Errorf("transferring Calibre attachment: %w", err)
		}
		if err := r.reconcileSplitFormat(ctx, tx, split.Snapshot.OriginalID, asset); err != nil {
			return err
		}
		if asset.Available {
			if err := r.transferCopySplitFileKey(ctx, tx, split.Snapshot.OriginalID, newBookID, asset.Hash); err != nil {
				return err
			}
			//#nosec G701 -- book ID and catalog format values are bound
			if _, err := tx.ExecContext(ctx, insertFormat, newBookID, asset.Format, asset.Path, asset.Size); err != nil {
				return fmt.Errorf("summarizing split Calibre format: %w", err)
			}
		}
	}
	return nil
}

func (r *CalibreRepository) transferCopySplitFileKey(ctx context.Context, tx *sql.Tx, originalID, newBookID int64, hash string) error {
	if !IsCanonicalSHA256Hex(hash) || hash == emptyCalibreFileHash {
		return ErrCalibreCopySplitChanged
	}
	key := CalibreFileWorkKey(hash)
	remove := r.rewrite(`UPDATE books SET work_key = NULL WHERE id = ? AND work_key = ?`)
	//#nosec G701 -- catalog book ID and work key are bound parameters
	result, err := tx.ExecContext(ctx, remove, originalID, key)
	if err != nil {
		return fmt.Errorf("moving prior Calibre file key: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting moved Calibre file keys: %w", err)
	}
	if count == 0 {
		return nil
	}
	return NewBookRepository(r.db).setWorkKey(ctx, tx, newBookID, key)
}

func (r *CalibreRepository) reconcileSplitFormat(ctx context.Context, tx *sql.Tx, originalID int64, moved CalibreCopySplitAsset) error {
	query := r.rewrite(`SELECT f.file_path, COALESCE(f.file_size, 0)
		FROM digital_files f
		JOIN editions e ON e.id = f.edition_id
		JOIN calibre_book_mappings m ON m.id = f.calibre_mapping_id
		JOIN calibre_libraries l ON l.id = m.library_id
		WHERE e.book_id = ? AND m.book_id = e.book_id AND f.calibre_format = ?
			AND f.calibre_available = 1 AND l.is_active = 1 AND m.asset_root = l.library_path
		ORDER BY m.id, f.id LIMIT 1`)
	var path string
	var size int64
	//#nosec G701 -- original book and format are bound
	err := tx.QueryRowContext(ctx, query, originalID, moved.Format).Scan(&path, &size)
	if errors.Is(err, sql.ErrNoRows) {
		remove := r.rewrite(`DELETE FROM book_formats WHERE book_id = ? AND format = ? AND relative_path = ?`)
		//#nosec G701 -- original book, format and departed path are bound
		_, err := tx.ExecContext(ctx, remove, originalID, moved.Format, moved.Path)
		if err != nil {
			return fmt.Errorf("removing moved catalog format summary: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading remaining Calibre format: %w", err)
	}
	return r.updateMappedFormatSummary(ctx, tx, originalID, moved.Path, CalibreFormatAsset{
		Format: moved.Format, Path: path, Size: size,
	})
}

// ListSplitDownloadFormats returns currently tracked formats for a book affected by a split.
// A nil slice indicates a book outside this workflow.
func (r *CalibreRepository) ListSplitDownloadFormats(ctx context.Context, bookID int64) ([]string, error) {
	query := r.rewrite(`SELECT CASE WHEN f.calibre_available = 1 AND l.is_active = 1 AND m.asset_root = l.library_path
		AND l.owner_library_id = b.library_id THEN f.calibre_format ELSE NULL END AS available_format
		FROM books b
		LEFT JOIN calibre_book_mappings m ON m.book_id = b.id
		LEFT JOIN calibre_libraries l ON l.id = m.library_id
		LEFT JOIN digital_files f ON f.calibre_mapping_id = m.id AND EXISTS (
			SELECT 1 FROM editions e WHERE e.id = f.edition_id AND e.book_id = b.id)
		WHERE b.id = ? AND b.calibre_split_participant = 1
		ORDER BY available_format`)
	//#nosec G701 -- the catalog book ID is bound
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("reading split Calibre download formats: %w", err)
	}
	defer rows.Close()
	var formats []string
	for rows.Next() {
		if formats == nil {
			formats = []string{}
		}
		var format sql.NullString
		if err := rows.Scan(&format); err != nil {
			return nil, fmt.Errorf("reading split Calibre format: %w", err)
		}
		if format.Valid {
			formats = append(formats, format.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating split Calibre formats: %w", err)
	}
	return slices.Compact(formats), nil
}
