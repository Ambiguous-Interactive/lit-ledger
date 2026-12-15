package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	insertLibraryReturningIDSQL = `
		INSERT INTO libraries (name, description, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`

	updateLibrarySQL = `
		UPDATE libraries
		SET name = ?, description = ?, updated_at = ?
		WHERE id = ?`

	selectLibraryByIDSQL = `
		SELECT id, name, description, created_by_user_id, created_at, updated_at
		FROM libraries
		WHERE id = ?`

	upsertLibraryMembershipSQL = `
		INSERT INTO library_memberships (
			library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		`

	selectLibraryMembershipByIDsSQL = `
		SELECT library_id, user_id, role, granted_by_user_id, revoked_at, created_at, updated_at
		FROM library_memberships
		WHERE library_id = ? AND user_id = ?`
)

type libraryMutationQueryer interface {
	sqlContextExecutor
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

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
	return createLibrary(ctx, r.db.Dialect(), r.db.Writer(), library)
}

// CreateWithAudit inserts a shared library and records its audit row in the
// same transaction.
func (r *LibraryRepository) CreateWithAudit(ctx context.Context, library *models.Library, event models.AuditEvent) (int64, error) {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin library create transaction: %w", err)
	}
	defer tx.Rollback()

	id, err := createLibrary(ctx, r.db.Dialect(), tx, library)
	if err != nil {
		return 0, err
	}
	ensureLibraryAuditTarget(&event, id)
	if err := recordAuditEventTx(ctx, r.db, tx, event); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit library create transaction: %w", err)
	}
	return id, nil
}

// GetByID retrieves a shared library by ID.
func (r *LibraryRepository) GetByID(ctx context.Context, libraryID int64) (*models.Library, error) {
	if err := requirePositiveLibraryID("library repository", libraryID); err != nil {
		return nil, err
	}
	query := selectLibraryByIDQuery(r.db.Dialect(), false)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	return scanLibrary(r.db.Reader().QueryRowContext(ctx, query, libraryID))
}

// Update rewrites mutable shared-library metadata.
func (r *LibraryRepository) Update(ctx context.Context, library *models.Library) error {
	return updateLibrary(ctx, r.db.Dialect(), r.db.Writer(), library)
}

// UpdateWithAudit rewrites mutable shared-library metadata and records its
// audit row in the same transaction.
func (r *LibraryRepository) UpdateWithAudit(ctx context.Context, library *models.Library, event models.AuditEvent) error {
	if library == nil {
		return fmt.Errorf("library is nil")
	}
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin library update transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := getLibraryForMutation(ctx, r.db.Dialect(), tx, library.ID); err != nil {
		return err
	}
	if err := updateLibrary(ctx, r.db.Dialect(), tx, library); err != nil {
		return err
	}
	ensureLibraryAuditTarget(&event, library.ID)
	if err := recordAuditEventTx(ctx, r.db, tx, event); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit library update transaction: %w", err)
	}
	return nil
}

