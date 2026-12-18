package db

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// Single-source-of-truth SQL literals shared by multiple identity repository
// methods. Each is intricate (column order, RETURNING clause, multi-condition
// guard) and was previously duplicated verbatim across call sites — a drift
// hazard where a fix could land on one copy but not the other. Centralizing
// keeps the bound-parameter order and guard logic authoritative in one place.
// All are dialect-neutral with `?` placeholders; call sites wrap them in
// Dialect().RewritePlaceholders before binding. The duplicate-literal contract
// test (duplicate_sql_literal_contract_test.go) enforces single-sourcing.
const (
	insertUserReturningIDSQL = `
		INSERT INTO users (display_name, email, avatar_url, avatar_asset_ref, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`

	insertInstanceAdminSQL = `
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, ?, ?, ?)`

	insertSessionReturningIDSQL = `
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`

	// insertSessionForActiveUserSQL inserts a session only when the target
	// user row is still active, collapsing the active-user check and the
	// insert into one statement so a concurrent deactivation cannot leave a
	// live session behind. Binds: token hash, expires_at, revoked_at,
	// user_agent, ip_address, lineage_id, absolute_expires_at, created_at,
	// updated_at, then the user id and active status for the WHERE filter.
	insertSessionForActiveUserSQL = `
		INSERT INTO sessions (session_token_hash, user_id, expires_at, revoked_at, user_agent, ip_address, lineage_id, absolute_expires_at, created_at, updated_at)
		SELECT ?, u.id, ?, ?, ?, ?, ?, ?, ?, ?
		FROM users u
		WHERE u.id = ? AND u.status = ?
		RETURNING id`

	// markInvitationRedeemedSQL guards single-use redemption: it matches only
	// an invitation that is still pending (not redeemed/revoked) and unexpired,
	// so concurrent redemptions collapse to one winner via RowsAffected.
	markInvitationRedeemedSQL = `
		UPDATE invitations
		SET redeemed_at = ?, redeemed_by_user_id = ?, updated_at = ?
		WHERE token_hash = ? AND redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?`

	insertExternalIdentityReturningIDSQL = `
		INSERT INTO external_identities (user_id, provider, issuer, subject, email_snapshot, last_login_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`

	revokeSessionByIDSQL = `
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL`

	revokeAllSessionsByUserIDSQL = `
		UPDATE sessions
		SET revoked_at = ?, updated_at = ?
		WHERE user_id = ? AND revoked_at IS NULL`

	updateExternalIdentityLastLoginSQL = `
		UPDATE external_identities
		SET email_snapshot = ?, last_login_at = ?, updated_at = ?
		WHERE id = ?`

	selectInvitationSQL = `
		SELECT id, target_email, label, library_scope, role, token_hash, expires_at,
			redeemed_at, redeemed_by_user_id, revoked_at, created_by_user_id, created_at, updated_at, require_oidc
		FROM invitations`

	selectInvitationByIDSQL = selectInvitationSQL + " WHERE id = ?"
)

// deletedUserDisplayName is the PII-free placeholder written to the NOT NULL
// users.display_name column when an account is tombstoned by
// PurgeAndTombstoneAccountGuardingLastActiveAdmin. The row is kept (not
// DELETEd) so SET NULL / RESTRICT foreign keys to it stay valid, but the
// display name can no longer reveal who the account belonged to.
const deletedUserDisplayName = "Deleted user"

// erasedRecipientInvitationLabel is the PII-free placeholder label COALESCEd
// into invitations.label during account erasure when a REDEEMED targeted
// invitation has its target_email nulled but carries no existing label. The
// invitations CHECK(target_email IS NOT NULL OR label IS NOT NULL) would
// otherwise be violated by nulling target_email alone, rolling back the entire
// erasure transaction. It is applied only when label IS NULL (existing labels
// are preserved) and reveals nothing about the erased account.
const erasedRecipientInvitationLabel = "Invitation (recipient account erased)"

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

	query := r.db.Dialect().RewritePlaceholders(insertUserReturningIDSQL)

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

// ListLibraryMembershipCandidates retrieves active users matching query who do
// not already have a membership row in libraryID.
func (r *UserRepository) ListLibraryMembershipCandidates(ctx context.Context, libraryID int64, queryText string, limit, offset int) ([]models.User, int, error) {
	if err := requirePositiveLibraryID("user repository", libraryID); err != nil {
		return nil, 0, err
	}
	queryText = strings.TrimSpace(queryText)
	if queryText == "" {
		return nil, 0, fmt.Errorf("user repository: membership candidate query is empty")
	}
	limit, offset = normalizePagination(limit, offset)
	pattern := "%" + escapeLike(queryText) + "%"

	countQuery := r.db.Dialect().RewritePlaceholders(`
		SELECT COUNT(*)
		FROM users u
		WHERE u.status = ?
		  AND (
			LOWER(u.display_name) LIKE LOWER(?)
			OR LOWER(COALESCE(u.email, '')) LIKE LOWER(?)
		  )
		  AND NOT EXISTS (
			SELECT 1
			FROM library_memberships lm
			WHERE lm.library_id = ? AND lm.user_id = u.id
		  )`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; query text and ids are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, models.UserStatusActive, pattern, pattern, libraryID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting library membership candidates for library %d: %w", libraryID, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(`
		SELECT u.id, u.display_name, u.email, u.avatar_url, u.avatar_asset_ref, u.status, u.created_at, u.updated_at
		FROM users u
		WHERE u.status = ?
		  AND (
			LOWER(u.display_name) LIKE LOWER(?)
			OR LOWER(COALESCE(u.email, '')) LIKE LOWER(?)
		  )
		  AND NOT EXISTS (
			SELECT 1
			FROM library_memberships lm
			WHERE lm.library_id = ? AND lm.user_id = u.id
		  )
		ORDER BY LOWER(u.display_name) ASC, u.id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; query text, ids, and pagination are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, models.UserStatusActive, pattern, pattern, libraryID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing library membership candidates for library %d: %w", libraryID, err)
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
		return nil, 0, fmt.Errorf("iterating library membership candidate rows: %w", err)
	}
	return users, total, nil
}

// Update modifies an existing user profile and status.
func (r *UserRepository) Update(ctx context.Context, user *models.User) error {
	if user == nil {
		return fmt.Errorf("user is nil")
	}
	user.UpdatedAt = models.Now()
	return r.update(ctx, r.db.Writer(), user)
}

