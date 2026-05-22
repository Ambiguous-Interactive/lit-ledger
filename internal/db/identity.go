package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
)

// UserRepository provides database operations for authenticated user profiles.
type UserRepository struct {
	db *DB
}

// NewUserRepository returns a UserRepository backed by the given DB.
func NewUserRepository(db *DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user and returns its ID.
func (r *UserRepository) Create(ctx context.Context, user *models.User) (int64, error) {
	if user == nil {
		return 0, fmt.Errorf("user is nil")
	}
	now := models.Now()
	if user.Status == "" {
		user.Status = models.UserStatusActive
	}
	user.CreatedAt = now
	user.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		user.DisplayName,
		nullString(user.Email),
		nullString(user.AvatarURL),
		nullString(user.AvatarAssetRef),
		user.Status,
		user.CreatedAt,
		user.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting user: %w", err)
	}
	user.ID = id
	return id, nil
}

// GetByID retrieves a user by ID.
func (r *UserRepository) GetByID(ctx context.Context, id int64) (*models.User, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at
		FROM users WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanUser(r.db.Reader().QueryRowContext(ctx, query, id))
}

// List retrieves users with pagination, ordered by ID.
func (r *UserRepository) List(ctx context.Context, limit, offset int) ([]models.User, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM users")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting users for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at
		FROM users
		ORDER BY id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing users (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var users []models.User
	for rows.Next() {
		user, err := scanUserRow(rows)
		if err != nil {
			return nil, 0, err
		}
		users = append(users, *user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating user rows: %w", err)
	}
	return users, total, nil
}

// Update modifies an existing user profile and status.
func (r *UserRepository) Update(ctx context.Context, user *models.User) error {
	if user == nil {
		return fmt.Errorf("user is nil")
	}
	user.UpdatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE users
		SET display_name = ?, email = ?, avatar_url = ?, avatar_asset_ref = ?, status = ?, updated_at = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		user.DisplayName,
		nullString(user.Email),
		nullString(user.AvatarURL),
		nullString(user.AvatarAssetRef),
		user.Status,
		user.UpdatedAt,
		user.ID,
	)
	if err != nil {
		return fmt.Errorf("updating user: %w", err)
	}
	return requireRowsAffected(result, "user", user.ID)
}

// IdentityBootstrapRepository provides atomic first-admin bootstrap operations.
type IdentityBootstrapRepository struct {
	db *DB
}

// NewIdentityBootstrapRepository returns an IdentityBootstrapRepository backed by the given DB.
func NewIdentityBootstrapRepository(db *DB) *IdentityBootstrapRepository {
	return &IdentityBootstrapRepository{db: db}
}

// Status reports whether first-admin bootstrap has already completed.
func (r *IdentityBootstrapRepository) Status(ctx context.Context) (bool, error) {
	query := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM identity_bootstrap WHERE id = ?")
	var count int
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, 1).Scan(&count); err != nil {
		return false, fmt.Errorf("checking identity bootstrap status: %w", err)
	}
	return count > 0, nil
}

