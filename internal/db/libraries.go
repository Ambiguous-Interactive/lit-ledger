package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	insertLibraryReturningIDSQL = `
		INSERT INTO libraries (name, description, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`

	upsertLibraryMembershipSQL = `
		INSERT INTO library_memberships (
			library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(library_id, user_id) DO UPDATE SET
			role = excluded.role,
			granted_by_user_id = excluded.granted_by_user_id,
			revoked_at = excluded.revoked_at,
			updated_at = excluded.updated_at`
)

// LibraryRepository provides database operations for shared libraries.
type LibraryRepository struct {
	db *DB
}

// NewLibraryRepository returns a LibraryRepository backed by the given DB.
func NewLibraryRepository(db *DB) *LibraryRepository {
	return &LibraryRepository{db: db}
}

// Create inserts a shared library and returns its ID.
func (r *LibraryRepository) Create(ctx context.Context, library *models.Library) (int64, error) {
	if library == nil {
		return 0, fmt.Errorf("library is nil")
	}
	if strings.TrimSpace(library.Name) == "" {
		return 0, fmt.Errorf("library repository: name is required")
	}
	if library.CreatedByUserID != nil {
		if err := requirePositiveUserID("library repository", *library.CreatedByUserID); err != nil {
			return 0, err
		}
	}
	now := models.Now()
	library.CreatedAt = now
	library.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(insertLibraryReturningIDSQL)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		strings.TrimSpace(library.Name),
		nullString(library.Description),
		nullInt64Ptr(library.CreatedByUserID),
		library.CreatedAt,
		library.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting library: %w", err)
	}
	library.ID = id
	library.Name = strings.TrimSpace(library.Name)
	return id, nil
}

// GetByID retrieves a shared library by ID.
func (r *LibraryRepository) GetByID(ctx context.Context, libraryID int64) (*models.Library, error) {
	if err := requirePositiveLibraryID("library repository", libraryID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, description, created_by_user_id, created_at, updated_at
		FROM libraries
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	return scanLibrary(r.db.Reader().QueryRowContext(ctx, query, libraryID))
}

// LibraryMembershipRepository provides database operations for library roles.
type LibraryMembershipRepository struct {
	db *DB
}

// NewLibraryMembershipRepository returns a LibraryMembershipRepository backed
// by the given DB.
func NewLibraryMembershipRepository(db *DB) *LibraryMembershipRepository {
	return &LibraryMembershipRepository{db: db}
}

// Upsert creates or replaces the user's role binding for one library.
func (r *LibraryMembershipRepository) Upsert(ctx context.Context, membership *models.LibraryMembership) error {
	return upsertLibraryMembership(ctx, r.db.Dialect(), r.db.Writer(), membership)
}

// Get retrieves one library membership by library and user.
func (r *LibraryMembershipRepository) Get(ctx context.Context, libraryID, userID int64) (*models.LibraryMembership, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		FROM library_memberships
		WHERE library_id = ? AND user_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	return scanLibraryMembership(r.db.Reader().QueryRowContext(ctx, query, libraryID, userID))
}

// ListByLibrary returns every membership for one library, ordered by user ID.
func (r *LibraryMembershipRepository) ListByLibrary(ctx context.Context, libraryID int64) ([]models.LibraryMembership, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		FROM library_memberships
		WHERE library_id = ?
		ORDER BY user_id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, libraryID)
	if err != nil {
		return nil, fmt.Errorf("listing library memberships for library %d: %w", libraryID, err)
	}
	defer rows.Close()
	return scanLibraryMembershipRows(rows)
}

// ListByUser returns every library membership for one user, ordered by library ID.
func (r *LibraryMembershipRepository) ListByUser(ctx context.Context, userID int64) ([]models.LibraryMembership, error) {
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		FROM library_memberships
		WHERE user_id = ?
		ORDER BY library_id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing library memberships for user %d: %w", userID, err)
	}
	defer rows.Close()
	return scanLibraryMembershipRows(rows)
}

