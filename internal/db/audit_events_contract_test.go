package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestAuditEventRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "audit_events", func(t *testing.T, database *DB) {
		ctx := context.Background()
		userRepo := NewUserRepository(database)
		libraryRepo := NewLibraryRepository(database)
		auditRepo := NewAuditEventRepository(database)

		actor := createLibraryContractUser(t, userRepo, "Audit Actor", "audit-actor@example.test")
		target := createLibraryContractUser(t, userRepo, "Audit Target", "audit-target@example.test")
		library := &models.Library{Name: "Audit Contract Library", CreatedByUserID: &actor.ID}
		if _, err := libraryRepo.Create(ctx, library); err != nil {
			t.Fatalf("Create(audit library) returned error: %v", err)
		}

		for _, bad := range []*models.AuditEvent{
			nil,
			{EventType: "", TargetType: "user", TargetID: "1", Outcome: models.AuditOutcomeSuccess},
			{EventType: models.AuditEventInvitationCreated, TargetType: "", TargetID: "1", Outcome: models.AuditOutcomeSuccess},
			{EventType: models.AuditEventInvitationCreated, TargetType: "invitation", TargetID: "", Outcome: models.AuditOutcomeSuccess},
			{EventType: models.AuditEventInvitationCreated, TargetType: "invitation", TargetID: "1", Outcome: ""},
			{EventType: models.AuditEventInvitationCreated, TargetType: "invitation", TargetID: "1", Outcome: models.AuditOutcomeSuccess, ActorUserID: auditContractInt64Ptr(-1)},
			{EventType: models.AuditEventInvitationCreated, TargetType: "invitation", TargetID: "1", Outcome: models.AuditOutcomeSuccess, LibraryID: auditContractInt64Ptr(0)},
		} {
			if _, err := auditRepo.Record(ctx, bad); err == nil {
				t.Fatalf("Record(%+v) returned nil error, want validation failure", bad)
			}
		}

		first := &models.AuditEvent{
			EventType:      models.AuditEventInvitationCreated,
			ActorUserID:    &actor.ID,
			ActorSessionID: auditContractInt64Ptr(101),
			TargetType:     models.AuditTargetInvitation,
			TargetID:       "77",
			TargetUserID:   &target.ID,
			LibraryID:      &library.ID,
			Outcome:        models.AuditOutcomeSuccess,
			IPAddress:      "203.0.113.10",
			UserAgent:      strings.Repeat("a", models.MaxAuditUserAgentBytes+25),
			Metadata: map[string]string{
				"role":         models.InvitationRoleReader,
				"libraryScope": models.FormatLibraryScope(library.ID),
			},
		}
		if _, err := auditRepo.Record(ctx, first); err != nil {
			t.Fatalf("Record(first) returned error: %v", err)
		}
		if first.ID <= 0 {
			t.Fatalf("Record(first) ID = %d, want > 0", first.ID)
		}
		if first.OccurredAt.Time.IsZero() {
			t.Fatalf("Record(first) OccurredAt is zero")
		}
		if len(first.UserAgent) != models.MaxAuditUserAgentBytes {
			t.Fatalf("Record(first) UserAgent length = %d, want cap %d", len(first.UserAgent), models.MaxAuditUserAgentBytes)
		}

		second := &models.AuditEvent{
			EventType:    models.AuditEventMembershipRevoked,
			ActorUserID:  &actor.ID,
			TargetType:   models.AuditTargetLibraryMembership,
			TargetID:     models.FormatLibraryScope(library.ID) + ":user:" + "999",
			TargetUserID: &target.ID,
			LibraryID:    &library.ID,
			Outcome:      models.AuditOutcomeSuccess,
		}
		if _, err := auditRepo.Record(ctx, second); err != nil {
			t.Fatalf("Record(second) returned error: %v", err)
		}

		got, err := auditRepo.GetByID(ctx, first.ID)
		if err != nil {
			t.Fatalf("GetByID(first) returned error: %v", err)
		}
		if got.EventType != first.EventType || got.TargetType != first.TargetType || got.TargetID != first.TargetID {
			t.Fatalf("GetByID(first) = %+v, want event/target fields from %+v", got, first)
		}
		if got.Metadata["role"] != models.InvitationRoleReader || got.Metadata["libraryScope"] != models.FormatLibraryScope(library.ID) {
			t.Fatalf("GetByID(first) metadata = %+v, want role and libraryScope", got.Metadata)
		}
		if got.ActorUserID == nil || *got.ActorUserID != actor.ID {
			t.Fatalf("GetByID(first) ActorUserID = %v, want %d", got.ActorUserID, actor.ID)
		}
		if got.LibraryID == nil || *got.LibraryID != library.ID {
			t.Fatalf("GetByID(first) LibraryID = %v, want %d", got.LibraryID, library.ID)
		}
		if len(got.UserAgent) != models.MaxAuditUserAgentBytes {
			t.Fatalf("GetByID(first) UserAgent length = %d, want cap %d", len(got.UserAgent), models.MaxAuditUserAgentBytes)
		}

		updateQuery := database.Dialect().RewritePlaceholders("UPDATE audit_events SET event_type = ? WHERE id = ?")
		//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; event type and id are bound parameters
		if _, err := database.Writer().ExecContext(ctx, updateQuery, models.AuditEventSessionLoggedOut, first.ID); err == nil {
			t.Fatal("direct UPDATE audit_events returned nil error, want append-only trigger failure")
		}
		deleteQuery := database.Dialect().RewritePlaceholders("DELETE FROM audit_events WHERE id = ?")
		//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; id is a bound parameter
		if _, err := database.Writer().ExecContext(ctx, deleteQuery, first.ID); err == nil {
			t.Fatal("direct DELETE audit_events returned nil error, want append-only trigger failure")
		}
		gotAfterTamperAttempts, err := auditRepo.GetByID(ctx, first.ID)
		if err != nil {
			t.Fatalf("GetByID(first after append-only trigger attempts) returned error: %v", err)
		}
		if gotAfterTamperAttempts.EventType != first.EventType {
			t.Fatalf("GetByID(first after append-only trigger attempts) EventType = %q, want %q", gotAfterTamperAttempts.EventType, first.EventType)
		}

		if _, err := auditRepo.GetByID(ctx, 999999999); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID(missing) error = %v, want ErrNotFound", err)
		}

		all, total, err := auditRepo.List(ctx, AuditEventListFilter{Limit: 10})
		if err != nil {
			t.Fatalf("List(all) returned error: %v", err)
		}
		if total < 2 || len(all) < 2 {
			t.Fatalf("List(all) got len=%d total=%d, want at least two audit rows", len(all), total)
		}
		if all[0].ID != second.ID || all[1].ID != first.ID {
			t.Fatalf("List(all) order ids = [%d,%d], want newest id first [%d,%d]", all[0].ID, all[1].ID, second.ID, first.ID)
		}

		filtered, total, err := auditRepo.List(ctx, AuditEventListFilter{
			EventType: models.AuditEventInvitationCreated,
			LibraryID: library.ID,
			Limit:     10,
		})
		if err != nil {
			t.Fatalf("List(filtered) returned error: %v", err)
		}
		if total != 1 || len(filtered) != 1 || filtered[0].ID != first.ID {
			t.Fatalf("List(filtered) = len=%d total=%d rows=%+v, want first row only", len(filtered), total, filtered)
		}

		if _, _, err := auditRepo.List(ctx, AuditEventListFilter{ActorUserID: -1}); err == nil {
			t.Fatal("List(bad actor user) returned nil error, want validation failure")
		}
	})
}