// BootstrapFirstAdmin creates the first instance admin and its initial session
// in a single transaction. If bootstrap has already completed, ErrDuplicate is
// returned and no user/session/admin rows are committed.
func (r *IdentityBootstrapRepository) BootstrapFirstAdmin(ctx context.Context, user *models.User, session *models.Session) (*models.InstanceAdmin, error) {
	if user == nil {
		return nil, fmt.Errorf("user is nil")
	}
	if session == nil {
		return nil, fmt.Errorf("session is nil")
	}
	if err := validateSessionTokenHash(session.TokenHash); err != nil {
		return nil, err
	}
	now := models.Now()
	if user.Status == "" {
		user.Status = models.UserStatusActive
	}
	user.CreatedAt = now
	user.UpdatedAt = now
	session.CreatedAt = now
	session.UpdatedAt = now

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin identity bootstrap transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	insertUser := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var userID int64
	//#nosec G701 -- insertUser is repository-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	if err := tx.QueryRowContext(ctx,
		insertUser,
		user.DisplayName,
		nullString(user.Email),
		nullString(user.AvatarURL),
		nullString(user.AvatarAssetRef),
		user.Status,
		user.CreatedAt,
		user.UpdatedAt,
	).Scan(&userID); err != nil {
		return nil, fmt.Errorf("inserting bootstrap user: %w", err)
	}

	// Phase 5 (Per-User Profiles And Data Migration): backfill existing
	// single-user content to the bootstrap admin. This is the
	// "migrate, THEN bootstrap" half of a dual-path backfill: when migrations
	// 030/031 (SQLite) / 032/033 (Postgres) ran, identity_bootstrap was empty,
	// so their own backfill subquery yielded NULL and left pre-existing rating/
	// review/reading_status rows AND push_subscriptions/device_registrations rows
	// orphaned (user_id = NULL). The first admin inherits all of that legacy
	// content: stamp every orphan (NULL-user) row with the freshly-inserted
	// admin's user id. (The complementary "already-bootstrapped, THEN migrate"
	// path is handled inside migrations 030-033 themselves, which stamp
	// pre-existing rows directly from the already-completed identity_bootstrap
	// row; those instances never re-enter this function, so the migration is
	// their only backfill.) This runs inside the same transaction as the
	// user/admin/session inserts so backfill is atomic with bootstrap (a
	// rollback un-stamps the rows along with the user). It cannot collide on any
	// unique constraint: the reading-data tables' composite UNIQUE(user_id,
	// book_id) is satisfied because the pre-migration UNIQUE(book_id) guaranteed
	// at most one row per book, and the push/device migrations (031/033) are
	// purely additive — endpoint/device_token stay globally unique and user_id
	// carries no unique constraint, so stamping them all to one user is always
	// accepted.
	for _, table := range []string{"user_ratings", "user_reviews", "reading_status", "push_subscriptions", "device_registrations"} {
		backfill := r.db.Dialect().RewritePlaceholders(
			"UPDATE " + table + " SET user_id = ? WHERE user_id IS NULL")
		//#nosec G701 -- backfill table name is a repository-owned constant from a fixed allow-list; user id is still bound as a parameter
		if _, err := tx.ExecContext(ctx, backfill, userID); err != nil {
			return nil, fmt.Errorf("backfilling %s to bootstrap admin: %w", table, err)
		}
	}

	admin := &models.InstanceAdmin{
		UserID:    userID,
		Bootstrap: true,
		GrantedAt: now,
	}
	insertAdmin := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, ?, ?, ?)`)
	//#nosec G701 -- insertAdmin is repository-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
	if _, err := tx.ExecContext(ctx, insertAdmin, admin.UserID, nullInt64Ptr(admin.GrantedByUserID), boolToInt(admin.Bootstrap), admin.GrantedAt); err != nil {
		return nil, fmt.Errorf("inserting bootstrap instance admin: %w", err)
	}

	insertSession := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var sessionID int64
	//#nosec G701 -- insertSession is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	if err := tx.QueryRowContext(ctx,
		insertSession,
		session.TokenHash,
		userID,
		session.ExpiresAt,
		nullUnixTimePtr(session.RevokedAt),
		nullString(session.UserAgent),
		nullString(session.IPAddress),
		nullInt64Ptr(session.LineageID),
		nullUnixTimePtr(session.AbsoluteExpiresAt),
		session.CreatedAt,
		session.UpdatedAt,
	).Scan(&sessionID); err != nil {
		return nil, fmt.Errorf("inserting bootstrap session: %w", err)
	}

	insertBootstrap := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at)
		VALUES (?, ?, ?)`)
	//#nosec G701 -- insertBootstrap is repository-owned SQL passed through the fixed dialect placeholder rewriter; singleton id and user id are still bound as parameters
	if _, err := tx.ExecContext(ctx, insertBootstrap, 1, userID, now); err != nil {
		if IsUniqueConstraintErr(err) || isIdentityBootstrapSingletonErr(err) {
			return nil, fmt.Errorf("identity bootstrap: %w", ErrDuplicate)
		}
		return nil, fmt.Errorf("marking identity bootstrap complete: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit identity bootstrap transaction: %w", err)
	}
	user.ID = userID
	session.UserID = userID
	session.ID = sessionID
	return admin, nil
}

