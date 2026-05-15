package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	deviceRegistrationContractSlug         = "device_registration"
	deviceRegistrationContractTokenPrefix  = "contract.device-registration."
	deviceRegistrationContractTokenPattern = deviceRegistrationContractTokenPrefix + "%"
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

func cleanDeviceRegistrationContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, deviceRegistrationContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM device_registrations WHERE device_token LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract token pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, deviceRegistrationContractTokenPattern); err != nil {
		t.Fatalf("cleaning device registration contract table with %q: %v", query, err)
	}
}

func runDeviceRegistrationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewDeviceRegistrationRepository(database)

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
		id, err := repo.Create(ctx, reg)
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

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	decoy := &models.DeviceRegistration{
		DeviceToken: "seed.decoy.device-registration.alpha",
		Platform:    "android",
		DeviceName:  "Decoy Device",
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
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

	if err := repo.Delete(ctx, alpha.ID); err != nil {
		t.Fatalf("Delete(alpha) returned error: %v", err)
	}
	assertDeviceRegistrationNotFoundByID(t, repo, alpha.ID)
	if err := repo.Delete(ctx, alpha.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(alpha again) error = %v, want ErrNotFound", err)
	}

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
