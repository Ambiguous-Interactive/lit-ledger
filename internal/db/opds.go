package db

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// OPDSRepository stores and resolves credentials dedicated to OPDS acquisition.
type OPDSRepository struct {
	db    *DB
	audit *AuditEventRepository
}

// NewOPDSRepository constructs an OPDS repository.
func NewOPDSRepository(database *DB) *OPDSRepository {
	return &OPDSRepository{db: database, audit: NewAuditEventRepository(database)}
}

// This predicate assumes u is the credential owner and l is its library.
// Access follows current grants, including instance-wide administration.
const opdsLibraryGrant = `u.status = 'active' AND (
	EXISTS (SELECT 1 FROM instance_admins a WHERE a.user_id = u.id)
	OR EXISTS (
	    SELECT 1 FROM library_memberships m
	    WHERE m.user_id = u.id AND m.library_id = l.id
	      AND m.role IN ('reader', 'contributor', 'library_admin') AND m.revoked_at IS NULL
	))`

// Issue records the credential hash and its audit event in one transaction.
func (r *OPDSRepository) Issue(ctx context.Context, credential models.OPDSCredential, userID, sessionID int64, hash, koReaderHash string) error {
	if err := requirePositiveUserID("issue OPDS credential", userID); err != nil {
		return err
	}
	_, err := withSerializableTx(ctx, r.db.Writer(), "issue OPDS credential", func(tx *sql.Tx) (string, error) {
		query := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO opds_credentials (id, user_id, library_id, token_hash, label, created_at, koreader_key_hash)
			SELECT ?, u.id, l.id, ?, ?, ?, ? FROM users u CROSS JOIN libraries l
			WHERE u.id = ? AND l.id = ? AND ` + opdsLibraryGrant + `
			RETURNING id`)
		var id string
		//#nosec G701 -- fixed SQL with bound credential and scope data
		if err := tx.QueryRowContext(ctx, query, credential.ID, hash, credential.Label, credential.CreatedAt, nullString(koReaderHash), userID, credential.LibraryID).Scan(&id); err != nil {
			return "", opdsRowError("issuing OPDS credential", err)
		}
		return id, r.auditCredential(ctx, tx, credential.ID, models.AuditEventOPDSCredentialIssued, userID, sessionID, credential.LibraryID, koReaderHash != "")
	})
	return err
}

// ListForUser returns credential metadata without the password or hash.
func (r *OPDSRepository) ListForUser(ctx context.Context, userID int64, limit, offset int) ([]models.OPDSCredential, int, error) {
	if err := requirePositiveUserID("list OPDS credentials", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)
	count := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM opds_credentials WHERE user_id = ?`)
	var total int
	//#nosec G701 -- fixed SQL with a bound owner ID
	if err := r.db.Reader().QueryRowContext(ctx, count, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting OPDS credentials: %w", err)
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, library_id, label, created_at, koreader_key_hash IS NOT NULL FROM opds_credentials
		WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`)
	//#nosec G701 -- fixed SQL with bound owner and pagination
	rows, err := r.db.Reader().QueryContext(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing OPDS credentials: %w", err)
	}
	defer rows.Close()
	credentials := []models.OPDSCredential{}
	for rows.Next() {
		var item models.OPDSCredential
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Label, &item.CreatedAt, &item.ProgressSync); err != nil {
			return nil, 0, fmt.Errorf("scanning OPDS credential: %w", err)
		}
		credentials = append(credentials, item)
	}
	return credentials, total, rows.Err()
}

// Revoke removes an owned credential and appends an audit event.
func (r *OPDSRepository) Revoke(ctx context.Context, id string, userID, sessionID int64) error {
	if err := requirePositiveUserID("revoke OPDS credential", userID); err != nil {
		return err
	}
	_, err := withSerializableTx(ctx, r.db.Writer(), "revoke OPDS credential", func(tx *sql.Tx) (int64, error) {
		query := r.db.Dialect().RewritePlaceholders(`DELETE FROM opds_credentials WHERE id = ? AND user_id = ? RETURNING library_id, koreader_key_hash IS NOT NULL`)
		var libraryID int64
		var progressSync bool
		//#nosec G701 -- fixed SQL with bound credential and owner IDs
		if err := tx.QueryRowContext(ctx, query, id, userID).Scan(&libraryID, &progressSync); err != nil {
			return 0, opdsRowError("revoking OPDS credential", err)
		}
		return libraryID, r.auditCredential(ctx, tx, id, models.AuditEventOPDSCredentialRevoked, userID, sessionID, libraryID, progressSync)
	})
	return err
}

func (r *OPDSRepository) auditCredential(ctx context.Context, tx *sql.Tx, id, eventType string, userID, sessionID, libraryID int64, progressSync bool) error {
	if err := requirePositiveUserID("audit OPDS credential", userID); err != nil {
		return err
	}
	var actorSessionID *int64
	if sessionID > 0 {
		actorSessionID = &sessionID
	}
	var metadata map[string]string
	if progressSync {
		metadata = map[string]string{"progressSync": "true"}
	}
	_, err := r.audit.RecordTx(ctx, tx, &models.AuditEvent{
		OccurredAt: models.Now(), EventType: eventType, Outcome: models.AuditOutcomeSuccess,
		ActorUserID: &userID, ActorSessionID: actorSessionID, LibraryID: &libraryID,
		TargetType: models.AuditTargetOPDSCredential, TargetID: id, Metadata: metadata,
	})
	return err
}

// OPDSAccess holds the authenticated owner and single-library scope.
type OPDSAccess struct {
	CredentialID string
	UserID       int64
	LibraryID    int64
	LibraryName  string
	ProgressSync bool
}

// Authenticate resolves a credential hash only while its owner's grant is active.
func (r *OPDSRepository) Authenticate(ctx context.Context, hash string) (OPDSAccess, error) {
	return r.authenticate(ctx, hash, "c.token_hash")
}

// AuthenticateKOReader resolves the progress capability of a reader credential.
func (r *OPDSRepository) AuthenticateKOReader(ctx context.Context, hash string) (OPDSAccess, error) {
	return r.authenticate(ctx, hash, "c.koreader_key_hash")
}

func (r *OPDSRepository) authenticate(ctx context.Context, hash, hashColumn string) (OPDSAccess, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT c.id, u.id, l.id, l.name, c.koreader_key_hash IS NOT NULL FROM opds_credentials c
		JOIN users u ON u.id = c.user_id
		JOIN libraries l ON l.id = c.library_id
		WHERE ` + hashColumn + ` = ? AND ` + opdsLibraryGrant)
	var access OPDSAccess
	//#nosec G701 -- the private callers select a constant credential hash column and bind the hash
	err := r.db.Reader().QueryRowContext(ctx, query, hash).Scan(&access.CredentialID, &access.UserID, &access.LibraryID, &access.LibraryName, &access.ProgressSync)
	return access, opdsRowError("authenticating OPDS credential", err)
}

// OPDSEntry is the public catalog metadata for one published copy.
type OPDSEntry struct {
	AssetID     string
	BookID      int64
	Title       string
	Description string
	Authors     []string
	PublishedAt models.UnixTime
	HasCover    bool
}

var opdsTextPatternEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// ErrOPDSCollectionNotFound indicates the requested collection is outside the credential's library or has been deleted.
var ErrOPDSCollectionNotFound = errors.New("OPDS collection not found")

// opdsAuthorizedLibrary is evaluated in the same snapshot as the data it protects.
const opdsAuthorizedLibrary = `WITH authorized_library AS (
	SELECT l.id FROM opds_credentials c
	JOIN libraries l ON l.id = c.library_id
	JOIN users u ON u.id = c.user_id
	WHERE c.id = ? AND c.user_id = ? AND l.id = ? AND ` + opdsLibraryGrant + `)
`

// OPDSNavigationPage contains the collections and the navigation feed's
// updated timestamp.
type OPDSNavigationPage struct {
	Collections []models.Collection
	FeedUpdated models.UnixTime
}

// ListCollections pages curated collections in the authenticated library.
// FeedUpdated is the newest collection edit in the library, so a collection
// that moves to a later page still bumps the navigation feed's updated
// timestamp.
func (r *OPDSRepository) ListCollections(ctx context.Context, access OPDSAccess, limit, offset int) (OPDSNavigationPage, error) {
	limit, offset = normalizePagination(limit, offset)
	query := r.db.Dialect().RewritePlaceholders(opdsAuthorizedLibrary + `, collection_page AS (
		SELECT c.id, c.name, c.updated_at, LOWER(c.name) AS sort_name, MAX(c.updated_at) OVER () AS feed_updated
		FROM authorized_library l JOIN collections c ON c.library_id = l.id
	), collection_feed AS (
		SELECT MAX(feed_updated) AS feed_updated FROM collection_page
	), collection_page_paged AS (
		SELECT id, name, updated_at, sort_name, feed_updated FROM collection_page
		ORDER BY sort_name, name, id LIMIT ? OFFSET ?
	)
	SELECT COALESCE(p.id, 0), COALESCE(p.name, ''), p.updated_at, f.feed_updated
	FROM authorized_library l LEFT JOIN collection_page_paged p ON TRUE CROSS JOIN collection_feed f
	ORDER BY p.sort_name, p.name, p.id`)
	//#nosec G701 -- fixed SQL with bound credential, scope, and pagination
	rows, err := r.db.Reader().QueryContext(ctx, query, access.CredentialID, access.UserID, access.LibraryID, limit, offset)
	if err != nil {
		return OPDSNavigationPage{}, fmt.Errorf("listing OPDS collections: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return OPDSNavigationPage{}, opdsRowError("listing OPDS collections", cmp.Or(rows.Err(), sql.ErrNoRows))
	}
	page := OPDSNavigationPage{Collections: []models.Collection{}}
	for {
		var item models.Collection
		var feedUpdated models.UnixTime
		if err := rows.Scan(&item.ID, &item.Name, &item.UpdatedAt, &feedUpdated); err != nil {
			return OPDSNavigationPage{}, fmt.Errorf("scanning OPDS collection: %w", err)
		}
		page.FeedUpdated = feedUpdated
		if item.ID != 0 {
			page.Collections = append(page.Collections, item)
		}
		if !rows.Next() {
			return page, rows.Err()
		}
	}
}

// OPDSAcquisitionFilter selects the published copies to display and their ordering.
type OPDSAcquisitionFilter struct {
	CollectionID int64
	// TextQuery matches literal text within book titles, curated
	// descriptions, and author-role names.
	TextQuery     string
	RecentlyAdded bool
}

// OPDSAcquisitionPage contains the copies, the collection feed's title, and
// the acquisition feed's updated timestamp. FeedUpdated is the newest
// publication or book edit across the whole filtered catalog — pagination
// cannot hide it, and an out-of-range page still carries it.
type OPDSAcquisitionPage struct {
	CollectionName string
	Entries        []OPDSEntry
	FeedUpdated    models.UnixTime
}

// ListEPUBs pages clean published EPUBs in the authenticated library.
func (r *OPDSRepository) ListEPUBs(ctx context.Context, access OPDSAccess, filter OPDSAcquisitionFilter, limit, offset int) (OPDSAcquisitionPage, error) {
	limit, offset = normalizePagination(limit, offset)
	args := []any{access.CredentialID, access.UserID, access.LibraryID, filter.CollectionID}
	bookFilter := ""
	if filter.CollectionID != 0 {
		bookFilter = ` AND EXISTS (
			SELECT 1 FROM selected_collection c
			JOIN collection_books cb ON cb.collection_id = c.id
			WHERE cb.book_id = b.id AND cb.library_id = b.library_id
		)`
	}
	if filter.TextQuery != "" {
		pattern := "%" + opdsTextPatternEscaper.Replace(filter.TextQuery) + "%"
		bookFilter += ` AND (LOWER(b.title) LIKE LOWER(?) ESCAPE '!' OR LOWER(b.description) LIKE LOWER(?) ESCAPE '!' OR EXISTS (
			SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
			WHERE ba.book_id = b.id AND ba.role = 'author'
				AND (LOWER(a.name) LIKE LOWER(?) ESCAPE '!' OR LOWER(COALESCE(a.sort_name, a.name)) LIKE LOWER(?) ESCAPE '!')))`
		args = append(args, pattern, pattern, pattern, pattern)
	}
	query := r.db.Dialect().RewritePlaceholders(opdsAuthorizedLibrary + `, selected_collection AS (
		SELECT c.id, c.name FROM collections c
		JOIN authorized_library l ON l.id = c.library_id WHERE c.id = ?
	), filtered_assets AS (
		SELECT b.library_id, b.id AS book_id, b.title, b.description, LOWER(b.title) AS sort_title,
		       a.id AS asset_id, a.id AS id, a.published_at,
		       MAX(a.published_at) OVER () AS feed_published, MAX(b.updated_at) OVER () AS feed_edited,
		       (` + effectiveEPUBCoverPath + ` <> '' OR ` + generatedEPUBCoverReady + `) AS has_cover
		FROM authorized_library l
		JOIN books b ON b.library_id = l.id
		JOIN editions e ON e.book_id = b.id AND e.is_physical = 0 AND e.format = 'epub'
		JOIN storage_assets a ON ` + publishedEPUBAttachment + bookFilter + `
	), feed_scope AS (
		SELECT MAX(feed_published) AS feed_published, MAX(feed_edited) AS feed_edited FROM filtered_assets
	), asset_page AS (
		SELECT library_id, book_id, title, description, sort_title, asset_id, id, published_at,
		       feed_published, feed_edited, has_cover
		FROM filtered_assets
		ORDER BY CASE WHEN ? THEN published_at END DESC, sort_title, title, book_id, id LIMIT ? OFFSET ?
	)
	SELECT c.name, COALESCE(p.asset_id, ''), COALESCE(p.book_id, 0), COALESCE(p.title, ''), p.published_at,
		COALESCE(p.has_cover, FALSE), COALESCE(p.description, ''), f.feed_published, f.feed_edited
	FROM authorized_library l
	LEFT JOIN selected_collection c ON TRUE
	LEFT JOIN asset_page p ON p.library_id = l.id
	CROSS JOIN feed_scope f
	ORDER BY CASE WHEN ? THEN p.published_at END DESC, p.sort_title, p.title, p.book_id, p.id`)
	args = append(args, filter.RecentlyAdded, limit, offset, filter.RecentlyAdded)
	//#nosec G701 -- fixed SQL with bound credential, scope, search, sort, and pagination
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return OPDSAcquisitionPage{}, fmt.Errorf("listing OPDS acquisitions: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return OPDSAcquisitionPage{}, opdsRowError("listing OPDS acquisitions", cmp.Or(rows.Err(), sql.ErrNoRows))
	}
	page := OPDSAcquisitionPage{Entries: []OPDSEntry{}}
	for {
		var item OPDSEntry
		var collectionName sql.NullString
		var feedPublished, feedEdited models.UnixTime
		if err := rows.Scan(&collectionName, &item.AssetID, &item.BookID, &item.Title, &item.PublishedAt,
			&item.HasCover, &item.Description, &feedPublished, &feedEdited); err != nil {
			return OPDSAcquisitionPage{}, fmt.Errorf("scanning OPDS acquisition: %w", err)
		}
		page.FeedUpdated = maxUnixTime(feedPublished, feedEdited)
		if filter.CollectionID != 0 && !collectionName.Valid {
			return OPDSAcquisitionPage{}, ErrOPDSCollectionNotFound
		}
		page.CollectionName = collectionName.String
		if item.AssetID != "" {
			page.Entries = append(page.Entries, item)
		}
		if !rows.Next() {
			if err := r.attachAuthors(ctx, page.Entries); err != nil {
				return OPDSAcquisitionPage{}, err
			}
			return page, rows.Err()
		}
	}
}

// attachAuthors fills each entry's author names in place, preserving the
// page's order. Author-role rows only, ordered by sort name then author ID,
// so device catalogs show the same author line the library curates. The
// book IDs dedupe before batching because one book can back several entries
// on a page, and a query per batch would append its rows to every entry
// index once per batch the book lands in.
func (r *OPDSRepository) attachAuthors(ctx context.Context, entries []OPDSEntry) error {
	if len(entries) == 0 {
		return nil
	}
	indexesByBook := make(map[int64][]int, len(entries))
	bookIDs := make([]int64, 0, len(entries))
	for i, entry := range entries {
		if entry.BookID > 0 {
			indexesByBook[entry.BookID] = append(indexesByBook[entry.BookID], i)
			bookIDs = append(bookIDs, entry.BookID)
		}
	}
	return forEachInt64Batch(sortedUniqueInt64s(bookIDs), func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(`
			SELECT ba.book_id, a.name
			FROM book_authors ba
			JOIN authors a ON a.id = ba.author_id
			WHERE ba.role = 'author' AND ba.book_id IN (` + placeholders + `)
			ORDER BY ba.book_id, COALESCE(a.sort_name, a.name), a.id`)
		//#nosec G701 -- placeholders are a fixed count of "?" tokens from len(batch); every book id is bound as a parameter
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing OPDS entry authors: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var bookID int64
			var name string
			if err := rows.Scan(&bookID, &name); err != nil {
				return fmt.Errorf("scanning OPDS entry author: %w", err)
			}
			for _, i := range indexesByBook[bookID] {
				entries[i].Authors = append(entries[i].Authors, name)
			}
		}
		return rows.Err()
	})
}

func opdsRowError(operation string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// maxUnixTime returns the later of two timestamps, treating zero as unset.
func maxUnixTime(a, b models.UnixTime) models.UnixTime {
	if b.Time.After(a.Time) {
		return b
	}
	return a
}