// RedeemInvitation atomically materializes an invited account from a
// single-use invitation: it inserts the user, optionally inserts an
// instance-admin grant, guards the invitation update (so concurrent
// redemptions collapse to one winner), and inserts the initial bearer
// session. All inserts share one transaction so a guard miss
// (already-redeemed, revoked, or expired invitation) rolls back the
// freshly-inserted user/admin/session rows.
//
// Concurrency guarantee: the UPDATE on `invitations` is the single
// source of truth for redemption uniqueness. Two concurrent
// transactions both see the row as redeemable in their snapshot, but
// only one succeeds the conditional UPDATE: the loser's
// `RowsAffected()` returns 0 and the loser receives ErrNotFound, which
// the service layer translates into "already redeemed" once it
// re-reads the row. Postgres sequence gaps left by rolled-back user
// inserts are acceptable.
//
// Library role/scope membership grants are deferred to Phase 6 — see
// the TODO marker below for the exact insertion point.
func (r *IdentityBootstrapRepository) RedeemInvitation(
	ctx context.Context,
	invitationTokenHash string,
	user *models.User,
	session *models.Session,
	grantInstanceAdmin bool,
	grantedByUserID *int64,
) (*models.InstanceAdmin, error) {
	if user == nil {
		return nil, fmt.Errorf("user is nil")
	}
	if session == nil {
		return nil, fmt.Errorf("session is nil")
	}
	if err := validateInvitationTokenHash(invitationTokenHash); err != nil {
		return nil, err
	}
	if err := validateSessionTokenHash(session.TokenHash); err != nil {
		return nil, err
	}

	now := models.Now()
	if user.Status == "" {
		user.Status = models.UserStatusActive
	}
	user.CreatedAt = now
	user.UpdatedAt = now
	session.CreatedAt = now
	session.UpdatedAt = now

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin invitation redemption transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	insertUser := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var userID int64
	//#nosec G701 -- insertUser is repository-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	if err := tx.QueryRowContext(ctx,
		insertUser,
		user.DisplayName,
		nullString(user.Email),
		nullString(user.AvatarURL),
		nullString(user.AvatarAssetRef),
		user.Status,
		user.CreatedAt,
		user.UpdatedAt,
	).Scan(&userID); err != nil {
		return nil, fmt.Errorf("inserting redeemed invitation user: %w", err)
	}

	var admin *models.InstanceAdmin
	if grantInstanceAdmin {
		admin = &models.InstanceAdmin{
			UserID:          userID,
			GrantedByUserID: grantedByUserID,
			Bootstrap:       false,
			GrantedAt:       now,
		}
		insertAdmin := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
			VALUES (?, ?, ?, ?)`)
		//#nosec G701 -- insertAdmin is repository-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
		if _, err := tx.ExecContext(ctx, insertAdmin, admin.UserID, nullInt64Ptr(admin.GrantedByUserID), boolToInt(admin.Bootstrap), admin.GrantedAt); err != nil {
			return nil, fmt.Errorf("inserting redeemed invitation instance admin: %w", err)
		}
	}

	// TODO(PHASE_6_MEMBERSHIP_BACKFILL): For non-instance-admin roles
	// (library_admin/contributor/reader), insert the corresponding
	// library role/scope membership row here once the membership
	// repository lands. Until then, library-role redemptions create the
	// user/session but defer the actual library grant.

	redeemQuery := r.db.Dialect().RewritePlaceholders(`
		UPDATE invitations
		SET redeemed_at = ?, redeemed_by_user_id = ?, updated_at = ?
		WHERE token_hash = ? AND redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?`)
	//#nosec G701 -- redeemQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; redemption fields and token hash are still bound as parameters
	result, err := tx.ExecContext(ctx, redeemQuery, now, userID, now, invitationTokenHash, now)
	if err != nil {
		return nil, fmt.Errorf("marking invitation redeemed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("getting rows affected for invitation redemption: %w", err)
	}
	if affected != 1 {
		return nil, ErrNotFound
	}

	insertSession := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var sessionID int64
	//#nosec G701 -- insertSession is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	if err := tx.QueryRowContext(ctx,
		insertSession,
		session.TokenHash,
		userID,
		session.ExpiresAt,
		nullUnixTimePtr(session.RevokedAt),
		nullString(session.UserAgent),
		nullString(session.IPAddress),
		nullInt64Ptr(session.LineageID),
		nullUnixTimePtr(session.AbsoluteExpiresAt),
		session.CreatedAt,
		session.UpdatedAt,
	).Scan(&sessionID); err != nil {
		return nil, fmt.Errorf("inserting redeemed invitation session: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit invitation redemption transaction: %w", err)
	}
	user.ID = userID
	session.UserID = userID
	session.ID = sessionID
	return admin, nil
}

func isIdentityBootstrapSingletonErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "identity_bootstrap") &&
		(strings.Contains(msg, "UNIQUE constraint failed") ||
			strings.Contains(msg, "duplicate key value violates unique constraint"))
}

// InstanceAdminRepository provides database operations for instance-wide admins.
type InstanceAdminRepository struct {
	db *DB
}

// NewInstanceAdminRepository returns an InstanceAdminRepository backed by the given DB.
func NewInstanceAdminRepository(db *DB) *InstanceAdminRepository {
	return &InstanceAdminRepository{db: db}
}

// GetByUserID retrieves an instance-admin grant by user ID.
func (r *InstanceAdminRepository) GetByUserID(ctx context.Context, userID int64) (*models.InstanceAdmin, error) {
	if err := requirePositiveUserID("instance admin repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT user_id, granted_by_user_id, bootstrap, granted_at
		FROM instance_admins WHERE user_id = ?`)
	var admin models.InstanceAdmin
	var grantedBy sql.NullInt64
	var bootstrap int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, userID).Scan(&admin.UserID, &grantedBy, &bootstrap, &admin.GrantedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning instance admin: %w", err)
	}
	admin.GrantedByUserID = toInt64Ptr(grantedBy)
	admin.Bootstrap = bootstrap != 0
	return &admin, nil
}