func (r *UserRepository) update(ctx context.Context, execer sqlContextExecutor, user *models.User) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE users
		SET display_name = ?, email = ?, avatar_url = ?, avatar_asset_ref = ?, status = ?, updated_at = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user fields and id are still bound as parameters
	result, err := execer.ExecContext(ctx,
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

// UpdateProfileAndPreferences applies a user row update and, when provided,
// a complete preference document in one transaction.
func (r *UserRepository) UpdateProfileAndPreferences(ctx context.Context, user *models.User, prefs *models.UserPreferences) error {
	if user == nil {
		return fmt.Errorf("user is nil")
	}
	if err := requirePositiveUserID("user repository", user.ID); err != nil {
		return err
	}

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin profile update transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	user.UpdatedAt = models.Now()
	if err := r.update(ctx, tx, user); err != nil {
		return err
	}
	if prefs != nil {
		if err := upsertUserPreferences(ctx, r.db.Dialect(), tx, user.ID, prefs); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit profile update transaction: %w", err)
	}
	return nil
}

// DeactivateGuardingLastActiveAdmin transitions an active user to disabled,
// refusing (matching zero rows) when the user is the sole active instance
// admin — which would leave the instance with no administrator. The
// count-and-flip is one SQL statement, so under SQLite's single-writer model
// it fully serializes against concurrent deactivations (the second write sees
// the first's committed effect). Under Postgres READ COMMITTED a narrow
// write-skew window remains: two simultaneous self-deactivations of two
// DIFFERENT admins lock only their own target rows, and each statement's
// EXISTS snapshot can still observe the other admin as active, so both could
// disable. The production account-deactivation path
// (DeactivateAndRevokeSessionsGuardingLastActiveAdmin) closes that window by
// running this guard inside a SERIALIZABLE transaction with
// serialization-failure (SQLSTATE 40001) retry via withSerializableTx; this
// single-statement method remains the lower-level primitive invoked inside
// that transaction (deactivateGuardingLastActiveAdmin) and as the standalone
// writer-path helper. Returns rows affected: 1 when disabled, 0 when the guard
// matched nothing (user already inactive OR sole active admin); the caller
// re-reads status to distinguish those two cases.
func (r *UserRepository) DeactivateGuardingLastActiveAdmin(ctx context.Context, userID int64, now models.UnixTime) (int64, error) {
	if err := requirePositiveUserID("user repository", userID); err != nil {
		return 0, err
	}
	return r.deactivateGuardingLastActiveAdmin(ctx, r.db.Writer(), userID, now)
}

// deactivateGuardingLastActiveAdmin is the single source of truth for the
// last-active-admin deactivation UPDATE. It owns the requirePositiveUserID
// precondition, the guard SQL, its bound parameter order, and the RowsAffected
// extraction so the exported writer-path method and the transactional
// deactivation share one verbatim copy of the intricate guard (the duplicated
// copy was a documented drift hazard).
func (r *UserRepository) deactivateGuardingLastActiveAdmin(ctx context.Context, execer sqlContextExecutor, userID int64, now models.UnixTime) (int64, error) {
	if err := requirePositiveUserID("user repository", userID); err != nil {
		return 0, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE users
		SET status = ?, updated_at = ?
		WHERE id = ?
		  AND status = ?
		  AND (
		    NOT EXISTS (SELECT 1 FROM instance_admins ia WHERE ia.user_id = ?)
		    OR EXISTS (
		      SELECT 1 FROM instance_admins ia
		      JOIN users u2 ON u2.id = ia.user_id
		      WHERE u2.status = ? AND ia.user_id <> ?
		    )
		  )`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and status fields are still bound as parameters
	result, err := execer.ExecContext(ctx,
		query,
		models.UserStatusDisabled,
		now,
		userID,
		models.UserStatusActive,
		userID,
		models.UserStatusActive,
		userID,
	)
	if err != nil {
		return 0, fmt.Errorf("deactivating user %d with last-admin guard: %w", userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

// DeactivateAccountResult describes the outcome of an atomic account
// deactivation attempt.
type DeactivateAccountResult struct {
	Deactivated            bool
	SessionsRevoked        int64
	LastActiveAdminBlocked bool
}

// DeactivateAndRevokeSessionsGuardingLastActiveAdmin disables an active user
// and revokes every active session in a single transaction. Inactive users are
// treated as idempotent success, but their sessions are still revoked so a
// retry can repair any historical partial deactivation. When the target user is
// the last active instance admin, LastActiveAdminBlocked is returned and no
// changes are committed.
func (r *UserRepository) DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx context.Context, userID int64, now models.UnixTime) (DeactivateAccountResult, error) {
	if err := requirePositiveUserID("user repository", userID); err != nil {
		return DeactivateAccountResult{}, err
	}

	return withSerializableTx(ctx, r.db.Writer(), "account deactivation", func(tx *sql.Tx) (DeactivateAccountResult, error) {
		statusQuery := r.db.Dialect().RewritePlaceholders("SELECT status FROM users WHERE id = ?")
		var status string
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
		if err := tx.QueryRowContext(ctx, statusQuery, userID).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				return DeactivateAccountResult{}, ErrNotFound
			}
			return DeactivateAccountResult{}, fmt.Errorf("reading user %d status for deactivation: %w", userID, err)
		}

		var result DeactivateAccountResult
		if status == models.UserStatusActive {
			affected, err := r.deactivateGuardingLastActiveAdmin(ctx, tx, userID, now)
			if err != nil {
				return DeactivateAccountResult{}, err
			}
			if affected == 0 {
				// Re-read inside the transaction to distinguish a concurrent
				// inactivation from the last-admin guard.
				//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
				if err := tx.QueryRowContext(ctx, statusQuery, userID).Scan(&status); err != nil {
					return DeactivateAccountResult{}, fmt.Errorf("re-reading user %d status after guarded deactivation: %w", userID, err)
				}
				if status == models.UserStatusActive {
					result.LastActiveAdminBlocked = true
					return result, nil
				}
			} else {
				result.Deactivated = true
			}
		}

		revokeQuery := r.db.Dialect().RewritePlaceholders(revokeAllSessionsByUserIDSQL)
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and user id are still bound as parameters
		revokeResult, err := tx.ExecContext(ctx, revokeQuery, now, now, userID)
		if err != nil {
			return DeactivateAccountResult{}, fmt.Errorf("revoking all sessions for user %d during deactivation: %w", userID, err)
		}
		result.SessionsRevoked, err = revokeResult.RowsAffected()
		if err != nil {
			return DeactivateAccountResult{}, fmt.Errorf("getting rows affected: %w", err)
		}
		removeCredentials := r.db.Dialect().RewritePlaceholders("DELETE FROM opds_credentials WHERE user_id = ?")
		//#nosec G701 -- fixed SQL with a bound user ID
		if _, err := tx.ExecContext(ctx, removeCredentials, userID); err != nil {
			return DeactivateAccountResult{}, fmt.Errorf("revoking OPDS credentials during deactivation: %w", err)
		}

		return result, nil
	})
}

// PurgeAccountResult describes the outcome of an atomic hard-erasure
// (anonymize-tombstone) account delete attempt.
//
//	Erased                 — the users row was tombstoned and all per-user
//	                         content was deleted in this call.
//	AlreadyDeleted         — the users row was already status='deleted', so the
//	                         call was a no-op (idempotent success, no error).
//	LastActiveAdminBlocked — the caller is the sole active instance admin;
//	                         nothing was changed (the whole transaction rolled
//	                         back), so the instance keeps an administrator.
type PurgeAccountResult struct {
	Erased                 bool
	AlreadyDeleted         bool
	LastActiveAdminBlocked bool
}

// purgeAccountChildTables enumerates every table carrying a per-user `user_id`
// column whose rows must be hard-deleted when a user is erased. The users row
// itself SURVIVES as a PII-free tombstone (see
// PurgeAndTombstoneAccountGuardingLastActiveAdmin), so ON DELETE CASCADE never
// fires — each child table MUST be deleted explicitly or its rows leak the
// erased user's data. This list is the authoritative GDPR-erasure surface and
// was derived by grepping every migration for `user_id` columns; a table added
// later with a `user_id` column MUST be appended here. `*_by_user_id` FK
// columns (invitations.created_by/redeemed_by — ON DELETE SET NULL,
// identity_bootstrap.completed_by_user_id — ON DELETE RESTRICT) are
// deliberately KEPT: they now reference the PII-free tombstone, so the FK
// columns themselves leak nothing. The one residual PII field on the kept
// invitation rows — invitations.target_email, which holds the redeemer's own
// email on a redeemed targeted invite — is nulled separately in
// PurgeAndTombstoneAccountGuardingLastActiveAdmin (for REDEEMED invitations
// only), since it is not a `user_id` column and so is not covered by this list.
// That nulling COALESCEs a neutral label when none exists so the invitations
// CHECK(target_email IS NOT NULL OR label IS NOT NULL) is never violated.
var purgeAccountChildTables = []string{
	"user_ratings",
	"user_reviews",
	"reading_status",
	"reading_progress",
	"push_subscriptions",
	"device_registrations",
	"notification_read_state",
	"recommendation_dismissals",
	"user_preferences",
	"notification_hidden_state",
	"personal_recommendations",
	"library_memberships",
	"opds_credentials",
	"koreader_positions",
	"koreader_receipts",
	"external_identities",
	"sessions",
	"instance_admins",
}

// PurgeAndTombstoneAccountGuardingLastActiveAdmin performs a GDPR
// right-to-erasure hard delete of userID using the anonymize-tombstone model,
// all inside ONE serializable transaction:
//
//  1. Re-read the user's status inside the tx. A missing row → ErrNotFound. An
//     already-'deleted' row → {AlreadyDeleted: true} (idempotent, no error, no
//     further writes).
//  2. Last-active-admin guard (mirrors the deactivate guard): if the caller is
//     CURRENTLY an ACTIVE instance admin and no OTHER active instance admin
//     exists, refuse with {LastActiveAdminBlocked: true} and roll back. A
//     'disabled' caller is not an active admin, so erasure is never blocked for
//     them.
//  3. Tombstone the users row in place — status='deleted', a placeholder
//     display_name (the column is NOT NULL), and email/avatar_url/
//     avatar_asset_ref set NULL — KEEPING the row so SET NULL/RESTRICT
//     references to it stay valid.
//  4. Erase every per-user child table (purgeAccountChildTables) by explicit
//     DELETE; because the users row survives, ON DELETE CASCADE does not fire.
//  5. Null invitations.target_email on the user's REDEEMED invitations: that
//     column holds the redeemer's own email (their PII) on a targeted invite
//     and survives because the invitation row is intentionally kept. Only
//     redeemed invitations are touched; pending targeted invitations and
//     invitations the user CREATED for others are left intact. To keep the
//     invitations CHECK(target_email IS NOT NULL OR label IS NOT NULL)
//     satisfied when a redeemed targeted invite has no label, the same UPDATE
//     COALESCEs a neutral placeholder into label when (and only when) it is
//     NULL; otherwise nulling target_email alone would violate the CHECK and
//     roll back the whole erasure.
//
// Running the guard inside withSerializableTx (rule 52) closes the same write-
// skew window the deactivate path closes: two concurrent self-erasures of two
// different sole-eligible admins cannot both commit.
func (r *UserRepository) PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx context.Context, userID int64, now models.UnixTime) (PurgeAccountResult, error) {
	if err := requirePositiveUserID("user repository", userID); err != nil {
		return PurgeAccountResult{}, err
	}

	return withSerializableTx(ctx, r.db.Writer(), "account erasure", func(tx *sql.Tx) (PurgeAccountResult, error) {
		statusQuery := r.db.Dialect().RewritePlaceholders("SELECT status FROM users WHERE id = ?")
		var status string
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
		if err := tx.QueryRowContext(ctx, statusQuery, userID).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				return PurgeAccountResult{}, ErrNotFound
			}
			return PurgeAccountResult{}, fmt.Errorf("reading user %d status for erasure: %w", userID, err)
		}
		if status == models.UserStatusDeleted {
			return PurgeAccountResult{AlreadyDeleted: true}, nil
		}

		// Tombstone the users row with the last-active-admin guard encoded in
		// the WHERE clause: the row matches (and is tombstoned) only when the
		// caller is NOT a sole active admin. The guard fires solely for an
		// active admin with no other active admin — a 'disabled' caller has
		// status <> active, so the "(status = active AND admin row)" predicate
		// is false and erasure always proceeds for them. RowsAffected == 0 with
		// a non-deleted, existing row therefore means the guard blocked.
		tombstoneQuery := r.db.Dialect().RewritePlaceholders(`
			UPDATE users
			SET status = ?, display_name = ?, email = NULL, avatar_url = NULL, avatar_asset_ref = NULL, updated_at = ?
			WHERE id = ?
			  AND status <> ?
			  AND (
			    NOT (status = ? AND EXISTS (SELECT 1 FROM instance_admins ia WHERE ia.user_id = ?))
			    OR EXISTS (
			      SELECT 1 FROM instance_admins ia
			      JOIN users u2 ON u2.id = ia.user_id
			      WHERE u2.status = ? AND ia.user_id <> ?
			    )
			  )`)
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; tombstone values, user id, and statuses are still bound as parameters
		tombstoneResult, err := tx.ExecContext(ctx,
			tombstoneQuery,
			models.UserStatusDeleted,
			deletedUserDisplayName,
			now,
			userID,
			models.UserStatusDeleted,
			models.UserStatusActive,
			userID,
			models.UserStatusActive,
			userID,
		)
		if err != nil {
			return PurgeAccountResult{}, fmt.Errorf("tombstoning user %d during erasure: %w", userID, err)
		}
		affected, err := tombstoneResult.RowsAffected()
		if err != nil {
			return PurgeAccountResult{}, fmt.Errorf("getting rows affected: %w", err)
		}
		if affected == 0 {
			// The status<>'deleted' precondition already held (checked above)
			// and the row exists, so the only way to match zero rows is the
			// last-active-admin guard.
			return PurgeAccountResult{LastActiveAdminBlocked: true}, nil
		}

		// Erase upload metadata while retaining keys for any private staged
		// bytes that still need removal by the storage cleanup worker.
		if err := purgeAccountUploadSessions(ctx, tx, r.db.Dialect(), userID, now); err != nil {
			return PurgeAccountResult{}, err
		}

		// Erase every per-user child table. The users row survives, so no
		// CASCADE fires; each DELETE must run explicitly.
		for _, table := range purgeAccountChildTables {
			deleteQuery := r.db.Dialect().RewritePlaceholders("DELETE FROM " + table + " WHERE user_id = ?")
			//#nosec G201,G701 -- table name is a hardcoded repository constant from purgeAccountChildTables (never caller input); the user id is bound as a parameter through the dialect rewriter
			if _, err := tx.ExecContext(ctx, deleteQuery, userID); err != nil {
				return PurgeAccountResult{}, fmt.Errorf("erasing %s rows for user %d: %w", table, userID, err)
			}
		}

		// Null the residual PII on invitations the user REDEEMED:
		// invitations.target_email holds the redeemer's own email when they
		// accepted a targeted invite, and it survives (and is exposed via the
		// admin invitation list + indexed) because the invitation row itself is
		// kept (its FK now points at the PII-free tombstone). Only REDEEMED
		// invitations are touched: redeemed_by_user_id = userID. Pending targeted
		// invitations are NOT nulled (a NULL target_email means "open invite",
		// so nulling a pending targeted invite would silently widen it), and
		// invitations the user CREATED for OTHER people (created_by_user_id) are
		// untouched — their target_email is someone else's PII to keep.
		//
		// CHECK-safety: the invitations table enforces
		// CHECK(target_email IS NOT NULL OR label IS NOT NULL). A redeemed
		// TARGETED invitation can have target_email set but label NULL; nulling
		// target_email alone would then violate the CHECK, error the UPDATE, and
		// roll back the whole serializable transaction — failing the erasure. We
		// therefore COALESCE a neutral placeholder into label ONLY when it is
		// currently NULL (preserving any existing label), so the CHECK always
		// holds. This stays true to the anonymize-tombstone philosophy: it strips
		// the redeemer's email PII and keeps the row, injecting a non-PII label
		// purely to satisfy the constraint.
		eraseRedeemedTargetEmail := r.db.Dialect().RewritePlaceholders(
			"UPDATE invitations SET target_email = NULL, label = COALESCE(label, ?), updated_at = ? WHERE redeemed_by_user_id = ?")
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; the placeholder label, timestamp, and user id are still bound as parameters
		if _, err := tx.ExecContext(ctx, eraseRedeemedTargetEmail, erasedRecipientInvitationLabel, now, userID); err != nil {
			return PurgeAccountResult{}, fmt.Errorf("erasing redeemed-invitation target_email for user %d: %w", userID, err)
		}

		return PurgeAccountResult{Erased: true}, nil
	})
}

// IdentityBootstrapRepository provides atomic first-admin bootstrap operations.
type IdentityBootstrapRepository struct {
	db *DB
}

// NewIdentityBootstrapRepository returns an IdentityBootstrapRepository backed by the given DB.
func NewIdentityBootstrapRepository(db *DB) *IdentityBootstrapRepository {
	return &IdentityBootstrapRepository{db: db}
}

func recordAuditEventTx(ctx context.Context, database *DB, tx *sql.Tx, event models.AuditEvent) error {
	if _, err := NewAuditEventRepository(database).RecordTx(ctx, tx, &event); err != nil {
		return fmt.Errorf("recording transactional audit event %q: %w", event.EventType, err)
	}
	return nil
}

func auditEventInt64Ptr(value int64) *int64 {
	return &value
}

func auditEventTargetID(value int64) string {
	return strconv.FormatInt(value, 10)
}

func auditEventLibraryIDFromScope(scope string) *int64 {
	libraryID, err := models.ParseLibraryScopeID(scope)
	if err != nil {
		return nil
	}
	return &libraryID
}

func auditEventLibraryMembershipTargetID(libraryID, userID int64) string {
	return fmt.Sprintf("%s:user:%d", models.FormatLibraryScope(libraryID), userID)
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

	// userID/sessionID are assigned inside the SERIALIZABLE closure and read
	// back AFTER a successful commit to stamp the caller's out-params. They are
	// declared here (not inside the closure) so the post-commit mutations of
	// user/session never run against a rolled-back attempt's identifiers.
	var (
		userID    int64
		sessionID int64
	)
	admin, err := withSerializableTx(ctx, r.db.Writer(), "identity bootstrap", func(tx *sql.Tx) (*models.InstanceAdmin, error) {
		insertUser := r.db.Dialect().RewritePlaceholders(insertUserReturningIDSQL)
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
		// 030/031/036 (SQLite) / 032/033/038 (Postgres) ran, identity_bootstrap was
		// empty, so their own backfill subquery yielded NULL and left pre-existing
		// rating/review/reading_status/personal_recommendations rows AND
		// push_subscriptions/device_registrations rows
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
		// at most one row per book; personal_recommendations' composite
		// UNIQUE(user_id, book_id, contact_id) is likewise satisfied because the
		// pre-migration UNIQUE(book_id, contact_id) guaranteed at most one row per
		// (book, contact) pair; and the push/device migrations (031/033) are
		// purely additive — endpoint/device_token stay globally unique and user_id
		// carries no unique constraint, so stamping them all to one user is always
		// accepted. The read/dismiss-state join tables (migrations 033/035) follow
		// the same dual-path pattern but are populated by the INSERT...SELECT block
		// below rather than the UPDATE loop, since they are join rows, not a
		// user_id column on the parent.
		for _, table := range []string{"user_ratings", "user_reviews", "reading_status", "personal_recommendations", "push_subscriptions", "device_registrations"} {
			backfill := r.db.Dialect().RewritePlaceholders(
				"UPDATE " + table + " SET user_id = ? WHERE user_id IS NULL")
			//#nosec G701 -- backfill table name is a repository-owned constant from a fixed allow-list; user id is still bound as a parameter
			if _, err := tx.ExecContext(ctx, backfill, userID); err != nil {
				return nil, fmt.Errorf("backfilling %s to bootstrap admin: %w", table, err)
			}
		}

		// Phase 5 (migrations 033/035): notification read state and recommendation
		// dismissals became per-user via JOIN tables rather than a user_id column,
		// so they cannot be claimed by the UPDATE loop above. They are the
		// "migrate, THEN bootstrap" half of the same dual-path backfill: when those
		// migrations ran, identity_bootstrap was empty, so their INSERT...SELECT was
		// guarded out and the global is_read / dismissed flags carried the state
		// alone. Now that the admin exists, materialize the per-user join rows for
		// every globally-flagged parent row, stamping read_at / dismissed_at from
		// the parent timestamp (millis, matching the column convention). The join
		// tables are empty here so ON CONFLICT DO NOTHING is belt-and-braces against
		// any future overlap with the migration-time path.
		for _, join := range []struct {
			name string
			stmt string
		}{
			{
				name: "notification_read_state",
				stmt: `INSERT INTO notification_read_state (notification_id, user_id, read_at)
						SELECT n.id, ?, n.created_at FROM notifications n WHERE n.is_read = 1
						` + r.db.Dialect().OnConflictDoNothing(""),
			},
			{
				name: "recommendation_dismissals",
				stmt: `INSERT INTO recommendation_dismissals (recommendation_id, user_id, dismissed_at)
						SELECT r.id, ?, r.generated_at FROM recommendations r WHERE r.dismissed = 1
						` + r.db.Dialect().OnConflictDoNothing(""),
			},
		} {
			insert := r.db.Dialect().RewritePlaceholders(join.stmt)
			//#nosec G701 -- INSERT...SELECT statement is a repository-owned constant from a fixed allow-list; user id is still bound as a parameter
			if _, err := tx.ExecContext(ctx, insert, userID); err != nil {
				return nil, fmt.Errorf("backfilling %s to bootstrap admin: %w", join.name, err)
			}
		}

		admin := &models.InstanceAdmin{
			UserID:    userID,
			Bootstrap: true,
			GrantedAt: now,
		}
		insertAdmin := r.db.Dialect().RewritePlaceholders(insertInstanceAdminSQL)
		//#nosec G701 -- insertAdmin is repository-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
		if _, err := tx.ExecContext(ctx, insertAdmin, admin.UserID, nullInt64Ptr(admin.GrantedByUserID), boolToInt(admin.Bootstrap), admin.GrantedAt); err != nil {
			return nil, fmt.Errorf("inserting bootstrap instance admin: %w", err)
		}

		insertSession := r.db.Dialect().RewritePlaceholders(insertSessionReturningIDSQL)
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

		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:     now,
			EventType:      models.AuditEventFirstAdminBootstrapped,
			Outcome:        models.AuditOutcomeSuccess,
			ActorUserID:    auditEventInt64Ptr(userID),
			ActorSessionID: auditEventInt64Ptr(sessionID),
			TargetUserID:   auditEventInt64Ptr(userID),
			TargetType:     models.AuditTargetUser,
			TargetID:       auditEventTargetID(userID),
			IPAddress:      session.IPAddress,
			UserAgent:      session.UserAgent,
		}); err != nil {
			return nil, err
		}

		return admin, nil
	})
	if err != nil {
		return nil, err
	}

	user.ID = userID
	session.UserID = userID
	session.ID = sessionID
	return admin, nil
}

// InvitationRedemptionGrant is the grant committed for a newly invited account.
type InvitationRedemptionGrant struct {
	InstanceAdmin     *models.InstanceAdmin
	LibraryMembership *models.LibraryMembership
}

// RedeemInvitation atomically materializes an invited account from a
// single-use invitation: it inserts the user and the library membership or
// instance-admin grant, guards the invitation update, and inserts the initial
// bearer session. An already-redeemed, revoked, or expired invitation rolls
// back the new rows. The returned grant and the IDs on user and session
// describe the committed transaction.
//
// Concurrency guarantee: the UPDATE on `invitations` is the single
// source of truth for redemption uniqueness. Two concurrent
// transactions both see the row as redeemable in their snapshot, but
// only one succeeds the conditional UPDATE: the loser's
// `RowsAffected()` returns 0 and the loser receives ErrNotFound, which
// the service layer translates into "already redeemed" once it
// re-reads the row. Postgres sequence gaps left by rolled-back user
// inserts are acceptable.
func (r *IdentityBootstrapRepository) RedeemInvitation(
	ctx context.Context,
	invitationTokenHash string,
	user *models.User,
	session *models.Session,
	grantInstanceAdmin bool,
	grantedByUserID *int64,
) (*InvitationRedemptionGrant, error) {
	return r.redeemInvitation(ctx, invitationTokenHash, user, session, grantInstanceAdmin, grantedByUserID, nil)
}

// RedeemOIDCInvitation records a verified provider identity and grants a
// library membership in the same transaction that redeems the invitation.
// An existing identity ID binds redemption to its active user.
func (r *IdentityBootstrapRepository) RedeemOIDCInvitation(ctx context.Context, invitationTokenHash string, user *models.User, session *models.Session, grantedByUserID *int64, identity models.ExternalIdentity) (*InvitationRedemptionGrant, error) {
	return r.redeemInvitation(ctx, invitationTokenHash, user, session, false, grantedByUserID, &identity)
}

func (r *IdentityBootstrapRepository) redeemInvitation(
	ctx context.Context,
	invitationTokenHash string,
	user *models.User,
	session *models.Session,
	grantInstanceAdmin bool,
	grantedByUserID *int64,
	identity *models.ExternalIdentity,
) (*InvitationRedemptionGrant, error) {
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
	if identity == nil || identity.ID == 0 {
		if user.Status == "" {
			user.Status = models.UserStatusActive
		}
		user.CreatedAt = now
		user.UpdatedAt = now
	}
	session.CreatedAt = now
	session.UpdatedAt = now

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin invitation redemption transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var invitationID int64
	var invitationRole string
	var invitationLibraryScope, targetEmail sql.NullString
	var requireOIDC int
	invitationGrantQuery := r.db.Dialect().RewritePlaceholders(`
		SELECT id, role, library_scope, target_email, require_oidc
		FROM invitations
		WHERE token_hash = ?`)
	//#nosec G701 -- invitationGrantQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; token hash is still bound as a parameter
	if err := tx.QueryRowContext(ctx, invitationGrantQuery, invitationTokenHash).Scan(&invitationID, &invitationRole, &invitationLibraryScope, &targetEmail, &requireOIDC); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("reading invitation grant scope: %w", err)
	}
	if identity == nil && requireOIDC != 0 {
		return nil, ErrNotFound
	}
	if identity != nil && (targetEmail.String == "" || targetEmail.String != identity.EmailSnapshot) {
		return nil, ErrNotFound
	}

	var libraryMembership *models.LibraryMembership
	invitationIsInstanceAdmin := invitationRole == models.InvitationRoleInstanceAdmin
	if grantInstanceAdmin != invitationIsInstanceAdmin {
		return nil, fmt.Errorf("invitation grant type mismatch for role %q: %w", invitationRole, ErrNotFound)
	}
	if !grantInstanceAdmin && invitationRole != models.InvitationRoleInstanceAdmin {
		if !models.IsRedeemableLibraryRole(invitationRole) {
			return nil, fmt.Errorf("invitation role %q cannot be redeemed as a library membership: %w", invitationRole, ErrNotFound)
		}
		libraryID, err := parseCanonicalLibraryScopeID(invitationLibraryScope.String)
		if err != nil {
			return nil, err
		}
		if err := requireLibraryExists(ctx, r.db.Dialect(), tx, libraryID); err != nil {
			return nil, err
		}
		libraryMembership = &models.LibraryMembership{
			LibraryID:       libraryID,
			Role:            invitationRole,
			GrantedByUserID: grantedByUserID,
		}
	}

	userID, err := r.invitationUserID(ctx, tx, user, identity)
	if err != nil {
		return nil, err
	}

	var admin *models.InstanceAdmin
	if grantInstanceAdmin {
		admin = &models.InstanceAdmin{
			UserID:          userID,
			GrantedByUserID: grantedByUserID,
			Bootstrap:       false,
			GrantedAt:       now,
		}
		insertAdmin := r.db.Dialect().RewritePlaceholders(insertInstanceAdminSQL)
		//#nosec G701 -- insertAdmin is repository-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
		if _, err := tx.ExecContext(ctx, insertAdmin, admin.UserID, nullInt64Ptr(admin.GrantedByUserID), boolToInt(admin.Bootstrap), admin.GrantedAt); err != nil {
			return nil, fmt.Errorf("inserting redeemed invitation instance admin: %w", err)
		}
	}

	membershipChanged := false
	if libraryMembership != nil {
		libraryMembership.UserID = userID
		membershipChanged, err = writeLibraryMembership(ctx, r.db.Dialect(), tx, libraryMembership, identity != nil)
		if err != nil {
			return nil, fmt.Errorf("inserting redeemed invitation library membership: %w", err)
		}
		if !membershipChanged {
			libraryMembership, err = getLibraryMembershipForMutation(ctx, r.db.Dialect(), tx, libraryMembership.LibraryID, userID)
			if err != nil {
				return nil, err
			}
		}
	}
	redeemSQL := markInvitationRedeemedSQL + " AND require_oidc = 0"
	redeemArgs := []any{now, userID, now, invitationTokenHash, models.Now()}
	if identity != nil {
		// The database checks the identity when the invitation is marked used.
		if err := r.recordInvitationIdentity(ctx, tx, userID, identity, now); err != nil {
			return nil, err
		}
		redeemSQL = markInvitationRedeemedSQL + " AND target_email = ?"
		redeemArgs = append(redeemArgs, identity.EmailSnapshot)
	}
	redeemQuery := r.db.Dialect().RewritePlaceholders(redeemSQL)
	//#nosec G701 -- redeemQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; redemption fields and token hash are still bound as parameters
	result, err := tx.ExecContext(ctx, redeemQuery, redeemArgs...)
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
	insertSession := r.db.Dialect().RewritePlaceholders(insertSessionReturningIDSQL)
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

	libraryScope := invitationLibraryScope.String
	auditMetadata := map[string]string{"role": invitationRole}
	if identity != nil {
		auditMetadata["method"] = "oidc"
	}
	if strings.TrimSpace(libraryScope) != "" {
		auditMetadata["libraryScope"] = libraryScope
	}
	if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
		OccurredAt:     now,
		EventType:      models.AuditEventInvitationRedeemed,
		Outcome:        models.AuditOutcomeSuccess,
		ActorUserID:    auditEventInt64Ptr(userID),
		ActorSessionID: auditEventInt64Ptr(sessionID),
		TargetUserID:   auditEventInt64Ptr(userID),
		LibraryID:      auditEventLibraryIDFromScope(libraryScope),
		TargetType:     models.AuditTargetInvitation,
		TargetID:       auditEventTargetID(invitationID),
		IPAddress:      session.IPAddress,
		UserAgent:      session.UserAgent,
		Metadata:       auditMetadata,
	}); err != nil {
		return nil, err
	}
	if grantInstanceAdmin {
		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:     now,
			EventType:      models.AuditEventMembershipGranted,
			Outcome:        models.AuditOutcomeSuccess,
			ActorUserID:    auditEventInt64Ptr(userID),
			ActorSessionID: auditEventInt64Ptr(sessionID),
			TargetUserID:   auditEventInt64Ptr(userID),
			TargetType:     models.AuditTargetUser,
			TargetID:       auditEventTargetID(userID),
			IPAddress:      session.IPAddress,
			UserAgent:      session.UserAgent,
			Metadata: map[string]string{
				"role": models.InvitationRoleInstanceAdmin,
			},
		}); err != nil {
			return nil, err
		}
	} else if membershipChanged {
		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:     now,
			EventType:      models.AuditEventMembershipGranted,
			Outcome:        models.AuditOutcomeSuccess,
			ActorUserID:    auditEventInt64Ptr(userID),
			ActorSessionID: auditEventInt64Ptr(sessionID),
			TargetUserID:   auditEventInt64Ptr(userID),
			LibraryID:      auditEventInt64Ptr(libraryMembership.LibraryID),
			TargetType:     models.AuditTargetLibraryMembership,
			TargetID:       auditEventLibraryMembershipTargetID(libraryMembership.LibraryID, userID),
			IPAddress:      session.IPAddress,
			UserAgent:      session.UserAgent,
			Metadata:       auditMetadata,
		}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit invitation redemption transaction: %w", err)
	}
	user.ID = userID
	session.UserID = userID
	session.ID = sessionID
	return &InvitationRedemptionGrant{InstanceAdmin: admin, LibraryMembership: libraryMembership}, nil
}

func (r *IdentityBootstrapRepository) invitationUserID(ctx context.Context, tx *sql.Tx, user *models.User, identity *models.ExternalIdentity) (int64, error) {
	if identity != nil && identity.ID > 0 {
		if err := requireActiveMembershipTargetUser(ctx, r.db.Dialect(), tx, user.ID); err != nil {
			return 0, err
		}
		return user.ID, nil
	}

	insertUser := r.db.Dialect().RewritePlaceholders(insertUserReturningIDSQL)
	var userID int64
	//#nosec G701 -- user fields are bound as parameters
	err := tx.QueryRowContext(ctx, insertUser, user.DisplayName, nullString(user.Email),
		nullString(user.AvatarURL), nullString(user.AvatarAssetRef), user.Status,
		user.CreatedAt, user.UpdatedAt).Scan(&userID)
	if err != nil {
		return 0, fmt.Errorf("inserting redeemed invitation user: %w", err)
	}
	return userID, nil
}

func (r *IdentityBootstrapRepository) recordInvitationIdentity(ctx context.Context, tx *sql.Tx, userID int64, identity *models.ExternalIdentity, now models.UnixTime) error {
	if err := requirePositiveUserID("invitation identity", userID); err != nil {
		return err
	}
	d := r.db.Dialect()
	if identity.ID > 0 {
		query := d.RewritePlaceholders(updateExternalIdentityLastLoginSQL + " AND user_id = ? AND provider = ? AND issuer = ? AND subject = ?")
		//#nosec G701 -- identity fields are bound as parameters
		result, err := tx.ExecContext(ctx, query, identity.EmailSnapshot, now, now, identity.ID, userID, identity.Provider, identity.Issuer, identity.Subject)
		if err != nil {
			return fmt.Errorf("updating invitation identity login: %w", err)
		}
		return requireRowsAffected(result, "external identity", identity.ID)
	}
	insertIdentity := d.RewritePlaceholders(insertExternalIdentityReturningIDSQL)
	//#nosec G701 -- provider identity fields are bound as parameters
	err := tx.QueryRowContext(ctx, insertIdentity, userID, identity.Provider, identity.Issuer,
		identity.Subject, identity.EmailSnapshot, now, now, now).Scan(&identity.ID)
	if err != nil {
		if IsUniqueConstraintErr(err) {
			return fmt.Errorf("inserting redeemed invitation external identity: %w", ErrDuplicate)
		}
		return fmt.Errorf("inserting redeemed invitation external identity: %w", err)
	}
	return nil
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

	query := r.db.Dialect().RewritePlaceholders(insertExternalIdentityReturningIDSQL)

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
	query := r.db.Dialect().RewritePlaceholders(updateExternalIdentityLastLoginSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; login fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, nullString(emailSnapshot), lastLoginAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("updating external identity last login: %w", err)
	}
	return requireRowsAffected(result, "external identity", id)
}

// CompleteOIDCLoginWithAudit updates identity login metadata, inserts the
// bearer session, and records the success audit row in one transaction.
func (r *ExternalIdentityRepository) CompleteOIDCLoginWithAudit(
	ctx context.Context,
	identityID int64,
	emailSnapshot string,
	lastLoginAt models.UnixTime,
	session *models.Session,
) error {
	if identityID <= 0 {
		return ErrNotFound
	}
	if session == nil {
		return fmt.Errorf("session is nil")
	}
	if err := validateSessionTokenHash(session.TokenHash); err != nil {
		return err
	}
	if err := requirePositiveUserID("external identity repository oidc session", session.UserID); err != nil {
		return err
	}
	session.CreatedAt = lastLoginAt
	session.UpdatedAt = lastLoginAt

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin oidc login transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	updateIdentity := r.db.Dialect().RewritePlaceholders(updateExternalIdentityLastLoginSQL)
	//#nosec G701 -- updateIdentity is repository-owned SQL passed through the fixed dialect placeholder rewriter; login fields and id are still bound as parameters
	result, err := tx.ExecContext(ctx, updateIdentity, nullString(emailSnapshot), lastLoginAt, lastLoginAt, identityID)
	if err != nil {
		return fmt.Errorf("updating external identity last login: %w", err)
	}
	if err := requireRowsAffected(result, "external identity", identityID); err != nil {
		return err
	}

	insertSession := r.db.Dialect().RewritePlaceholders(insertSessionForActiveUserSQL)
	var sessionID int64
	//#nosec G701 -- insertSession is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	err = tx.QueryRowContext(ctx,
		insertSession,
		session.TokenHash,
		session.ExpiresAt,
		nullUnixTimePtr(session.RevokedAt),
		nullString(session.UserAgent),
		nullString(session.IPAddress),
		nullInt64Ptr(session.LineageID),
		nullUnixTimePtr(session.AbsoluteExpiresAt),
		session.CreatedAt,
		session.UpdatedAt,
		session.UserID,
		models.UserStatusActive,
	).Scan(&sessionID)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("inserting oidc session: %w", err)
	}
	if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
		OccurredAt:     lastLoginAt,
		EventType:      models.AuditEventOIDCLoginCompleted,
		Outcome:        models.AuditOutcomeSuccess,
		ActorUserID:    auditEventInt64Ptr(session.UserID),
		ActorSessionID: auditEventInt64Ptr(sessionID),
		TargetUserID:   auditEventInt64Ptr(session.UserID),
		TargetType:     models.AuditTargetSession,
		TargetID:       auditEventTargetID(sessionID),
		IPAddress:      session.IPAddress,
		UserAgent:      session.UserAgent,
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit oidc login transaction: %w", err)
	}
	session.ID = sessionID
	return nil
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
	if session != nil {
		if err := requirePositiveUserID("session repository", session.UserID); err != nil {
			return 0, err
		}
	}
	return r.create(ctx, session, false, "")
}

// CreateForActiveUser inserts a new session only when its user still exists and
// is active at insert time. It closes login/deactivation races where a service
// observes an active user, then a concurrent deactivation commits before the
// session insert.
func (r *SessionRepository) CreateForActiveUser(ctx context.Context, session *models.Session) (int64, error) {
	if session != nil {
		if err := requirePositiveUserID("session repository", session.UserID); err != nil {
			return 0, err
		}
	}
	return r.create(ctx, session, true, "")
}

// CreateForActiveUserWithAudit inserts a new active-user session and session
// target audit row in one transaction.
func (r *SessionRepository) CreateForActiveUserWithAudit(ctx context.Context, session *models.Session, eventType string) (int64, error) {
	if session != nil {
		if err := requirePositiveUserID("session repository", session.UserID); err != nil {
			return 0, err
		}
	}
	return r.create(ctx, session, true, eventType)
}

func (r *SessionRepository) create(ctx context.Context, session *models.Session, requireActiveUser bool, auditEventType string) (int64, error) {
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

	queryText := insertSessionReturningIDSQL
	args := []any{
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
	}
	if requireActiveUser {
		queryText = insertSessionForActiveUserSQL
		args = []any{
			session.TokenHash,
			session.ExpiresAt,
			nullUnixTimePtr(session.RevokedAt),
			nullString(session.UserAgent),
			nullString(session.IPAddress),
			nullInt64Ptr(session.LineageID),
			nullUnixTimePtr(session.AbsoluteExpiresAt),
			session.CreatedAt,
			session.UpdatedAt,
			session.UserID,
			models.UserStatusActive,
		}
	}
	query := r.db.Dialect().RewritePlaceholders(queryText)

	var id int64
	if strings.TrimSpace(auditEventType) != "" {
		tx, err := r.db.Writer().BeginTx(ctx, nil)
		if err != nil {
			return 0, fmt.Errorf("begin session create transaction: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
		err = tx.QueryRowContext(ctx, query, args...).Scan(&id)
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, fmt.Errorf("inserting session: %w", err)
		}
		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:     session.CreatedAt,
			EventType:      auditEventType,
			Outcome:        models.AuditOutcomeSuccess,
			ActorUserID:    auditEventInt64Ptr(session.UserID),
			ActorSessionID: auditEventInt64Ptr(id),
			TargetUserID:   auditEventInt64Ptr(session.UserID),
			TargetType:     models.AuditTargetSession,
			TargetID:       auditEventTargetID(id),
			IPAddress:      session.IPAddress,
			UserAgent:      session.UserAgent,
		}); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, fmt.Errorf("commit session create transaction: %w", err)
		}
		session.ID = id
		return id, nil
	}
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx, query, args...).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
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
	query := r.db.Dialect().RewritePlaceholders(revokeSessionByIDSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("revoking session %d: %w", id, err)
	}
	return requireRowsAffected(result, "session", id)
}

// RevokeByIDWithAudit revokes a session and writes the audit row in one
// transaction.
func (r *SessionRepository) RevokeByIDWithAudit(ctx context.Context, id int64, revokedAt models.UnixTime, event models.AuditEvent) error {
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(revokeSessionByIDSQL)
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin session revoke transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := tx.ExecContext(ctx, query, revokedAt, updatedAt, id)
	if err != nil {
		return fmt.Errorf("revoking session %d: %w", id, err)
	}
	if err := requireRowsAffected(result, "session", id); err != nil {
		return err
	}
	if event.OccurredAt.Time.IsZero() {
		event.OccurredAt = revokedAt
	}
	if err := recordAuditEventTx(ctx, r.db, tx, event); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit session revoke transaction: %w", err)
	}
	return nil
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

// RevokeAllByUserID revokes every non-revoked session for userID and returns the
// count revoked. Used by account deactivation to terminate every active session
// for the user (including the caller's own). A zero count is NOT an error — the
// revoke is idempotent, so a second call on a user with no active sessions
// affects zero rows.
func (r *SessionRepository) RevokeAllByUserID(ctx context.Context, userID int64, revokedAt models.UnixTime) (int64, error) {
	if err := requirePositiveUserID("session repository", userID); err != nil {
		return 0, err
	}
	updatedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(revokeAllSessionsByUserIDSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and user id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, revokedAt, updatedAt, userID)
	if err != nil {
		return 0, fmt.Errorf("revoking all sessions for user %d: %w", userID, err)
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
	if successor != nil {
		if err := requirePositiveUserID("session repository", successor.UserID); err != nil {
			return nil, err
		}
	}
	return r.rotate(ctx, currentID, successor, now, false)
}

// RotateWithAudit atomically rotates a session and writes the refresh audit row
// in the same transaction.
func (r *SessionRepository) RotateWithAudit(ctx context.Context, currentID int64, successor *models.Session, now models.UnixTime) (*models.Session, error) {
	if successor != nil {
		if err := requirePositiveUserID("session repository", successor.UserID); err != nil {
			return nil, err
		}
	}
	return r.rotate(ctx, currentID, successor, now, true)
}

func (r *SessionRepository) rotate(ctx context.Context, currentID int64, successor *models.Session, now models.UnixTime, audit bool) (*models.Session, error) {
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

	return withSerializableTx(ctx, r.db.Writer(), "session rotation", func(tx *sql.Tx) (*models.Session, error) {
		revokeQuery := r.db.Dialect().RewritePlaceholders(revokeSessionByIDSQL)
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

		insertSession := r.db.Dialect().RewritePlaceholders(insertSessionForActiveUserSQL)
		var successorID int64
		//#nosec G701 -- insertSession is repository-owned SQL passed through the fixed dialect placeholder rewriter; session fields are still bound as parameters
		err = tx.QueryRowContext(ctx,
			insertSession,
			successor.TokenHash,
			successor.ExpiresAt,
			nullUnixTimePtr(successor.RevokedAt),
			nullString(successor.UserAgent),
			nullString(successor.IPAddress),
			nullInt64Ptr(successor.LineageID),
			nullUnixTimePtr(successor.AbsoluteExpiresAt),
			successor.CreatedAt,
			successor.UpdatedAt,
			successor.UserID,
			models.UserStatusActive,
		).Scan(&successorID)
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("inserting rotated session successor: %w", err)
		}

		if audit {
			if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
				OccurredAt:     now,
				EventType:      models.AuditEventSessionRefreshed,
				Outcome:        models.AuditOutcomeSuccess,
				ActorUserID:    auditEventInt64Ptr(successor.UserID),
				ActorSessionID: auditEventInt64Ptr(currentID),
				TargetUserID:   auditEventInt64Ptr(successor.UserID),
				TargetType:     models.AuditTargetSession,
				TargetID:       auditEventTargetID(successorID),
				IPAddress:      successor.IPAddress,
				UserAgent:      successor.UserAgent,
				Metadata: map[string]string{
					"previousSessionId": auditEventTargetID(currentID),
				},
			}); err != nil {
				return nil, err
			}
		}

		successor.ID = successorID
		return successor, nil
	})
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
	state.NativeHandoffVerifierHash = strings.TrimSpace(state.NativeHandoffVerifierHash)
	if state.CodeVerifier == "" {
		return 0, fmt.Errorf("oidc code verifier is empty")
	}
	if state.RedirectURI == "" {
		return 0, fmt.Errorf("oidc redirect uri is empty")
	}
	if state.NativeHandoffVerifierHash != "" {
		if err := validateOIDCStateHash(state.NativeHandoffVerifierHash); err != nil {
			return 0, fmt.Errorf("native handoff verifier hash: %w", err)
		}
	}
	if state.InvitationTokenHash != "" {
		if err := validateInvitationTokenHash(state.InvitationTokenHash); err != nil {
			return 0, err
		}
	}
	now := r.trustedNow()
	state.CreatedAt = now
	state.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO oidc_auth_states (
			state_hash, nonce_hash, code_verifier, redirect_uri,
			native_handoff_verifier_hash, expires_at,
			user_agent, ip_address, created_at, updated_at, invitation_token_hash
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; state fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		state.StateHash,
		state.NonceHash,
		state.CodeVerifier,
		state.RedirectURI,
		nullString(state.NativeHandoffVerifierHash),
		state.ExpiresAt,
		nullString(state.UserAgent),
		nullString(state.IPAddress),
		state.CreatedAt,
		state.UpdatedAt,
		nullString(state.InvitationTokenHash),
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
	return r.ConsumeWithNativeHandoffVerifierHash(ctx, stateHash, "")
}

// ConsumeWithNativeHandoffVerifierHash atomically deletes an unexpired OIDC
// state whose handoff verifier hash matches. An empty hash matches only rows
// issued without a verifier. A mismatch returns ErrNotFound and leaves the
// initiating client's callback usable.
func (r *OIDCAuthStateRepository) ConsumeWithNativeHandoffVerifierHash(ctx context.Context, stateHash, nativeHandoffVerifierHash string) (*models.OIDCAuthState, error) {
	if err := validateOIDCStateHash(stateHash); err != nil {
		return nil, err
	}
	nativeHandoffVerifierHash = strings.TrimSpace(nativeHandoffVerifierHash)
	if nativeHandoffVerifierHash != "" {
		if err := validateOIDCStateHash(nativeHandoffVerifierHash); err != nil {
			return nil, fmt.Errorf("native handoff verifier hash: %w", err)
		}
	}
	now := r.trustedNow()
	query := r.db.Dialect().RewritePlaceholders(`
		DELETE FROM oidc_auth_states
		WHERE state_hash = ? AND expires_at > ?
		  AND COALESCE(native_handoff_verifier_hash, '') = ?
		RETURNING id, state_hash, nonce_hash, code_verifier, redirect_uri,
			native_handoff_verifier_hash, expires_at, user_agent, ip_address,
			created_at, updated_at, invitation_token_hash`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; state hash/verifier and timestamp are still bound as parameters
	state, err := scanOIDCAuthState(r.db.Writer().QueryRowContext(ctx, query, stateHash, now, nativeHandoffVerifierHash))
	if err != nil {
		return nil, err
	}
	return state, nil
}

// GetWithNativeHandoffVerifierHash reads an unexpired OIDC state without
// consuming it. One-use login flows that need verifier material should prefer
// ConsumeWithNativeHandoffVerifierHash so expiry cleanup and replay cannot race
// an external authorization-code exchange.
func (r *OIDCAuthStateRepository) GetWithNativeHandoffVerifierHash(ctx context.Context, stateHash, nativeHandoffVerifierHash string) (*models.OIDCAuthState, error) {
	if err := validateOIDCStateHash(stateHash); err != nil {
		return nil, err
	}
	nativeHandoffVerifierHash = strings.TrimSpace(nativeHandoffVerifierHash)
	if nativeHandoffVerifierHash != "" {
		if err := validateOIDCStateHash(nativeHandoffVerifierHash); err != nil {
			return nil, fmt.Errorf("native handoff verifier hash: %w", err)
		}
	}
	now := r.trustedNow()
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, state_hash, nonce_hash, code_verifier, redirect_uri,
			native_handoff_verifier_hash, expires_at, user_agent, ip_address,
			created_at, updated_at, invitation_token_hash
		FROM oidc_auth_states
		WHERE state_hash = ? AND expires_at > ?
		  AND COALESCE(native_handoff_verifier_hash, '') = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; state hash/verifier and timestamp are still bound as parameters
	return scanOIDCAuthState(r.db.Reader().QueryRowContext(ctx, query, stateHash, now, nativeHandoffVerifierHash))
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
	var nativeHandoffVerifierHash, userAgent, ipAddress, invitationTokenHash sql.NullString
	if err := row.Scan(
		&state.ID,
		&state.StateHash,
		&state.NonceHash,
		&state.CodeVerifier,
		&state.RedirectURI,
		&nativeHandoffVerifierHash,
		&state.ExpiresAt,
		&userAgent,
		&ipAddress,
		&state.CreatedAt,
		&state.UpdatedAt,
		&invitationTokenHash,
	); err != nil {
		return nil, err
	}
	state.NativeHandoffVerifierHash = nativeHandoffVerifierHash.String
	state.InvitationTokenHash = invitationTokenHash.String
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
	return r.create(ctx, invitation, false, "", "")
}

// CreateWithAudit inserts a new invitation and its audit row in one transaction.
func (r *InvitationRepository) CreateWithAudit(ctx context.Context, invitation *models.Invitation, ipAddress, userAgent string) (int64, error) {
	return r.create(ctx, invitation, true, ipAddress, userAgent)
}

func (r *InvitationRepository) create(ctx context.Context, invitation *models.Invitation, audit bool, ipAddress, userAgent string) (int64, error) {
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
			created_at, updated_at, require_oidc
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin invitation create transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; invitation fields are still bound as parameters
	err = tx.QueryRowContext(ctx,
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
		boolToInt(invitation.RequireOIDC),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting invitation: %w", err)
	}
	if audit {
		auditMetadata := map[string]string{"role": invitation.Role}
		if strings.TrimSpace(invitation.LibraryScope) != "" {
			auditMetadata["libraryScope"] = invitation.LibraryScope
		}
		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:   now,
			EventType:    models.AuditEventInvitationCreated,
			Outcome:      models.AuditOutcomeSuccess,
			ActorUserID:  invitation.CreatedByUserID,
			LibraryID:    auditEventLibraryIDFromScope(invitation.LibraryScope),
			TargetType:   models.AuditTargetInvitation,
			TargetID:     auditEventTargetID(id),
			IPAddress:    ipAddress,
			UserAgent:    userAgent,
			Metadata:     auditMetadata,
			TargetUserID: nil,
		}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit invitation create transaction: %w", err)
	}
	invitation.ID = id
	return id, nil
}

// GetByTokenHash retrieves an invitation by token hash.
func (r *InvitationRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*models.Invitation, error) {
	if err := validateInvitationTokenHash(tokenHash); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(selectInvitationSQL + " WHERE token_hash = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; token hash is still bound as a parameter
	return scanInvitation(r.db.Reader().QueryRowContext(ctx, query, tokenHash))
}

// GetByID retrieves an invitation by ID.
func (r *InvitationRepository) GetByID(ctx context.Context, id int64) (*models.Invitation, error) {
	if id <= 0 {
		return nil, ErrNotFound
	}
	query := r.db.Dialect().RewritePlaceholders(selectInvitationByIDSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanInvitation(r.db.Reader().QueryRowContext(ctx, query, id))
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

	query := r.db.Dialect().RewritePlaceholders(selectInvitationSQL + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?")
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
	query := r.db.Dialect().RewritePlaceholders(markInvitationRedeemedSQL + " AND require_oidc = 0")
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
	_, err := r.revokeByID(ctx, id, revokedAt, false, nil, "", "")
	return err
}

// RevokeByIDWithAudit marks an invitation revoked by ID and writes its audit row
// in the same transaction.
func (r *InvitationRepository) RevokeByIDWithAudit(ctx context.Context, id int64, revokedAt models.UnixTime, actorUserID *int64, ipAddress, userAgent string) (*models.Invitation, error) {
	return r.revokeByID(ctx, id, revokedAt, true, actorUserID, ipAddress, userAgent)
}

func (r *InvitationRepository) revokeByID(ctx context.Context, id int64, revokedAt models.UnixTime, audit bool, actorUserID *int64, ipAddress, userAgent string) (*models.Invitation, error) {
	if id <= 0 {
		return nil, ErrNotFound
	}
	updatedAt := models.Now()
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin invitation revoke transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	selectQuery := r.db.Dialect().RewritePlaceholders(selectInvitationByIDSQL)
	//#nosec G701 -- selectQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	invitation, err := scanInvitation(tx.QueryRowContext(ctx, selectQuery, id))
	if err != nil {
		return nil, err
	}

	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE invitations
		SET revoked_at = ?, updated_at = ?
		WHERE id = ? AND revoked_at IS NULL AND redeemed_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; revocation fields and id are still bound as parameters
	result, err := tx.ExecContext(ctx, query, revokedAt, updatedAt, id)
	if err != nil {
		return nil, fmt.Errorf("revoking invitation by id: %w", err)
	}
	if err := requireRowsAffected(result, "invitation", id); err != nil {
		return nil, err
	}
	if audit {
		auditMetadata := map[string]string{"role": invitation.Role}
		if strings.TrimSpace(invitation.LibraryScope) != "" {
			auditMetadata["libraryScope"] = invitation.LibraryScope
		}
		if err := recordAuditEventTx(ctx, r.db, tx, models.AuditEvent{
			OccurredAt:  revokedAt,
			EventType:   models.AuditEventInvitationRevoked,
			Outcome:     models.AuditOutcomeSuccess,
			ActorUserID: actorUserID,
			LibraryID:   auditEventLibraryIDFromScope(invitation.LibraryScope),
			TargetType:  models.AuditTargetInvitation,
			TargetID:    auditEventTargetID(id),
			IPAddress:   ipAddress,
			UserAgent:   userAgent,
			Metadata:    auditMetadata,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit invitation revoke transaction: %w", err)
	}
	invitation.RevokedAt = &revokedAt
	invitation.UpdatedAt = updatedAt
	return invitation, nil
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
	var requireOIDC int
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
		&requireOIDC,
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
	invitation.RequireOIDC = requireOIDC != 0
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