func upsertLibraryMembership(ctx context.Context, d dialect.Dialect, execer sqlContextExecutor, membership *models.LibraryMembership) error {
	if membership == nil {
		return fmt.Errorf("library membership is nil")
	}
	if err := requirePositiveLibraryID("library membership repository", membership.LibraryID); err != nil {
		return err
	}
	if err := requirePositiveUserID("library membership repository", membership.UserID); err != nil {
		return err
	}
	if !models.IsLibraryMembershipRole(membership.Role) {
		return fmt.Errorf("library membership repository: invalid role %q", membership.Role)
	}
	if membership.GrantedByUserID != nil {
		if err := requirePositiveUserID("library membership repository", *membership.GrantedByUserID); err != nil {
			return err
		}
	}
	now := models.Now()
	if membership.CreatedAt.Time.IsZero() {
		membership.CreatedAt = now
	}
	if membership.Role == models.InvitationRoleRevoked && membership.RevokedAt == nil {
		membership.RevokedAt = &now
	}
	if membership.Role != models.InvitationRoleRevoked && membership.RevokedAt != nil {
		return fmt.Errorf("library membership repository: revoked_at requires revoked role")
	}
	membership.UpdatedAt = now

	query := d.RewritePlaceholders(upsertLibraryMembershipSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; membership fields are still bound as parameters
	if _, err := execer.ExecContext(ctx,
		query,
		membership.LibraryID,
		membership.UserID,
		membership.Role,
		nullInt64Ptr(membership.GrantedByUserID),
		nullUnixTimePtr(membership.RevokedAt),
		membership.CreatedAt,
		membership.UpdatedAt,
	); err != nil {
		return fmt.Errorf("upserting library membership: %w", err)
	}
	return nil
}

func parseCanonicalLibraryScopeID(scope string) (int64, error) {
	id, err := models.ParseLibraryScopeID(scope)
	if err != nil {
		return 0, fmt.Errorf("canonical library scope %q: %w", scope, ErrNotFound)
	}
	return id, nil
}

func requireLibraryExists(ctx context.Context, d dialect.Dialect, queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, libraryID int64) error {
	if err := requirePositiveLibraryID("library repository", libraryID); err != nil {
		return err
	}
	query := d.RewritePlaceholders("SELECT 1 FROM libraries WHERE id = ?")
	var exists int
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	err := queryer.QueryRowContext(ctx, query, libraryID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("checking library %d exists: %w", libraryID, err)
	}
	return nil
}

func scanLibrary(row interface {
	Scan(dest ...any) error
}) (*models.Library, error) {
	var library models.Library
	var description sql.NullString
	var createdByUserID sql.NullInt64
	if err := row.Scan(
		&library.ID,
		&library.Name,
		&description,
		&createdByUserID,
		&library.CreatedAt,
		&library.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning library: %w", err)
	}
	library.Description = description.String
	library.CreatedByUserID = toInt64Ptr(createdByUserID)
	return &library, nil
}

func scanLibraryMembership(row interface {
	Scan(dest ...any) error
}) (*models.LibraryMembership, error) {
	membership, err := scanLibraryMembershipRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning library membership: %w", err)
	}
	return membership, nil
}

func scanLibraryMembershipRows(rows *sql.Rows) ([]models.LibraryMembership, error) {
	var memberships []models.LibraryMembership
	for rows.Next() {
		membership, err := scanLibraryMembershipRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning library membership row: %w", err)
		}
		memberships = append(memberships, *membership)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating library membership rows: %w", err)
	}
	return memberships, nil
}

func scanLibraryMembershipRow(row interface {
	Scan(dest ...any) error
}) (*models.LibraryMembership, error) {
	var membership models.LibraryMembership
	var grantedByUserID, revokedAt sql.NullInt64
	if err := row.Scan(
		&membership.LibraryID,
		&membership.UserID,
		&membership.Role,
		&grantedByUserID,
		&revokedAt,
		&membership.CreatedAt,
		&membership.UpdatedAt,
	); err != nil {
		return nil, err
	}
	membership.GrantedByUserID = toInt64Ptr(grantedByUserID)
	membership.RevokedAt = toUnixTimePtr(revokedAt)
	return &membership, nil
}
