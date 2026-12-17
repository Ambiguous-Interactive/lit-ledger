package db

import (
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func runReadingHistoryExportContract(t *testing.T, database *DB) {
	t.Helper()
	ctx := t.Context()
	owner, err := NewUserRepository(database).Create(ctx, &models.User{DisplayName: "Reader"})
	if err != nil {
		t.Fatal(err)
	}
	grant := &models.LibraryMembership{LibraryID: models.DefaultLibraryID, UserID: owner, Role: models.InvitationRoleReader}
	memberships := NewLibraryMembershipRepository(database)
	if err := memberships.Upsert(ctx, grant); err != nil {
		t.Fatal(err)
	}
	bookID, err := NewBookRepository(database).Create(ctx, &models.Book{
		LibraryID: grant.LibraryID, Title: "A saved book", Source: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	history := NewReadingStatusRepository(database)
	if err := history.Upsert(ctx, owner, &models.ReadingStatus{BookID: bookID, Status: "want_to_read"}); err != nil {
		t.Fatal(err)
	}
	rows, err := history.ExportHistory(ctx, owner)
	if err != nil || len(rows) != 1 || rows[0].Title != "A saved book" || rows[0].Status != "want_to_read" ||
		rows[0].Author != "" || len(rows[0].ISBNs) != 0 || rows[0].Rating != 0 || rows[0].Review != "" ||
		!rows[0].StartedAt.Time.IsZero() || !rows[0].FinishedAt.Time.IsZero() || rows[0].UpdatedAt.Time.IsZero() {
		t.Fatalf("exported %+v, error %v", rows, err)
	}
	identifiers := NewMetadataRepository(database)
	for kind, value := range map[string]string{"isbn10": "0141439513", "isbn13": "9780141439518", "lccn": "18001222"} {
		if _, err := identifiers.CreateIdentifier(ctx, &models.Identifier{BookID: bookID, Type: kind, Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err = history.ExportHistory(ctx, owner)
	if err != nil || len(rows) != 1 {
		t.Fatalf("want one history row for a book with multiple identifiers, got %+v, error %v", rows, err)
	}
	slices.Sort(rows[0].ISBNs)
	if !slices.Equal(rows[0].ISBNs, []string{"0141439513", "9780141439518"}) {
		t.Fatalf("want only ISBN claims, got %v", rows[0].ISBNs)
	}
	grant.Role = models.InvitationRoleRevoked
	if err := memberships.Upsert(ctx, grant); err != nil {
		t.Fatal(err)
	}
	rows, err = history.ExportHistory(ctx, owner)
	if err != nil || len(rows) != 0 {
		t.Fatalf("export after revocation returned %+v, error %v", rows, err)
	}
}
