package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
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
func (r *OPDSRepository) Issue(ctx context.Context, credential models.OPDSCredential, userID, sessionID int64, hash string) error {
	if err := requirePositiveUserID("issue OPDS credential", userID); err != nil {
		return err
	}
	_, err := withSerializableTx(ctx, r.db.Writer(), "issue OPDS credential", func(tx *sql.Tx) (string, error) {
		query := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO opds_credentials (id, user_id, library_id, token_hash, label, created_at)
			SELECT ?, u.id, l.id, ?, ?, ? FROM users u CROSS JOIN libraries l
			WHERE u.id = ? AND l.id = ? AND ` + opdsLibraryGrant + `
			RETURNING id`)
		var id string
		//#nosec G701 -- fixed SQL with bound credential and scope data
		if err := tx.QueryRowContext(ctx, query, credential.ID, hash, credential.Label, credential.CreatedAt, userID, credential.LibraryID).Scan(&id); err != nil {
			return "", opdsRowError("issuing OPDS credential", err)
		}
		return id, r.auditCredential(ctx, tx, credential.ID, models.AuditEventOPDSCredentialIssued, userID, sessionID, credential.LibraryID)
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
		SELECT id, library_id, label, created_at FROM opds_credentials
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
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Label, &item.CreatedAt); err != nil {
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
		query := r.db.Dialect().RewritePlaceholders(`DELETE FROM opds_credentials WHERE id = ? AND user_id = ? RETURNING library_id`)
		var libraryID int64
		//#nosec G701 -- fixed SQL with bound credential and owner IDs
		if err := tx.QueryRowContext(ctx, query, id, userID).Scan(&libraryID); err != nil {
			return 0, opdsRowError("revoking OPDS credential", err)
		}
		return libraryID, r.auditCredential(ctx, tx, id, models.AuditEventOPDSCredentialRevoked, userID, sessionID, libraryID)
	})
	return err
}

func (r *OPDSRepository) auditCredential(ctx context.Context, tx *sql.Tx, id, eventType string, userID, sessionID, libraryID int64) error {
	if err := requirePositiveUserID("audit OPDS credential", userID); err != nil {
		return err
	}
	var actorSessionID *int64
	if sessionID > 0 {
		actorSessionID = &sessionID
	}
	_, err := r.audit.RecordTx(ctx, tx, &models.AuditEvent{
		OccurredAt: models.Now(), EventType: eventType, Outcome: models.AuditOutcomeSuccess,
		ActorUserID: &userID, ActorSessionID: actorSessionID, LibraryID: &libraryID,
		TargetType: models.AuditTargetOPDSCredential, TargetID: id,
	})
	return err
}

// OPDSAccess holds the authenticated owner and single-library scope.
type OPDSAccess struct {
	CredentialID string
	UserID       int64
	LibraryID    int64
	LibraryName  string
}

// Authenticate resolves a credential hash only while its owner's grant is active.
func (r *OPDSRepository) Authenticate(ctx context.Context, hash string) (OPDSAccess, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT c.id, u.id, l.id, l.name FROM opds_credentials c
		JOIN users u ON u.id = c.user_id
		JOIN libraries l ON l.id = c.library_id
		WHERE c.token_hash = ? AND ` + opdsLibraryGrant)
	var access OPDSAccess
	//#nosec G701 -- fixed SQL with the credential hash bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, hash).Scan(&access.CredentialID, &access.UserID, &access.LibraryID, &access.LibraryName)
	return access, opdsRowError("authenticating OPDS credential", err)
}

// OPDSEntry is the public catalog metadata for one published copy.
type OPDSEntry struct {
	AssetID     string
	Title       string
	PublishedAt models.UnixTime
}

var opdsTitlePatternEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// ListEPUBs pages clean published EPUBs in the authenticated library, optionally filtering by title substring and ordering by publication time.
func (r *OPDSRepository) ListEPUBs(ctx context.Context, access OPDSAccess, titleQuery string, recentlyAdded bool, limit, offset int) ([]OPDSEntry, error) {
	limit, offset = normalizePagination(limit, offset)
	args := appendBookVisibleToUserArgs(
		[]any{access.CredentialID, access.UserID, access.LibraryID, access.UserID, access.UserID},
		access.UserID,
	)
	titleFilter := ""
	if titleQuery != "" {
		titleFilter = " WHERE LOWER(b.title) LIKE LOWER(?) ESCAPE '!'"
		args = append(args, "%"+opdsTitlePatternEscaper.Replace(titleQuery)+"%")
	}
	// Check the exact credential and its current grant in the page's snapshot.
	query := r.db.Dialect().RewritePlaceholders(`
		WITH authorized_library AS (
			SELECT l.id FROM opds_credentials c
			JOIN libraries l ON l.id = c.library_id
			WHERE c.id = ? AND c.user_id = ? AND l.id = ?
			AND ` + visibleEPUBBook + bookVisibleToUserCondition("l.id") + `)
		), asset_page AS (
			SELECT b.library_id, b.id AS book_id, b.title, a.id AS asset_id, a.published_at
			FROM authorized_library l
			JOIN books b ON b.library_id = l.id
			JOIN editions e ON e.book_id = b.id AND e.is_physical = 0 AND e.format = 'epub'
			JOIN storage_assets a ON ` + publishedEPUBAttachment + titleFilter + `
			ORDER BY CASE WHEN ? THEN a.published_at END DESC, b.title, b.id, a.id LIMIT ? OFFSET ?
		)
		SELECT COALESCE(p.asset_id, ''), COALESCE(p.title, ''), p.published_at
		FROM authorized_library l
		LEFT JOIN asset_page p ON p.library_id = l.id
		ORDER BY CASE WHEN ? THEN p.published_at END DESC, p.title, p.book_id, p.asset_id`)
	args = append(args, recentlyAdded, limit, offset, recentlyAdded)
	//#nosec G701 -- fixed SQL with bound credential, scope, sort, and pagination
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing OPDS acquisitions: %w", err)
	}
	defer rows.Close()
	items := []OPDSEntry{}
	found := false
	for rows.Next() {
		found = true
		var item OPDSEntry
		if err := rows.Scan(&item.AssetID, &item.Title, &item.PublishedAt); err != nil {
			return nil, fmt.Errorf("scanning OPDS acquisition: %w", err)
		}
		if item.AssetID != "" {
			items = append(items, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return items, nil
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