// List returns all shared libraries ordered by ID.
func (r *LibraryRepository) List(ctx context.Context, limit, offset int) ([]models.Library, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := "SELECT COUNT(*) FROM libraries"
	var total int
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting libraries: %w", err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, description, created_by_user_id, created_at, updated_at
		FROM libraries
		ORDER BY id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing libraries (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()
	libraries, err := scanLibraryRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return libraries, total, nil
}

// ListVisibleToUser returns libraries with an active membership for the user.
func (r *LibraryRepository) ListVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.Library, int, error) {
	if err := requirePositiveUserID("library repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`
		SELECT COUNT(*)
		FROM libraries l
		INNER JOIN library_memberships lm ON lm.library_id = l.id
		WHERE lm.user_id = ? AND lm.role <> ? AND lm.revoked_at IS NULL`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, userID, models.InvitationRoleRevoked).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible libraries for user %d: %w", userID, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT l.id, l.name, l.description, l.created_by_user_id, l.created_at, l.updated_at
		FROM libraries l
		INNER JOIN library_memberships lm ON lm.library_id = l.id
		WHERE lm.user_id = ? AND lm.role <> ? AND lm.revoked_at IS NULL
		ORDER BY l.id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, userID, models.InvitationRoleRevoked, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible libraries for user %d (limit=%d offset=%d): %w", userID, limit, offset, err)
	}
	defer rows.Close()
	libraries, err := scanLibraryRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return libraries, total, nil
}

func createLibrary(ctx context.Context, d dialect.Dialect, queryer libraryMutationQueryer, library *models.Library) (int64, error) {
	if err := validateLibraryForWrite(library); err != nil {
		return 0, err
	}
	now := models.Now()
	library.CreatedAt = now
	library.UpdatedAt = now
	library.Name = strings.TrimSpace(library.Name)
	library.Description = strings.TrimSpace(library.Description)

	query := d.RewritePlaceholders(insertLibraryReturningIDSQL)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library fields are still bound as parameters
	err := queryer.QueryRowContext(ctx,
		query,
		library.Name,
		nullString(library.Description),
		nullInt64Ptr(library.CreatedByUserID),
		library.CreatedAt,
		library.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting library: %w", err)
	}
	library.ID = id
	return id, nil
}

func updateLibrary(ctx context.Context, d dialect.Dialect, execer sqlContextExecutor, library *models.Library) error {
	if err := validateLibraryForWrite(library); err != nil {
		return err
	}
	if err := requirePositiveLibraryID("library repository", library.ID); err != nil {
		return err
	}
	library.Name = strings.TrimSpace(library.Name)
	library.Description = strings.TrimSpace(library.Description)
	library.UpdatedAt = models.Now()

	query := d.RewritePlaceholders(updateLibrarySQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library fields are still bound as parameters
	result, err := execer.ExecContext(ctx, query, library.Name, nullString(library.Description), library.UpdatedAt, library.ID)
	if err != nil {
		return fmt.Errorf("updating library %d: %w", library.ID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking library update rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("library %d: %w", library.ID, ErrNotFound)
	}
	return nil
}

func validateLibraryForWrite(library *models.Library) error {
	if library == nil {
		return fmt.Errorf("library is nil")
	}
	if strings.TrimSpace(library.Name) == "" {
		return fmt.Errorf("library repository: name is required")
	}
	if library.CreatedByUserID != nil {
		if err := requirePositiveUserID("library repository", *library.CreatedByUserID); err != nil {
			return err
		}
	}
	return nil
}

func selectLibraryByIDQuery(d dialect.Dialect, forUpdate bool) string {
	lockClause := ""
	if forUpdate && d.Name() == dialect.NamePostgres {
		lockClause = " FOR UPDATE"
	}
	return d.RewritePlaceholders(selectLibraryByIDSQL + lockClause)
}

func getLibraryForMutation(ctx context.Context, d dialect.Dialect, queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, libraryID int64) (*models.Library, error) {
	if err := requirePositiveLibraryID("library repository", libraryID); err != nil {
		return nil, err
	}
	query := selectLibraryByIDQuery(d, true)
	//#nosec G701 -- query is repository-owned SQL plus a fixed dialect-selected lock clause; id is still bound as a parameter
	return scanLibrary(queryer.QueryRowContext(ctx, query, libraryID))
}

func ensureLibraryAuditTarget(event *models.AuditEvent, libraryID int64) {
	if event.LibraryID == nil {
		event.LibraryID = auditEventInt64Ptr(libraryID)
	}
	if event.TargetType == "" {
		event.TargetType = models.AuditTargetLibrary
	}
	if event.TargetID == "" {
		event.TargetID = models.FormatLibraryScope(libraryID)
	}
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

// UpsertWithAudit creates or replaces the user's role binding and records the
// corresponding audit event in the same transaction.
func (r *LibraryMembershipRepository) UpsertWithAudit(ctx context.Context, membership *models.LibraryMembership, event models.AuditEvent) error {
	if err := validateLibraryMembershipForUpsert(membership); err != nil {
		return err
	}
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin library membership audit transaction: %w", err)
	}
	defer tx.Rollback()
	// Account erasure locks the user before deleting memberships.
	activeUserErr := requireActiveMembershipTargetUser(ctx, r.db.Dialect(), tx, membership.UserID)
	if activeUserErr != nil && !errors.Is(activeUserErr, ErrNotFound) {
		return activeUserErr
	}
	previous, err := getLibraryMembershipForMutation(ctx, r.db.Dialect(), tx, membership.LibraryID, membership.UserID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if libraryMembershipActiveRoleMatches(previous, membership.Role) {
		return nil
	}
	if membership.Role == models.InvitationRoleRevoked {
		if previous == nil || previous.Role == models.InvitationRoleRevoked || previous.RevokedAt != nil {
			return ErrNotFound
		}
		membership.GrantedByUserID = previous.GrantedByUserID
	} else if activeUserErr != nil {
		return activeUserErr
	}
	changed, err := writeLibraryMembership(ctx, r.db.Dialect(), tx, membership, false)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	event.Metadata = libraryMembershipAuditMetadata(event.Metadata, previous, membership.Role)
	if err := recordAuditEventTx(ctx, r.db, tx, event); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit library membership audit transaction: %w", err)
	}
	return nil
}

func getLibraryMembershipForMutation(ctx context.Context, d dialect.Dialect, queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, libraryID, userID int64) (*models.LibraryMembership, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return nil, err
	}
	lockClause := ""
	if d.Name() == dialect.NamePostgres {
		lockClause = " FOR UPDATE"
	}
	query := d.RewritePlaceholders(selectLibraryMembershipByIDsSQL + lockClause)
	//#nosec G701 -- query is repository-owned SQL plus a fixed dialect-selected lock clause; ids are still bound as parameters
	membership, err := scanLibraryMembershipRow(queryer.QueryRowContext(ctx, query, libraryID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("locking library membership for mutation: %w", err)
	}
	return membership, nil
}

func requireActiveMembershipTargetUser(ctx context.Context, d dialect.Dialect, queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, userID int64) error {
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return err
	}
	lockClause := ""
	if d.Name() == dialect.NamePostgres {
		// Serialize account status changes without blocking foreign-key checks
		// on concurrent session inserts.
		lockClause = " FOR NO KEY UPDATE"
	}
	query := d.RewritePlaceholders("SELECT status FROM users WHERE id = ?" + lockClause)
	var status string
	//#nosec G701 -- query is repository-owned SQL plus a fixed dialect-selected lock clause; user id is still bound as a parameter
	err := queryer.QueryRowContext(ctx, query, userID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("locking membership target user %d: %w", userID, err)
	}
	if status != models.UserStatusActive {
		return ErrNotFound
	}
	return nil
}

func libraryMembershipAuditMetadata(existing map[string]string, previous *models.LibraryMembership, newRole string) map[string]string {
	metadata := make(map[string]string, len(existing)+2)
	for key, value := range existing {
		metadata[key] = value
	}
	if previous != nil {
		metadata["previousRole"] = previous.Role
	}
	metadata["newRole"] = newRole
	return metadata
}

func libraryMembershipActiveRoleMatches(previous *models.LibraryMembership, role string) bool {
	return previous != nil &&
		role != models.InvitationRoleRevoked &&
		previous.Role == role &&
		previous.RevokedAt == nil
}

// Get retrieves one library membership by library and user.
func (r *LibraryMembershipRepository) Get(ctx context.Context, libraryID, userID int64) (*models.LibraryMembership, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(selectLibraryMembershipByIDsSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	return scanLibraryMembership(r.db.Reader().QueryRowContext(ctx, query, libraryID, userID))
}

// GetWithUser retrieves one library membership with user summary fields.
func (r *LibraryMembershipRepository) GetWithUser(ctx context.Context, libraryID, userID int64) (*models.LibraryMembershipWithUser, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("library membership repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT lm.library_id, lm.user_id, lm.role, lm.granted_by_user_id, lm.revoked_at, lm.created_at, lm.updated_at,
			u.display_name, u.email, u.status
		FROM library_memberships lm
		INNER JOIN users u ON u.id = lm.user_id
		WHERE lm.library_id = ? AND lm.user_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	membership, err := scanLibraryMembershipWithUserRow(r.db.Reader().QueryRowContext(ctx, query, libraryID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning library membership detail: %w", err)
	}
	return membership, nil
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

// ListByLibraryWithUsers returns every membership for one library with user
// summary fields needed by membership-management surfaces.
func (r *LibraryMembershipRepository) ListByLibraryWithUsers(ctx context.Context, libraryID int64) ([]models.LibraryMembershipWithUser, error) {
	if err := requirePositiveLibraryID("library membership repository", libraryID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT lm.library_id, lm.user_id, lm.role, lm.granted_by_user_id, lm.revoked_at, lm.created_at, lm.updated_at,
			u.display_name, u.email, u.status
		FROM library_memberships lm
		INNER JOIN users u ON u.id = lm.user_id
		WHERE lm.library_id = ?
		ORDER BY lm.user_id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, libraryID)
	if err != nil {
		return nil, fmt.Errorf("listing library membership details for library %d: %w", libraryID, err)
	}
	defer rows.Close()
	return scanLibraryMembershipWithUserRows(rows)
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
	_, err := writeLibraryMembership(ctx, d, execer, membership, false)
	return err
}

func writeLibraryMembership(ctx context.Context, d dialect.Dialect, execer sqlContextExecutor, membership *models.LibraryMembership, preserveHigherRole bool) (bool, error) {
	if err := validateLibraryMembershipForUpsert(membership); err != nil {
		return false, err
	}
	now := models.Now()
	createdAt := membership.CreatedAt
	if createdAt.Time.IsZero() {
		createdAt = now
	}
	revokedAt := membership.RevokedAt
	if membership.Role == models.InvitationRoleRevoked && revokedAt == nil {
		revokedAt = &now
	}
	updatedAt := now

	update := `
			role = excluded.role,
			granted_by_user_id = CASE
				WHEN excluded.role = 'revoked' THEN library_memberships.granted_by_user_id
				ELSE excluded.granted_by_user_id
			END,
			revoked_at = excluded.revoked_at,
			updated_at = excluded.updated_at
		WHERE (library_memberships.role <> excluded.role
			OR (library_memberships.revoked_at IS NULL AND excluded.revoked_at IS NOT NULL)
			OR (library_memberships.revoked_at IS NOT NULL AND excluded.revoked_at IS NULL))`
	if preserveHigherRole {
		update += `
			AND (library_memberships.revoked_at IS NOT NULL
				OR library_memberships.role IN ('revoked', 'reader')
				OR excluded.role = 'library_admin')`
	}
	query := d.RewritePlaceholders(upsertLibraryMembershipSQL + d.OnConflictDoUpdate(" (library_id, user_id)", update))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; membership fields are still bound as parameters
	result, err := execer.ExecContext(ctx,
		query,
		membership.LibraryID,
		membership.UserID,
		membership.Role,
		nullInt64Ptr(membership.GrantedByUserID),
		nullUnixTimePtr(revokedAt),
		createdAt,
		updatedAt,
	)
	if err != nil {
		return false, fmt.Errorf("upserting library membership: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("checking library membership upsert rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return false, nil
	}
	membership.CreatedAt = createdAt
	membership.RevokedAt = revokedAt
	membership.UpdatedAt = updatedAt
	return true, nil
}

func validateLibraryMembershipForUpsert(membership *models.LibraryMembership) error {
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
	if membership.Role != models.InvitationRoleRevoked && membership.RevokedAt != nil {
		return fmt.Errorf("library membership repository: revoked_at requires revoked role")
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

func scanLibraryRows(rows *sql.Rows) ([]models.Library, error) {
	var libraries []models.Library
	for rows.Next() {
		library, err := scanLibrary(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning library row: %w", err)
		}
		libraries = append(libraries, *library)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating library rows: %w", err)
	}
	return libraries, nil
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

func scanLibraryMembershipWithUserRows(rows *sql.Rows) ([]models.LibraryMembershipWithUser, error) {
	var memberships []models.LibraryMembershipWithUser
	for rows.Next() {
		membership, err := scanLibraryMembershipWithUserRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning library membership detail row: %w", err)
		}
		memberships = append(memberships, *membership)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating library membership detail rows: %w", err)
	}
	return memberships, nil
}

func scanLibraryMembershipWithUserRow(row interface {
	Scan(dest ...any) error
}) (*models.LibraryMembershipWithUser, error) {
	var membership models.LibraryMembershipWithUser
	var grantedByUserID, revokedAt sql.NullInt64
	var userEmail sql.NullString
	if err := row.Scan(
		&membership.LibraryID,
		&membership.UserID,
		&membership.Role,
		&grantedByUserID,
		&revokedAt,
		&membership.CreatedAt,
		&membership.UpdatedAt,
		&membership.UserDisplayName,
		&userEmail,
		&membership.UserStatus,
	); err != nil {
		return nil, err
	}
	membership.GrantedByUserID = toInt64Ptr(grantedByUserID)
	membership.RevokedAt = toUnixTimePtr(revokedAt)
	membership.UserEmail = userEmail.String
	return &membership, nil
}