func TestAuditEventTransactionalRollbackContract(t *testing.T) {
	runRepositoryContract(t, "audit_events_transactional_rollback", func(t *testing.T, database *DB) {
		ctx := context.Background()
		tokenHash, err := models.HashInvitationToken("rollback-audit-invitation-token")
		if err != nil {
			t.Fatalf("HashInvitationToken returned error: %v", err)
		}
		if _, err := database.Writer().ExecContext(ctx, "DROP TABLE audit_events"); err != nil {
			t.Fatalf("DROP TABLE audit_events returned error: %v", err)
		}

		invitation := &models.Invitation{
			Label:        "Rollback Audit Invite",
			LibraryScope: models.FormatLibraryScope(models.DefaultLibraryID),
			Role:         models.InvitationRoleReader,
			TokenHash:    tokenHash,
			ExpiresAt:    models.FromUnixMilli(4_102_444_800_000),
		}
		if _, err := NewInvitationRepository(database).CreateWithAudit(ctx, invitation, "203.0.113.10", "rollback-agent"); err == nil {
			t.Fatal("CreateWithAudit with missing audit_events table returned nil error, want audit failure")
		}

		query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM invitations WHERE token_hash = ?")
		var count int
		//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; token hash is a bound parameter
		if err := database.Reader().QueryRowContext(ctx, query, tokenHash).Scan(&count); err != nil {
			t.Fatalf("counting invitation rollback rows returned error: %v", err)
		}
		if count != 0 {
			t.Fatalf("invitation rows after failed transactional audit = %d, want 0", count)
		}
	})
}

func auditContractInt64Ptr(value int64) *int64 {
	return &value
}
