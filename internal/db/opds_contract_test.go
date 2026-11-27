package db

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/wallstop/lit-ledger/internal/models"
)

func TestOPDSRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "opds", func(t *testing.T, database *DB) {
		ctx := t.Context()
		users := NewUserRepository(database)
		owner, err := users.Create(ctx, &models.User{DisplayName: "OPDS reader"})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := users.Create(ctx, &models.User{DisplayName: "Other OPDS reader"})
		if err != nil {
			t.Fatal(err)
		}
		credentials := NewOPDSRepository(database)
		libraryID := models.DefaultLibraryID
		item := models.OPDSCredential{ID: uuid.NewString(), Label: "My device", LibraryID: libraryID, CreatedAt: models.Now()}
		hash, err := models.HashOPDSCredential("fixture-only-password")
		if err != nil {
			t.Fatal(err)
		}
		if err := credentials.Issue(ctx, item, owner, 0, hash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("issuing outside the owner's scope returned %v, want not found", err)
		}
		membership := &models.LibraryMembership{LibraryID: libraryID, UserID: owner, Role: models.InvitationRoleReader}
		memberships := NewLibraryMembershipRepository(database)
		if err := memberships.Upsert(ctx, membership); err != nil {
			t.Fatal(err)
		}
		if err := credentials.Issue(ctx, item, owner, 0, hash); err != nil {
			t.Fatal(err)
		}
		access, err := credentials.Authenticate(ctx, hash)
		if err != nil || access.LibraryID != libraryID || access.UserID != owner || access.CredentialID != item.ID {
			t.Fatalf("unexpected OPDS scope %+v: %v", access, err)
		}
		if items, err := credentials.ListEPUBs(ctx, access, "", false, 51, 0); err != nil || items == nil || len(items) != 0 {
			t.Fatalf("authorized empty catalog returned %v, %v", items, err)
		}
		const titleQuery = "100%_!"
		copies := make(map[string]string)
		for _, fixture := range []struct {
			title       string
			publishedAt int64
		}{
			{"Guide to 100%_! Books", 1700000000000},
			{"Guide to 100 copies_!", 1700000001000},
			{"Guide to 100%x!", 1700000001000},
		} {
			title := fixture.title
			bookID, err := NewBookRepository(database).Create(ctx, &models.Book{Title: title, Source: "manual", LibraryID: libraryID})
			if err != nil {
				t.Fatal(err)
			}
			assetID := uuid.NewString()
			editionID, err := NewEditionsRepository(database).Create(ctx, &models.Edition{BookID: bookID, Format: "epub", SourceID: assetID})
			if err != nil {
				t.Fatal(err)
			}
			now := models.Now()
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at)
				VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', 1, ?, '', 'clean', ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound asset, book scope, and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query, assetID, libraryID, editionID, assetID+".epub",
				"2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881", now, models.FromUnixMilli(fixture.publishedAt)); err != nil {
				t.Fatal(err)
			}
			copies[title] = assetID
		}
		if items, err := credentials.ListEPUBs(ctx, access, titleQuery, false, 51, 0); err != nil ||
			len(items) != 1 || items[0].AssetID != copies["Guide to 100%_! Books"] {
			t.Fatalf("literal title search returned %v, %v", items, err)
		}
		for offset, title := range []string{"Guide to 100 copies_!", "Guide to 100%x!", "Guide to 100%_! Books"} {
			items, err := credentials.ListEPUBs(ctx, access, "", true, 1, offset)
			if err != nil || len(items) != 1 || items[0].AssetID != copies[title] {
				t.Fatalf("recent copy at offset %d = %+v, want %q: %v", offset, items, title, err)
			}
		}
		revoked := *membership
		revoked.Role = models.InvitationRoleRevoked
		if err := memberships.Upsert(ctx, &revoked); err != nil {
			t.Fatal(err)
		}
		if items, err := credentials.ListEPUBs(ctx, access, titleQuery, false, 51, 0); !errors.Is(err, ErrNotFound) || len(items) != 0 {
			t.Errorf("catalog with a stale library grant returned %v, %v, want not found", items, err)
		}
		if err := memberships.Upsert(ctx, membership); err != nil {
			t.Fatal(err)
		}
		if items, total, err := credentials.ListForUser(ctx, owner, 20, 0); err != nil || total != 1 || len(items) != 1 || items[0].ID != item.ID {
			t.Fatalf("listing the owner's credential returned %+v, total %d: %v", items, total, err)
		}
		if err := credentials.Revoke(ctx, item.ID, peer, 0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("another user revoked the credential: %v", err)
		}
		if err := credentials.Revoke(ctx, item.ID, owner, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := credentials.Authenticate(ctx, hash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("revoked credential remained active: %v", err)
		}
		if items, err := credentials.ListEPUBs(ctx, access, titleQuery, false, 51, 0); !errors.Is(err, ErrNotFound) || len(items) != 0 {
			t.Errorf("catalog with a stale credential returned %v, %v, want not found", items, err)
		}
		for _, eventType := range []string{models.AuditEventOPDSCredentialIssued, models.AuditEventOPDSCredentialRevoked} {
			events, total, err := NewAuditEventRepository(database).List(ctx, AuditEventListFilter{
				EventType: eventType, ActorUserID: owner, LibraryID: libraryID,
			})
			if err != nil || total != 1 || len(events) != 1 || events[0].TargetID != item.ID || events[0].TargetType != models.AuditTargetOPDSCredential {
				t.Fatalf("unexpected %s audit result %+v, total %d: %v", eventType, events, total, err)
			}
		}

		item.ID = "00000000-0000-4000-8000-000000000003"
		if err := credentials.Issue(ctx, item, owner, 0, hash); err != nil {
			t.Fatal(err)
		}
		newerAt := models.UnixTime{Time: item.CreatedAt.Time.Add(time.Second)}
		higher := models.OPDSCredential{ID: "00000000-0000-4000-8000-000000000002", Label: item.Label, LibraryID: libraryID, CreatedAt: newerAt}
		lower := models.OPDSCredential{ID: "00000000-0000-4000-8000-000000000001", Label: item.Label, LibraryID: libraryID, CreatedAt: newerAt}
		for _, duplicate := range []models.OPDSCredential{lower, higher} {
			duplicateHash, err := models.HashOPDSCredential("fixture-" + duplicate.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := credentials.Issue(ctx, duplicate, owner, 0, duplicateHash); err != nil {
				t.Fatal(err)
			}
		}
		for offset, expected := range []string{higher.ID, lower.ID, item.ID} {
			items, total, err := credentials.ListForUser(ctx, owner, 1, offset)
			if err != nil || total != 3 || len(items) != 1 || items[0].ID != expected {
				t.Fatalf("credential offset %d returned %+v, total %d, want %s: %v", offset, items, total, expected, err)
			}
		}
		if result, err := users.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, owner, models.Now()); err != nil || !result.Deactivated {
			t.Fatalf("deactivating the credential owner: %+v, %v", result, err)
		}
		if items, total, err := credentials.ListForUser(ctx, owner, 20, 0); err != nil || total != 0 || len(items) != 0 {
			t.Fatalf("deactivation left credentials behind: %+v, %d, %v", items, total, err)
		}
	})
}
