package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	deviceRegistrationContractSlug         = "device_registration"
	deviceRegistrationContractTokenPrefix  = "contract.device-registration."
	deviceRegistrationContractTokenPattern = deviceRegistrationContractTokenPrefix + "%"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so
	// cleanDeviceRegistrationContractTables can wipe them via a
	// `display_name LIKE` pattern after the child rows.
	deviceRegistrationContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Device "
	deviceRegistrationContractUserDisplayNamePattern = deviceRegistrationContractUserDisplayNamePrefix + "%"
	deviceRegistrationContractUserADisplayName       = deviceRegistrationContractUserDisplayNamePrefix + "A"
	deviceRegistrationContractUserBDisplayName       = deviceRegistrationContractUserDisplayNamePrefix + "B"
)

func TestDeviceRegistrationRepositoryContract(t *testing.T) {
	runRepositoryContract(t, deviceRegistrationContractSlug, func(t *testing.T, database *DB) {
		cleanDeviceRegistrationContractTables(t, database)
		t.Cleanup(func() {
			cleanDeviceRegistrationContractTables(t, database)
		})
		runDeviceRegistrationRepositoryContract(t, database)
	})
}

// cleanDeviceRegistrationContractTables wipes the contract device rows (by token
// prefix and by owning contract user, so the decoy that is NOT under the
// contract token prefix is also removed), then the seeded contract users — in
// FK order (child rows before users).
func cleanDeviceRegistrationContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, deviceRegistrationContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: "DELETE FROM device_registrations WHERE device_token LIKE ?",
			args:  []any{deviceRegistrationContractTokenPattern},
		},
		{
			query: `DELETE FROM device_registrations
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{deviceRegistrationContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{deviceRegistrationContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning device registration contract table with %q: %v", query, err)
		}
	}
}

func runDeviceRegistrationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewDeviceRegistrationRepository(database)

	// Per-user (Phase 5) seed: a primary user (userA) the per-user assertions
	// are scoped to, and a second user (userB) that owns the decoy so the
	// ListByUser isolation assertion is meaningful.
	userA := createUserContentContractUser(t, database, deviceRegistrationContractUserADisplayName)
	userB := createUserContentContractUser(t, database, deviceRegistrationContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.Create(ctx, &models.DeviceRegistration{DeviceToken: deviceRegistrationContractTokenPrefix + "guard", Platform: "android"}, 0); err == nil {
		t.Fatalf("Create(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.ListByUser(ctx, 0); err == nil {
		t.Fatalf("ListByUser(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.GetByIDForUser(ctx, 1, 0); err == nil {
		t.Fatalf("GetByIDForUser(userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := repo.DeleteByIDForUser(ctx, 1, 0); err == nil {
		t.Fatalf("DeleteByIDForUser(userID=0) returned nil error, want positive-userID guard failure")
	}

	assertDeviceRegistrationNotFoundByToken(t, repo, deviceRegistrationContractTokenPrefix+"missing")
	assertDeviceRegistrationNotFoundByID(t, repo, -1)

	alpha := &models.DeviceRegistration{
		DeviceToken:    deviceRegistrationContractTokenPrefix + "alpha",
		Platform:       "android",
		DeviceName:     "Contract Alpha Phone",
		SNSEndpointARN: "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/contract-alpha",
	}
	beta := &models.DeviceRegistration{
		DeviceToken: deviceRegistrationContractTokenPrefix + "beta",
		Platform:    "ios",
	}
	gamma := &models.DeviceRegistration{
		DeviceToken:    deviceRegistrationContractTokenPrefix + "gamma",
		Platform:       "android",
		DeviceName:     "Contract Gamma Phone",
		SNSEndpointARN: "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/contract-gamma",
	}
	for _, reg := range []*models.DeviceRegistration{alpha, beta, gamma} {
		id, err := repo.Create(ctx, reg, userA)
		if err != nil {
			t.Fatalf("Create(%q) returned error: %v", reg.DeviceToken, err)
		}
		if id <= 0 {
			t.Fatalf("Create(%q) id = %d, want > 0", reg.DeviceToken, id)
		}
		if reg.ID != id {
			t.Fatalf("Create(%q) registration.ID = %d, want %d", reg.DeviceToken, reg.ID, id)
		}
	}

	// --- Create stamps the owning user_id. ---
	if got := deviceRegistrationRowUserID(t, database, alpha.ID); got != userA {
		t.Fatalf("alpha.user_id = %d after Create(userA=%d), want %d", got, userA, userA)
	}

	gotAlpha, err := repo.GetByToken(ctx, alpha.DeviceToken)
	if err != nil {
		t.Fatalf("GetByToken(alpha) returned error: %v", err)
	}
	assertDeviceRegistrationFields(t, gotAlpha, alpha)

	gotBetaByID, err := repo.GetByID(ctx, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(beta) returned error: %v", err)
	}
	assertDeviceRegistrationFields(t, gotBetaByID, beta)

	// --- GetByIDForUser: owner can read; another user cannot. ---
	gotAlphaForUser, err := repo.GetByIDForUser(ctx, alpha.ID, userA)
	if err != nil {
		t.Fatalf("GetByIDForUser(alpha, userA) returned error: %v", err)
	}
	assertDeviceRegistrationFields(t, gotAlphaForUser, alpha)
	if _, err := repo.GetByIDForUser(ctx, alpha.ID, userB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByIDForUser(alpha, userB) error = %v, want ErrNotFound (cross-user read must fail)", err)
	}

	// Decoy row owned by a SECOND user (userB) so ListByUser isolation is
	// meaningful. It also keeps the global List exercised even when no migration
	// seeds this table.
	decoy := &models.DeviceRegistration{
		DeviceToken: "seed.decoy.device-registration.alpha",
		Platform:    "android",
		DeviceName:  "Decoy Device",
	}
	if _, err := repo.Create(ctx, decoy, userB); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// --- ListByUser returns only the caller's rows; the decoy (userB) is excluded. ---
	userARows, err := repo.ListByUser(ctx, userA)
	if err != nil {
		t.Fatalf("ListByUser(userA) returned error: %v", err)
	}
	if len(userARows) != 3 {
		t.Fatalf("ListByUser(userA) len = %d, want 3 in %+v", len(userARows), userARows)
	}
	for _, reg := range userARows {
		if reg.DeviceToken == decoy.DeviceToken {
			t.Fatalf("ListByUser(userA) leaked userB's decoy device %q", decoy.DeviceToken)
		}
	}
	userBRows, err := repo.ListByUser(ctx, userB)
	if err != nil {
		t.Fatalf("ListByUser(userB) returned error: %v", err)
	}
	if len(userBRows) != 1 || userBRows[0].DeviceToken != decoy.DeviceToken {
		t.Fatalf("ListByUser(userB) = %+v, want only the decoy token %q", userBRows, decoy.DeviceToken)
	}

	regs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	// Create() stamps CreatedAt via models.Now(); back-to-back inserts can land
	// on the same millisecond so the ORDER BY created_at DESC tie-break is
	// undefined. Assert set-membership over contract tokens rather than order,
	// and verify the decoy is excluded from the contract slice.
	contractRegs := filterDeviceRegistrationContractRows(regs)
	if len(contractRegs) != 3 {
		t.Fatalf("List() contract device registrations len = %d, want 3 in all rows %+v", len(contractRegs), regs)
	}
	gotTokens := map[string]models.DeviceRegistration{}
	for _, reg := range contractRegs {
		if !strings.HasPrefix(reg.DeviceToken, deviceRegistrationContractTokenPrefix) {
			t.Fatalf("List() contract slice included non-contract token %q", reg.DeviceToken)
		}
		gotTokens[reg.DeviceToken] = reg
	}
	for _, want := range []*models.DeviceRegistration{alpha, beta, gamma} {
		got, ok := gotTokens[want.DeviceToken]
		if !ok {
			t.Fatalf("List() missing contract token %q in rows %+v", want.DeviceToken, contractRegs)
		}
		assertDeviceRegistrationFields(t, &got, want)
	}
	// Global List (system broadcast) still returns userB's decoy too.
	if !deviceRegistrationListContainsToken(regs, decoy.DeviceToken) {
		t.Fatalf("global List() missing decoy token %q owned by userB; system broadcast must see all rows", decoy.DeviceToken)
	}

	androidRegs, err := repo.ListByPlatform(ctx, "android")
	if err != nil {
		t.Fatalf("ListByPlatform(android) returned error: %v", err)
	}
	contractAndroidRegs := filterDeviceRegistrationContractRows(androidRegs)
	if len(contractAndroidRegs) != 2 {
		t.Fatalf("ListByPlatform(android) contract registrations len = %d, want 2 in %+v", len(contractAndroidRegs), androidRegs)
	}
	gotAndroidTokens := map[string]models.DeviceRegistration{}
	for _, reg := range contractAndroidRegs {
		if reg.Platform != "android" {
			t.Fatalf("ListByPlatform(android) returned platform %q for token %q", reg.Platform, reg.DeviceToken)
		}
		gotAndroidTokens[reg.DeviceToken] = reg
	}
	for _, want := range []*models.DeviceRegistration{alpha, gamma} {
		got, ok := gotAndroidTokens[want.DeviceToken]
		if !ok {
			t.Fatalf("ListByPlatform(android) missing contract token %q in rows %+v", want.DeviceToken, contractAndroidRegs)
		}
		assertDeviceRegistrationFields(t, &got, want)
	}

	iosRegs, err := repo.ListByPlatform(ctx, "ios")
	if err != nil {
		t.Fatalf("ListByPlatform(ios) returned error: %v", err)
	}
	contractIOSRegs := filterDeviceRegistrationContractRows(iosRegs)
	if len(contractIOSRegs) != 1 || contractIOSRegs[0].DeviceToken != beta.DeviceToken {
		t.Fatalf("ListByPlatform(ios) contract registrations = %+v, want only token %q", contractIOSRegs, beta.DeviceToken)
	}

	// Update only modifies SNSEndpointARN and UpdatedAt; verify both. Other fields
	// are not touched by Update so we leave them unchanged in the expected value.
	// Stamp alpha's updated_at to a known past value via a test helper so we can
	// prove Update actually advances the persisted updated_at column. The repository
	// in-memory mutation alone would be tautological; pinning the DB value to a
	// past timestamp first lets the post-Update assertion catch a regression that
	// fails to write updated_at without relying on time.Sleep / time.Now collisions.
	const alphaPastUpdatedAtMs = int64(1_700_000_000_001)
	setDeviceRegistrationUpdatedAt(t, database, alpha.ID, alphaPastUpdatedAtMs)
	alpha.UpdatedAt = models.FromUnixMilli(alphaPastUpdatedAtMs)
	alpha.SNSEndpointARN = "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/contract-alpha-updated"
	if err := repo.Update(ctx, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	gotAlpha, err = repo.GetByToken(ctx, alpha.DeviceToken)
	if err != nil {
		t.Fatalf("GetByToken(updated alpha) returned error: %v", err)
	}
	assertDeviceRegistrationFields(t, gotAlpha, alpha)
	if gotAlpha.UpdatedAt.Time.UnixMilli() <= alphaPastUpdatedAtMs {
		t.Fatalf("GetByToken(updated alpha).UpdatedAt = %d, want > %d (Update must advance updated_at)", gotAlpha.UpdatedAt.Time.UnixMilli(), alphaPastUpdatedAtMs)
	}

	missing := *alpha
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// --- User-scoped delete cannot remove another user's row. userB cannot
	// delete userA's alpha registration; it must report ErrNotFound and leave
	// the row intact. ---
	if err := repo.DeleteByIDForUser(ctx, alpha.ID, userB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByIDForUser(alpha, userB) error = %v, want ErrNotFound (cross-user delete must not succeed)", err)
	}
	if _, err := repo.GetByID(ctx, alpha.ID); err != nil {
		t.Fatalf("alpha registration must remain after a cross-user delete attempt: %v", err)
	}

	// --- The owner can delete via the user-scoped path. ---
	if err := repo.DeleteByIDForUser(ctx, alpha.ID, userA); err != nil {
		t.Fatalf("DeleteByIDForUser(alpha, userA) returned error: %v", err)
	}
	assertDeviceRegistrationNotFoundByID(t, repo, alpha.ID)
	if err := repo.DeleteByIDForUser(ctx, alpha.ID, userA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByIDForUser(alpha again, userA) error = %v, want ErrNotFound", err)
	}

	// --- Global DeleteByToken (system path) still works. ---
	if err := repo.DeleteByToken(ctx, beta.DeviceToken); err != nil {
		t.Fatalf("DeleteByToken(beta) returned error: %v", err)
	}
	assertDeviceRegistrationNotFoundByToken(t, repo, beta.DeviceToken)
	if err := repo.DeleteByToken(ctx, beta.DeviceToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByToken(beta again) error = %v, want ErrNotFound", err)
	}

	remaining, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List(after deletes) returned error: %v", err)
	}
	survivors := filterDeviceRegistrationContractRows(remaining)
	if len(survivors) != 1 || survivors[0].DeviceToken != gamma.DeviceToken {
		t.Fatalf("List(after deletes) contract survivors = %+v, want only token %q", survivors, gamma.DeviceToken)
	}
	gotGamma, err := repo.GetByToken(ctx, gamma.DeviceToken)
	if err != nil {
		t.Fatalf("GetByToken(gamma after deletes) returned error: %v", err)
	}
	assertDeviceRegistrationFields(t, gotGamma, gamma)

	// --- Global Delete (system path) still works. ---
	if err := repo.Delete(ctx, gamma.ID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if err := repo.Delete(ctx, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma again) error = %v, want ErrNotFound", err)
	}
}

func setDeviceRegistrationUpdatedAt(t *testing.T, database *DB, id, updatedAtMs int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("UPDATE device_registrations SET updated_at = ? WHERE id = ?")
	//#nosec G701 -- test helper SQL is test-owned and only dialect placeholder rewriting changes it; updatedAtMs and id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, updatedAtMs, id)
	if err != nil {
		t.Fatalf("setDeviceRegistrationUpdatedAt(%d, %d) returned error: %v", id, updatedAtMs, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("setDeviceRegistrationUpdatedAt(%d, %d) rows affected error: %v", id, updatedAtMs, err)
	}
	if affected != 1 {
		t.Fatalf("setDeviceRegistrationUpdatedAt(%d, %d) affected = %d, want 1", id, updatedAtMs, affected)
	}
}

func filterDeviceRegistrationContractRows(regs []models.DeviceRegistration) []models.DeviceRegistration {
	var contractRegs []models.DeviceRegistration
	for _, reg := range regs {
		if strings.HasPrefix(reg.DeviceToken, deviceRegistrationContractTokenPrefix) {
			contractRegs = append(contractRegs, reg)
		}
	}
	return contractRegs
}

func deviceRegistrationListContainsToken(regs []models.DeviceRegistration, token string) bool {
	for _, reg := range regs {
		if reg.DeviceToken == token {
			return true
		}
	}
	return false
}

// deviceRegistrationRowUserID reads back the owning user_id of a single device
// registration row via a raw probe (the model intentionally omits user_id), so
// the contract can prove Create stamps the caller's id.
func deviceRegistrationRowUserID(t *testing.T, database *DB, id int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT user_id FROM device_registrations WHERE id = ?")
	var userID int64
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&userID); err != nil {
		t.Fatalf("reading device_registrations.user_id for id %d: %v", id, err)
	}
	return userID
}

func assertDeviceRegistrationFields(t *testing.T, got, want *models.DeviceRegistration) {
	t.Helper()

	if got == nil {
		t.Fatal("device registration = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("device registration.ID = %d, want %d", got.ID, want.ID)
	}
	if got.DeviceToken != want.DeviceToken {
		t.Fatalf("device registration.DeviceToken = %q, want %q", got.DeviceToken, want.DeviceToken)
	}
	if got.Platform != want.Platform {
		t.Fatalf("device registration.Platform = %q, want %q", got.Platform, want.Platform)
	}
	if got.DeviceName != want.DeviceName {
		t.Fatalf("device registration.DeviceName = %q, want %q", got.DeviceName, want.DeviceName)
	}
	if got.SNSEndpointARN != want.SNSEndpointARN {
		t.Fatalf("device registration.SNSEndpointARN = %q, want %q", got.SNSEndpointARN, want.SNSEndpointARN)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("device registration.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
	if got.UpdatedAt.Time.UnixMilli() != want.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("device registration.UpdatedAt = %d, want %d", got.UpdatedAt.Time.UnixMilli(), want.UpdatedAt.Time.UnixMilli())
	}
}

func assertDeviceRegistrationNotFoundByToken(t *testing.T, repo *DeviceRegistrationRepository, token string) {
	t.Helper()

	got, err := repo.GetByToken(context.Background(), token)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByToken(%q) error = %v, want ErrNotFound", token, err)
	}
	if got != nil {
		t.Fatalf("GetByToken(%q) registration = %+v, want nil", token, got)
	}
}

func assertDeviceRegistrationNotFoundByID(t *testing.T, repo *DeviceRegistrationRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) registration = %+v, want nil", id, got)
	}
}