// GetFirstActiveUserID returns the deterministic first active instance-admin
// user ID for emergency recovery session issuance.
func (r *InstanceAdminRepository) GetFirstActiveUserID(ctx context.Context) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT u.id
		FROM instance_admins ia
		JOIN users u ON u.id = ia.user_id
		WHERE u.status = ?
		ORDER BY ia.bootstrap DESC, ia.granted_at ASC, u.id ASC
		LIMIT 1`)

	var userID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user status is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, models.UserStatusActive).Scan(&userID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("scanning active instance admin: %w", err)
	}
	return userID, nil
}

func scanUser(row interface {
	Scan(dest ...any) error
}) (*models.User, error) {
	user, err := scanUserRow(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning user: %w", err)
	}
	return user, nil
}

func scanUserRow(row interface {
	Scan(dest ...any) error
}) (*models.User, error) {
	var user models.User
	var email, avatarURL, avatarAssetRef sql.NullString
	if err := row.Scan(
		&user.ID,
		&user.DisplayName,
		&email,
		&avatarURL,
		&avatarAssetRef,
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	); err != nil {
		return nil, err
	}
	user.Email = email.String
	user.AvatarURL = avatarURL.String
	user.AvatarAssetRef = avatarAssetRef.String
	return &user, nil
}

// ExternalIdentityRepository provides database operations for provider identities.
type ExternalIdentityRepository struct {
	db *DB
}

// NewExternalIdentityRepository returns an ExternalIdentityRepository backed by the given DB.
func NewExternalIdentityRepository(db *DB) *ExternalIdentityRepository {
	return &ExternalIdentityRepository{db: db}
}

// Create inserts a new external identity and returns its ID.
func (r *ExternalIdentityRepository) Create(ctx context.Context, identity *models.ExternalIdentity) (int64, error) {
	if identity == nil {
		return 0, fmt.Errorf("external identity is nil")
	}
	if err := requirePositiveUserID("external identity repository", identity.UserID); err != nil {
		return 0, err
	}
	now := models.Now()
	identity.CreatedAt = now
	identity.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO external_identities (user_id, provider, issuer, subject, email_snapshot, last_login_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; identity fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		identity.UserID,
		identity.Provider,
		identity.Issuer,
		identity.Subject,
		nullString(identity.EmailSnapshot),
		nullUnixTimePtr(identity.LastLoginAt),
		identity.CreatedAt,
		identity.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting external identity: %w", err)
	}
	identity.ID = id
	return id, nil
}

// GetByID retrieves an external identity by ID.
func (r *ExternalIdentityRepository) GetByID(ctx context.Context, id int64) (*models.ExternalIdentity, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, user_id, provider, issuer, subject, email_snapshot, last_login_at, created_at, updated_at
		FROM external_identities WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanExternalIdentity(r.db.Reader().QueryRowContext(ctx, query, id))
}

// GetByProviderIssuerSubject retrieves an external identity by its stable provider key.
func (r *ExternalIdentityRepository) GetByProviderIssuerSubject(ctx context.Context, provider, issuer, subject string) (*models.ExternalIdentity, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, user_id, provider, issuer, subject, email_snapshot, last_login_at, created_at, updated_at
		FROM external_identities
		WHERE provider = ? AND issuer = ? AND subject = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; identity key values are still bound as parameters
	return scanExternalIdentity(r.db.Reader().QueryRowContext(ctx, query, provider, issuer, subject))
}

// ListByUserID retrieves all external identities for a user.
func (r *ExternalIdentityRepository) ListByUserID(ctx context.Context, userID int64) ([]models.ExternalIdentity, error) {
	if err := requirePositiveUserID("external identity repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, user_id, provider, issuer, subject, email_snapshot, last_login_at, created_at, updated_at
		FROM external_identities
		WHERE user_id = ?
		ORDER BY id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing external identities for user %d: %w", userID, err)
	}
	defer rows.Close()

	var identities []models.ExternalIdentity
	for rows.Next() {
		identity, err := scanExternalIdentityRow(rows)
		if err != nil {
			return nil, err
		}
		identities = append(identities, *identity)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating external identity rows: %w", err)
	}
	return identities, nil
}

// UpdateLastLogin updates the email snapshot and login timestamp for an identity.
func (r *ExternalIdentityRepository) UpdateLastLogin(ctx context.Context, id int64, emailSnapshot string, lastLoginAt models.UnixTime) error {
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE external_identities
		SET email_snapshot = ?, last_login_at = ?, updated_at = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; login fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, nullString(emailSnapshot), lastLoginAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("updating external identity last login: %w", err)
	}
	return requireRowsAffected(result, "external identity", id)
}

// Delete removes an external identity by ID.
func (r *ExternalIdentityRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM external_identities WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting external identity: %w", err)
	}
	return requireRowsAffected(result, "external identity", id)
}

func scanExternalIdentity(row interface {
	Scan(dest ...any) error
}) (*models.ExternalIdentity, error) {
	identity, err := scanExternalIdentityRow(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning external identity: %w", err)
	}
	return identity, nil
}

func scanExternalIdentityRow(row interface {
	Scan(dest ...any) error
}) (*models.ExternalIdentity, error) {
	var identity models.ExternalIdentity
	var emailSnapshot sql.NullString
	var lastLoginAt sql.NullInt64
	if err := row.Scan(
		&identity.ID,
		&identity.UserID,
		&identity.Provider,
		&identity.Issuer,
		&identity.Subject,
		&emailSnapshot,
		&lastLoginAt,
		&identity.CreatedAt,
		&identity.UpdatedAt,
	); err != nil {
		return nil, err
	}
	identity.EmailSnapshot = emailSnapshot.String
	identity.LastLoginAt = toUnixTimePtr(lastLoginAt)
	return &identity, nil
}

// SessionRepository provides database operations for revocable sessions.
type SessionRepository struct {
	db *DB
}

// NewSessionRepository returns a SessionRepository backed by the given DB.
func NewSessionRepository(db *DB) *SessionRepository {
	return &SessionRepository{db: db}
}

// Create inserts a new session and returns its ID.
func (r *SessionRepository) Create(ctx context.Context, session *models.Session) (int64, error) {
	if session == nil {
		return 0, fmt.Errorf("session is nil")
	}
	if err := validateSessionTokenHash(session.TokenHash); err != nil {
		return 0, err
	}
	if err := requirePositiveUserID("session repository", session.UserID); err != nil {
		return 0, err
	}
	now := models.Now()
	session.CreatedAt = now
	session.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		session.TokenHash,
		session.UserID,
		session.ExpiresAt,
		nullUnixTimePtr(session.RevokedAt),
		nullString(session.UserAgent),
		nullString(session.IPAddress),
		nullInt64Ptr(session.LineageID),
		nullUnixTimePtr(session.AbsoluteExpiresAt),
		session.CreatedAt,
		session.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting session: %w", err)
	}
	session.ID = id
	return id, nil
}

// GetByTokenHash retrieves a session by its token hash.
func (r *SessionRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*models.Session, error) {
	if err := validateSessionTokenHash(tokenHash); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at
		FROM sessions WHERE session_token_hash = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; token hash is still bound as a parameter
	return scanSession(r.db.Reader().QueryRowContext(ctx, query, tokenHash))
}

// GetByID retrieves a session by ID.
func (r *SessionRepository) GetByID(ctx context.Context, id int64) (*models.Session, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at
		FROM sessions WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanSession(r.db.Reader().QueryRowContext(ctx, query, id))
}

// ListByUserID retrieves sessions for a user, optionally including revoked sessions.
func (r *SessionRepository) ListByUserID(ctx context.Context, userID int64, includeRevoked bool) ([]models.Session, error) {
	if err := requirePositiveUserID("session repository", userID); err != nil {
		return nil, err
	}
	queryText := `
		SELECT id, session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at
		FROM sessions
		WHERE user_id = ?
		ORDER BY created_at DESC, id DESC`
	if !includeRevoked {
		queryText = `
			SELECT id, session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at
			FROM sessions
			WHERE user_id = ? AND revoked_at IS NULL
			ORDER BY created_at DESC, id DESC`
	}
	query := r.db.Dialect().RewritePlaceholders(queryText)
	//#nosec G701 -- query is selected from fixed repository-owned SQL and passed through the dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing sessions for user %d: %w", userID, err)
	}
	defer rows.Close()

	var sessions []models.Session
	for rows.Next() {
		session, err := scanSessionRow(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating session rows: %w", err)
	}
	return sessions, nil
}

// Revoke marks a session revoked by token hash.
func (r *SessionRepository) Revoke(ctx context.Context, tokenHash string, revokedAt models.UnixTime) error {
	if err := validateSessionTokenHash(tokenHash); err != nil {
		return err
	}
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE session_token_hash = ? AND revoked_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and token hash are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, tokenHash)
	if err != nil {
		return fmt.Errorf("revoking session: %w", err)
	}
	return requireRowsAffectedByKey(result, "session", tokenHash)
}

// RevokeByID marks a session revoked by ID.
func (r *SessionRepository) RevokeByID(ctx context.Context, id int64, revokedAt models.UnixTime) error {
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("revoking session %d: %w", id, err)
	}
	return requireRowsAffected(result, "session", id)
}

// RevokeFamily revokes every still-active session sharing a rotation family
// root and returns the number of rows affected. lineageRoot is the family
// root session id; members are matched by the indexable OR form
// `(lineage_id = root OR id = root)`, which collapses the root row
// (lineage_id NULL, matched via its unique PK `id = root`) together with all
// of its successors (matched via `lineage_id = root`). This is exactly
// equivalent to the COALESCE-on-family-root predicate but, because it avoids a
// function-wrapped column, it lets SQLite (OR-by-union over the lineage_id
// partial index + integer PK) and Postgres (BitmapOr) use indexes on the hot
// reuse-detection path instead of full-scanning sessions. `id` is a unique PK
// so `id = root` matches only the root, never a successor. This is the
// reuse-detection family revoke: replaying a superseded token kills the whole
// family. A zero count is NOT an error — the revoke is idempotent, so once the
// family is dead further replays affect zero rows.
func (r *SessionRepository) RevokeFamily(ctx context.Context, lineageRoot int64, revokedAt models.UnixTime) (int64, error) {
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE (lineage_id = ? OR id = ?) AND revoked_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and lineage root are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, lineageRoot, lineageRoot)
	if err != nil {
		return 0, fmt.Errorf("revoking session family %d: %w", lineageRoot, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

// Rotate atomically rotates a session: it revokes currentID and inserts
// successor in a single transaction, returning the inserted successor with
// its assigned ID. The guarded revoke (revoked_at IS NULL) makes rotation
// safe under concurrency — if currentID was already revoked (a lost
// rotation race, a logout, or reuse detection that fired first) the revoke
// affects zero rows and Rotate returns ErrNotFound without inserting a
// successor. successor.CreatedAt/UpdatedAt are stamped from now.
func (r *SessionRepository) Rotate(ctx context.Context, currentID int64, successor *models.Session, now models.UnixTime) (*models.Session, error) {
	if successor == nil {
		return nil, fmt.Errorf("successor session is nil")
	}
	if err := validateSessionTokenHash(successor.TokenHash); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("session repository", successor.UserID); err != nil {
		return nil, err
	}
	successor.CreatedAt = now
	successor.UpdatedAt = now

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin session rotation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	revokeQuery := r.db.Dialect().RewritePlaceholders(`
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL`)
	//#nosec G701 -- revokeQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := tx.ExecContext(ctx, revokeQuery, now, now, currentID)
	if err != nil {
		return nil, fmt.Errorf("revoking rotated session %d: %w", currentID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("getting rows affected for session rotation: %w", err)
	}
	if affected != 1 {
		// Lost a concurrent rotation race, or the session was already
		// revoked (logout / reuse detection). No successor is inserted.
		return nil, ErrNotFound
	}

	insertSession := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var successorID int64
	//#nosec G701 -- insertSession is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	if err := tx.QueryRowContext(ctx,
		insertSession,
		successor.TokenHash,
		successor.UserID,
		successor.ExpiresAt,
		nullUnixTimePtr(successor.RevokedAt),
		nullString(successor.UserAgent),
		nullString(successor.IPAddress),
		nullInt64Ptr(successor.LineageID),
		nullUnixTimePtr(successor.AbsoluteExpiresAt),
		successor.CreatedAt,
		successor.UpdatedAt,
	).Scan(&successorID); err != nil {
		return nil, fmt.Errorf("inserting rotated session successor: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit session rotation transaction: %w", err)
	}
	successor.ID = successorID
	return successor, nil
}

// DeleteTerminalBefore deletes sessions that are terminal (revoked or expired)
// and whose terminal time is at or older than cutoff; active sessions are never
// touched. COALESCE(revoked_at, expires_at) is portable across SQLite and
// Postgres. Returns the number of rows deleted.
func (r *SessionRepository) DeleteTerminalBefore(ctx context.Context, cutoff models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM sessions WHERE COALESCE(revoked_at, expires_at) <= ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; the cutoff is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, cutoff)
	if err != nil {
		return 0, fmt.Errorf("deleting terminal sessions: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

func scanSession(row interface {
	Scan(dest ...any) error
}) (*models.Session, error) {
	session, err := scanSessionRow(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning session: %w", err)
	}
	return session, nil
}

func scanSessionRow(row interface {
	Scan(dest ...any) error
}) (*models.Session, error) {
	var session models.Session
	var revokedAt, lineageID, absoluteExpiresAt sql.NullInt64
	var userAgent, ipAddress sql.NullString
	if err := row.Scan(
		&session.ID,
		&session.TokenHash,
		&session.UserID,
		&session.ExpiresAt,
		&revokedAt,
		&userAgent,
		&ipAddress,
		&lineageID,
		&absoluteExpiresAt,
		&session.CreatedAt,
		&session.UpdatedAt,
	); err != nil {
		return nil, err
	}
	session.RevokedAt = toUnixTimePtr(revokedAt)
	session.UserAgent = userAgent.String
	session.IPAddress = ipAddress.String
	session.LineageID = toInt64Ptr(lineageID)
	session.AbsoluteExpiresAt = toUnixTimePtr(absoluteExpiresAt)
	return &session, nil
}

func validateSessionTokenHash(tokenHash string) error {
	if !models.IsCanonicalSessionTokenHash(tokenHash) {
		return fmt.Errorf("session token hash must use canonical %s<64 lowercase hex> format", models.SessionTokenHashPrefix)
	}
	return nil
}

func validateInvitationTokenHash(tokenHash string) error {
	if !models.IsCanonicalInvitationTokenHash(tokenHash) {
		return fmt.Errorf("invitation token hash must use canonical %s<64 lowercase hex> format", models.InvitationTokenHashPrefix)
	}
	return nil
}

func validateOIDCStateHash(stateHash string) error {
	if !models.IsCanonicalOIDCStateHash(stateHash) {
		return fmt.Errorf("oidc state hash must use canonical %s<64 lowercase hex> format", models.IdentityTokenHashPrefix)
	}
	return nil
}

// OIDCAuthStateRepository provides database operations for short-lived OIDC
// authorization state.
type OIDCAuthStateRepository struct {
	db  *DB
	now func() models.UnixTime
}

// NewOIDCAuthStateRepository returns an OIDCAuthStateRepository backed by the
// given DB.
func NewOIDCAuthStateRepository(db *DB) *OIDCAuthStateRepository {
	return NewOIDCAuthStateRepositoryWithClock(db, models.Now)
}

// NewOIDCAuthStateRepositoryWithClock returns an OIDC auth-state repository
// with a caller-supplied trusted clock.
func NewOIDCAuthStateRepositoryWithClock(db *DB, now func() models.UnixTime) *OIDCAuthStateRepository {
	if now == nil {
		now = models.Now
	}
	return &OIDCAuthStateRepository{db: db, now: now}
}

func (r *OIDCAuthStateRepository) trustedNow() models.UnixTime {
	if r.now == nil {
		return models.Now()
	}
	return r.now()
}

// Create inserts a short-lived OIDC auth state and returns its ID.
func (r *OIDCAuthStateRepository) Create(ctx context.Context, state *models.OIDCAuthState) (int64, error) {
	if state == nil {
		return 0, fmt.Errorf("oidc auth state is nil")
	}
	if err := validateOIDCStateHash(state.StateHash); err != nil {
		return 0, err
	}
	if err := validateOIDCStateHash(state.NonceHash); err != nil {
		return 0, fmt.Errorf("nonce hash: %w", err)
	}
	state.CodeVerifier = strings.TrimSpace(state.CodeVerifier)
	state.RedirectURI = strings.TrimSpace(state.RedirectURI)
	if state.CodeVerifier == "" {
		return 0, fmt.Errorf("oidc code verifier is empty")
	}
	if state.RedirectURI == "" {
		return 0, fmt.Errorf("oidc redirect uri is empty")
	}
	now := r.trustedNow()
	state.CreatedAt = now
	state.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO oidc_auth_states (
			state_hash, nonce_hash, code_verifier, redirect_uri, expires_at,
			user_agent, ip_address, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; state fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		state.StateHash,
		state.NonceHash,
		state.CodeVerifier,
		state.RedirectURI,
		state.ExpiresAt,
		nullString(state.UserAgent),
		nullString(state.IPAddress),
		state.CreatedAt,
		state.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting oidc auth state: %w", err)
	}
	state.ID = id
	return id, nil
}

// Consume atomically deletes an unexpired OIDC state and returns its verifier
// material. Deleting on consume removes the PKCE code_verifier the instant it
// is used so a replay finds no row. Expired and missing states both return
// ErrNotFound; a second Consume of the same state also returns ErrNotFound
// because the row no longer exists.
func (r *OIDCAuthStateRepository) Consume(ctx context.Context, stateHash string) (*models.OIDCAuthState, error) {
	if err := validateOIDCStateHash(stateHash); err != nil {
		return nil, err
	}
	now := r.trustedNow()
	query := r.db.Dialect().RewritePlaceholders(`
		DELETE FROM oidc_auth_states
		WHERE state_hash = ? AND expires_at > ?
		RETURNING id, state_hash, nonce_hash, code_verifier, redirect_uri,
			expires_at, user_agent, ip_address, created_at, updated_at`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; state hash and timestamp are still bound as parameters
	state, err := scanOIDCAuthState(r.db.Writer().QueryRowContext(ctx, query, stateHash, now))
	if err != nil {
		return nil, err
	}
	return state, nil
}

// DeleteExpired removes expired or abandoned OIDC auth states (consumed states
// are already deleted on consume). Returns the number of rows deleted; a zero
// count is not an error.
func (r *OIDCAuthStateRepository) DeleteExpired(ctx context.Context, before models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM oidc_auth_states WHERE expires_at <= ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; the cutoff is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, before)
	if err != nil {
		return 0, fmt.Errorf("deleting expired oidc auth states: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

func scanOIDCAuthState(row interface {
	Scan(dest ...any) error
}) (*models.OIDCAuthState, error) {
	state, err := scanOIDCAuthStateRow(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning oidc auth state: %w", err)
	}
	return state, nil
}

func scanOIDCAuthStateRow(row interface {
	Scan(dest ...any) error
}) (*models.OIDCAuthState, error) {
	var state models.OIDCAuthState
	var userAgent, ipAddress sql.NullString
	if err := row.Scan(
		&state.ID,
		&state.StateHash,
		&state.NonceHash,
		&state.CodeVerifier,
		&state.RedirectURI,
		&state.ExpiresAt,
		&userAgent,
		&ipAddress,
		&state.CreatedAt,
		&state.UpdatedAt,
	); err != nil {
		return nil, err
	}
	state.UserAgent = userAgent.String
	state.IPAddress = ipAddress.String
	return &state, nil
}

// InvitationRepository provides database operations for invite records.
type InvitationRepository struct {
	db  *DB
	now func() models.UnixTime
}

// NewInvitationRepository returns an InvitationRepository backed by the given DB.
func NewInvitationRepository(db *DB) *InvitationRepository {
	return NewInvitationRepositoryWithClock(db, models.Now)
}

// NewInvitationRepositoryWithClock returns an InvitationRepository with a
// caller-supplied trusted clock.
func NewInvitationRepositoryWithClock(db *DB, now func() models.UnixTime) *InvitationRepository {
	if now == nil {
		now = models.Now
	}
	return &InvitationRepository{db: db, now: now}
}

func (r *InvitationRepository) trustedNow() models.UnixTime {
	if r.now == nil {
		return models.Now()
	}
	return r.now()
}

// Create inserts a new invitation and returns its ID.
func (r *InvitationRepository) Create(ctx context.Context, invitation *models.Invitation) (int64, error) {
	if invitation == nil {
		return 0, fmt.Errorf("invitation is nil")
	}
	if err := validateInvitationTokenHash(invitation.TokenHash); err != nil {
		return 0, err
	}
	now := models.Now()
	invitation.CreatedAt = now
	invitation.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO invitations (
			target_email, label, library_scope, role, token_hash, expires_at,
			redeemed_at, redeemed_by_user_id, revoked_at, created_by_user_id,
			created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; invitation fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		nullString(invitation.TargetEmail),
		nullString(invitation.Label),
		nullString(invitation.LibraryScope),
		invitation.Role,
		invitation.TokenHash,
		invitation.ExpiresAt,
		nullUnixTimePtr(invitation.RedeemedAt),
		nullInt64Ptr(invitation.RedeemedByUserID),
		nullUnixTimePtr(invitation.RevokedAt),
		nullInt64Ptr(invitation.CreatedByUserID),
		invitation.CreatedAt,
		invitation.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting invitation: %w", err)
	}
	invitation.ID = id
	return id, nil
}

// GetByTokenHash retrieves an invitation by token hash.
func (r *InvitationRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*models.Invitation, error) {
	if err := validateInvitationTokenHash(tokenHash); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, target_email, label, library_scope, role, token_hash, expires_at,
			redeemed_at, redeemed_by_user_id, revoked_at, created_by_user_id, created_at, updated_at
		FROM invitations WHERE token_hash = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; token hash is still bound as a parameter
	return scanInvitation(r.db.Reader().QueryRowContext(ctx, query, tokenHash))
}

// List retrieves invitations with pagination, newest first.
func (r *InvitationRepository) List(ctx context.Context, limit, offset int) ([]models.Invitation, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM invitations")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting invitations for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, target_email, label, library_scope, role, token_hash, expires_at,
			redeemed_at, redeemed_by_user_id, revoked_at, created_by_user_id, created_at, updated_at
		FROM invitations
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing invitations (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var invitations []models.Invitation
	for rows.Next() {
		invitation, err := scanInvitationRow(rows)
		if err != nil {
			return nil, 0, err
		}
		invitations = append(invitations, *invitation)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating invitation rows: %w", err)
	}
	return invitations, total, nil
}

// MarkRedeemed marks an active invitation redeemed by a user.
func (r *InvitationRepository) MarkRedeemed(ctx context.Context, tokenHash string, redeemedByUserID int64) error {
	if err := validateInvitationTokenHash(tokenHash); err != nil {
		return err
	}
	if err := requirePositiveUserID("invitation repository", redeemedByUserID); err != nil {
		return err
	}
	redeemedAt := r.trustedNow()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE invitations
		SET redeemed_at = ?, redeemed_by_user_id = ?, updated_at = ?
		WHERE token_hash = ? AND redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; redemption fields and token hash are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, redeemedAt, redeemedByUserID, redeemedAt, tokenHash, redeemedAt)
	if err != nil {
		return fmt.Errorf("marking invitation redeemed: %w", err)
	}
	return requireRowsAffectedByKey(result, "invitation", tokenHash)
}

// Revoke marks an invitation revoked by token hash.
func (r *InvitationRepository) Revoke(ctx context.Context, tokenHash string, revokedAt models.UnixTime) error {
	if err := validateInvitationTokenHash(tokenHash); err != nil {
		return err
	}
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE invitations
		SET revoked_at = ?, updated_at = ?
		WHERE token_hash = ? AND revoked_at IS NULL AND redeemed_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and token hash are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, tokenHash)
	if err != nil {
		return fmt.Errorf("revoking invitation: %w", err)
	}
	return requireRowsAffectedByKey(result, "invitation", tokenHash)
}

// RevokeByID marks an invitation revoked by ID.
func (r *InvitationRepository) RevokeByID(ctx context.Context, id int64, revokedAt models.UnixTime) error {
	if id <= 0 {
		return ErrNotFound
	}
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE invitations
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL AND redeemed_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("revoking invitation by id: %w", err)
	}
	return requireRowsAffected(result, "invitation", id)
}

// DeleteTerminalBefore deletes invitations that are terminal (redeemed, revoked,
// or expired) and whose terminal time is at or older than cutoff; pending or
// active invitations are never touched. MarkRedeemed and Revoke are mutually
// exclusive in this codebase, so the COALESCE precedence is unambiguous.
// Returns the number of rows deleted.
func (r *InvitationRepository) DeleteTerminalBefore(ctx context.Context, cutoff models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM invitations WHERE COALESCE(redeemed_at, revoked_at, expires_at) <= ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; the cutoff is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, cutoff)
	if err != nil {
		return 0, fmt.Errorf("deleting terminal invitations: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

func scanInvitation(row interface {
	Scan(dest ...any) error
}) (*models.Invitation, error) {
	invitation, err := scanInvitationRow(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning invitation: %w", err)
	}
	return invitation, nil
}

func scanInvitationRow(row interface {
	Scan(dest ...any) error
}) (*models.Invitation, error) {
	var invitation models.Invitation
	var targetEmail, label, libraryScope sql.NullString
	var redeemedAt, revokedAt sql.NullInt64
	var redeemedByUserID, createdByUserID sql.NullInt64
	if err := row.Scan(
		&invitation.ID,
		&targetEmail,
		&label,
		&libraryScope,
		&invitation.Role,
		&invitation.TokenHash,
		&invitation.ExpiresAt,
		&redeemedAt,
		&redeemedByUserID,
		&revokedAt,
		&createdByUserID,
		&invitation.CreatedAt,
		&invitation.UpdatedAt,
	); err != nil {
		return nil, err
	}
	invitation.TargetEmail = targetEmail.String
	invitation.Label = label.String
	invitation.LibraryScope = libraryScope.String
	invitation.RedeemedAt = toUnixTimePtr(redeemedAt)
	invitation.RedeemedByUserID = toInt64Ptr(redeemedByUserID)
	invitation.RevokedAt = toUnixTimePtr(revokedAt)
	invitation.CreatedByUserID = toInt64Ptr(createdByUserID)
	return &invitation, nil
}

func requireRowsAffected(result sql.Result, label string, id int64) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("%s %d: %w", label, id, ErrNotFound)
	}
	return nil
}

func requireRowsAffectedByKey(result sql.Result, label, key string) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("%s %q: %w", label, key, ErrNotFound)
	}
	return nil
}
