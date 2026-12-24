package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	contentReportContractSlug      = "content_reports"
	contentReportContractReasonTag = "content-report-contract-"

	// contentReportContractDecoyReason is deliberately NOT contract-tagged:
	// it simulates a foreign open report in the same library so every
	// List/count assertion is proven baseline-relative rather than
	// total-relative (rule 32 isolation).
	contentReportContractDecoyReason = "seed decoy content report row"

	// Contract display names under the shared user-content prefix so cleanup
	// can wipe them with a LIKE pattern after the child rows.
	contentReportContractUserDisplayNamePrefix = userContentContractUserDisplayNamePrefix + "Report "
	contentReportContractReporterDisplayName   = contentReportContractUserDisplayNamePrefix + "Reporter"
	contentReportContractReportedDisplayName   = contentReportContractUserDisplayNamePrefix + "Reported"
	contentReportContractAdminDisplayName      = contentReportContractUserDisplayNamePrefix + "Admin"

	contentReportContractBookTitlePrefix = "Contract Content Report Book "
	contentReportContractLibraryPrefix   = "Contract Content Report Library "
)

// TestContentReportRepositoryContract exercises ContentReportRepository
// against both SQLite (locally) and the CI-provisioned Postgres service via
// the shared repository contract harness. The contract pins the create-time
// shape (status always starts 'open', write-time stamps, NULL on-disk shape
// of the optional subject and dismissal columns), the reader round trip,
// the open-only paginated library queue ordered id DESC, the open-only
// count, the dismiss update that touches ONLY the dismissal fields, and the
// CHECK constraints on status and reason length.
func TestContentReportRepositoryContract(t *testing.T) {
	runRepositoryContract(t, contentReportContractSlug, func(t *testing.T, database *DB) {
		cleanContentReportContractTables(t, database)
		t.Cleanup(func() {
			cleanContentReportContractTables(t, database)
		})
		runContentReportRepositoryContract(t, database)
	})
}

// cleanContentReportContractTables wipes contract content_reports rows
// (plus any decoy by its exact reason), then the seeded contract books,
// libraries, and users — in FK order (child content first).
func cleanContentReportContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, contentReportContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM content_reports
				WHERE reason LIKE ? OR reason = ?
				   OR library_id IN (SELECT id FROM libraries WHERE name LIKE ?)
				   OR reporter_user_id IN (SELECT id FROM users WHERE display_name LIKE ?)
				   OR reported_user_id IN (SELECT id FROM users WHERE display_name LIKE ?)
				   OR dismissed_by_user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{
				contentReportContractReasonTag + "%",
				contentReportContractDecoyReason,
				contentReportContractLibraryPrefix + "%",
				contentReportContractUserDisplayNamePrefix + "%",
				contentReportContractUserDisplayNamePrefix + "%",
				contentReportContractUserDisplayNamePrefix + "%",
			},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ?",
			args:  []any{contentReportContractBookTitlePrefix + "%"},
		},
		{
			query: "DELETE FROM libraries WHERE name LIKE ?",
			args:  []any{contentReportContractLibraryPrefix + "%"},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{contentReportContractUserDisplayNamePrefix + "%"},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning content report contract tables with %q: %v", query, err)
		}
	}
}

func runContentReportRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewContentReportRepository(database)

	reporter := createUserContentContractUser(t, database, contentReportContractReporterDisplayName)
	reported := createUserContentContractUser(t, database, contentReportContractReportedDisplayName)
	admin := createUserContentContractUser(t, database, contentReportContractAdminDisplayName)
	library := createContentReportContractLibrary(t, database, contentReportContractLibraryPrefix+"Main")
	otherLibrary := createContentReportContractLibrary(t, database, contentReportContractLibraryPrefix+"Other")
	queueLibrary := createContentReportContractLibrary(t, database, contentReportContractLibraryPrefix+"Queue")
	book := createUserContentContractBook(t, database, contentReportContractBookTitlePrefix+"Main")

	// --- Fail-fast guards before any DB access. ---
	if _, err := repo.Create(ctx, &models.ContentReport{LibraryID: library, ReporterUserID: 0, Reason: contentReportContractReasonTag + "guard"}); err == nil {
		t.Fatal("Create(reporter=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.Create(ctx, &models.ContentReport{LibraryID: 0, ReporterUserID: reporter, Reason: contentReportContractReasonTag + "guard"}); err == nil {
		t.Fatal("Create(library=0) returned nil error, want positive-libraryID guard failure")
	}
	if _, err := repo.Create(ctx, &models.ContentReport{LibraryID: library, ReporterUserID: reporter, BookID: int64Ptr(0), Reason: contentReportContractReasonTag + "guard"}); err == nil {
		t.Fatal("Create(bookId=0) returned nil error, want optional-subject guard failure")
	}
	if _, err := repo.GetByID(ctx, 0); err == nil {
		t.Fatal("GetByID(id=0) returned nil error, want ErrNotFound guard")
	}
	if _, err := repo.ListByLibrary(ctx, 0, 10, 0); err == nil {
		t.Fatal("ListByLibrary(library=0) returned nil error, want positive-libraryID guard failure")
	}
	if _, err := repo.CountByLibrary(ctx, 0); err == nil {
		t.Fatal("CountByLibrary(library=0) returned nil error, want positive-libraryID guard failure")
	}
	if _, _, err := repo.Dismiss(ctx, 1, 0, ""); err == nil {
		t.Fatal("Dismiss(dismissedBy=0) returned nil error, want positive-userID guard failure")
	}
	if _, _, err := repo.Dismiss(ctx, 0, admin, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Dismiss(id=0) error = %v, want ErrNotFound", err)
	}

	// --- Missing-row paths up front. ---
	if got, err := repo.GetByID(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(missing) error = %v, want ErrNotFound (got report=%+v)", err, got)
	}
	if _, got, err := repo.Dismiss(ctx, 9_999_999, admin, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Dismiss(missing) error = %v, want ErrNotFound (got report=%+v)", err, got)
	}

	// --- Create a book report: status starts open, ids and stamps are real. ---
	bookReport, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      library,
		BookID:         &book,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "book",
	})
	if err != nil {
		t.Fatalf("Create(book report) returned error: %v", err)
	}
	if bookReport.ID <= 0 {
		t.Fatalf("Create(book report) returned non-positive id %d", bookReport.ID)
	}
	if bookReport.Status != models.ContentReportStatusOpen {
		t.Fatalf("created status = %q, want open (reports never start dismissed)", bookReport.Status)
	}
	if bookReport.LibraryID != library || bookReport.BookID == nil || *bookReport.BookID != book || bookReport.ReportedUserID != nil || bookReport.ReporterUserID != reporter {
		t.Fatalf("created book report = %+v, want the stored scope/subjects", bookReport)
	}
	if bookReport.DismissedByUserID != nil || bookReport.DismissalNote != nil {
		t.Fatalf("created book report dismissal fields = %+v/%+v, want NULL", bookReport.DismissedByUserID, bookReport.DismissalNote)
	}
	if bookReport.CreatedAt.Time.IsZero() || bookReport.UpdatedAt.Time.IsZero() {
		t.Fatalf("created report timestamps zero: %v/%v, want write-time stamps", bookReport.CreatedAt, bookReport.UpdatedAt)
	}

	// --- Create a member report: book stays NULL, reported user is set. ---
	memberReport, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      library,
		ReportedUserID: &reported,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "member",
	})
	if err != nil {
		t.Fatalf("Create(member report) returned error: %v", err)
	}
	if memberReport.BookID != nil || memberReport.ReportedUserID == nil || *memberReport.ReportedUserID != reported {
		t.Fatalf("created member report subjects = %+v, want book NULL + reported user set", memberReport)
	}

	// --- Reader round trip, including the on-disk NULL shape the Go scanner
	// cannot distinguish from an empty value. ---
	gotBook, err := repo.GetByID(ctx, bookReport.ID)
	if err != nil {
		t.Fatalf("GetByID(book report) returned error: %v", err)
	}
	if gotBook.Reason != contentReportContractReasonTag+"book" || gotBook.Status != models.ContentReportStatusOpen {
		t.Fatalf("GetByID(book report) = %+v, want the stored open row", gotBook)
	}
	assertContentReportColumnIsNULL(t, database, bookReport.ID, "reported_user_id")
	assertContentReportColumnIsNULL(t, database, bookReport.ID, "dismissed_by_user_id")
	assertContentReportColumnIsNULL(t, database, bookReport.ID, "dismissal_note")
	assertContentReportColumnIsNULL(t, database, memberReport.ID, "book_id")

	// A report filed in another library is invisible to this library's queue.
	if _, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      otherLibrary,
		ReportedUserID: &reported,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "other-library",
	}); err != nil {
		t.Fatalf("Create(other-library report) returned error: %v", err)
	}
	if got, err := repo.CountByLibrary(ctx, otherLibrary); err != nil || got != 1 {
		t.Fatalf("CountByLibrary(other) = %d, %v; want 1, nil", got, err)
	}

	// --- Dismiss touches ONLY the dismissal fields. ---
	before, err := repo.GetByID(ctx, bookReport.ID)
	if err != nil {
		t.Fatalf("GetByID(before dismiss) returned error: %v", err)
	}
	dismissed, transitioned, err := repo.Dismiss(ctx, bookReport.ID, admin, "handled offline")
	if err != nil {
		t.Fatalf("Dismiss(book report) returned error: %v", err)
	}
	if !transitioned {
		t.Fatal("first dismissal reported transitioned=false, want a real transition")
	}
	if dismissed.Status != models.ContentReportStatusDismissed || dismissed.DismissedByUserID == nil || *dismissed.DismissedByUserID != admin || dismissed.DismissalNote == nil || *dismissed.DismissalNote != "handled offline" {
		t.Fatalf("dismissed report = %+v, want dismissed status + admin + note", dismissed)
	}
	if dismissed.LibraryID != before.LibraryID || dismissed.ReporterUserID != before.ReporterUserID || dismissed.Reason != before.Reason || dismissed.CreatedAt != before.CreatedAt {
		t.Fatalf("dismiss rewrote create-time fields: before=%+v after=%+v", before, dismissed)
	}
	if dismissed.BookID == nil || before.BookID == nil || *dismissed.BookID != *before.BookID {
		t.Fatalf("dismiss rewrote the reported book: before=%v after=%v", before.BookID, dismissed.BookID)
	}
	if dismissed.UpdatedAt.Time.UnixMilli() < before.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("dismiss updatedAt %v predates the create stamp %v", dismissed.UpdatedAt, before.UpdatedAt)
	}
	// --- A racing second dismissal cannot overwrite the first. The update
	// is conditional on status = 'open', so the later call observes the
	// first admin's actor/note unchanged. ---
	secondAdmin := createUserContentContractUser(t, database, contentReportContractAdminDisplayName+"-second")
	raced, racedChanged, err := repo.Dismiss(ctx, bookReport.ID, secondAdmin, "second admin raced")
	if err != nil {
		t.Fatalf("second Dismiss returned error: %v", err)
	}
	if racedChanged {
		t.Fatal("racing second dismissal reported transitioned=true, want the loser to see changed=false")
	}
	if raced.DismissedByUserID == nil || *raced.DismissedByUserID != admin {
		t.Fatalf("second dismiss actor = %v, want the FIRST admin %d (no overwrite)", raced.DismissedByUserID, admin)
	}
	if raced.DismissalNote == nil || *raced.DismissalNote != "handled offline" {
		t.Fatalf("second dismiss note = %v, want the first note %q (no overwrite)", raced.DismissalNote, "handled offline")
	}

	// --- Exactly one subject: the CHECK rejects neither-subject and
	// both-subject rows at the constraint, not in a caller. ---
	if _, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      library,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "no-subject",
	}); err == nil {
		t.Fatal("Create(no subject) returned nil error, want the exactly-one-subject CHECK to reject it")
	}
	both := bookReport.BookID
	if _, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      library,
		BookID:         both,
		ReportedUserID: &reported,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "both-subjects",
	}); err == nil {
		t.Fatal("Create(book + member subjects) returned nil error, want the exactly-one-subject CHECK to reject it")
	}

	assertContentReportColumnIsNULL(t, database, memberReport.ID, "dismissed_by_user_id")

	// A sibling report is untouched by another row's dismissal.
	untouched, err := repo.GetByID(ctx, memberReport.ID)
	if err != nil {
		t.Fatalf("GetByID(member report after dismiss) returned error: %v", err)
	}
	if untouched.Status != models.ContentReportStatusOpen || untouched.DismissedByUserID != nil || untouched.DismissalNote != nil {
		t.Fatalf("sibling report moved after another dismissal: %+v, want untouched open row", untouched)
	}

	// Re-dismissing updates only the dismissal fields (idempotent close).
	// Re-dismissing is idempotent: the conditional update observes the row
	// already dismissed and returns the FIRST admin's actor/note unchanged.
	reChanged := false
	if _, reChanged, err = repo.Dismiss(ctx, bookReport.ID, admin, ""); err != nil {
		t.Fatalf("Dismiss(already dismissed) returned error: %v", err)
	}
	if reChanged {
		t.Fatal("re-dismissal reported transitioned=true, want false (no second transition)")
	}
	stillFirst, err := repo.GetByID(ctx, bookReport.ID)
	if err != nil {
		t.Fatalf("GetByID(re-dismissed) returned error: %v", err)
	}
	if stillFirst.DismissalNote == nil || *stillFirst.DismissalNote != "handled offline" {
		t.Fatalf("re-dismissal note = %v, want the first dismissal's note preserved", stillFirst.DismissalNote)
	}
	if stillFirst.Status != models.ContentReportStatusDismissed || stillFirst.DismissedByUserID == nil || *stillFirst.DismissedByUserID != admin {
		t.Fatalf("re-dismissed report = %+v, want dismissed status + admin preserved", stillFirst)
	}

	// --- The open-only library queue, in a library holding ONLY the baseline
	// decoy plus freshly created contract rows: every List/count assertion is
	// baseline-relative (rule 32), and id DESC puts the newest id — always a
	// post-baseline contract row — directly at the baseline offset. ---
	insertContentReportDecoy(t, database, queueLibrary, reported)
	baseline, err := repo.CountByLibrary(ctx, queueLibrary)
	if err != nil {
		t.Fatalf("CountByLibrary(baseline) returned error: %v", err)
	}
	if baseline != 1 {
		t.Fatalf("baseline open count for queue library = %d, want 1 (the decoy)", baseline)
	}

	queuedBook, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      queueLibrary,
		BookID:         &book,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "queue-book",
	})
	if err != nil {
		t.Fatalf("Create(queue book report) returned error: %v", err)
	}
	queuedMember, err := repo.Create(ctx, &models.ContentReport{
		LibraryID:      queueLibrary,
		ReportedUserID: &reported,
		ReporterUserID: reporter,
		Reason:         contentReportContractReasonTag + "queue-member",
	})
	if err != nil {
		t.Fatalf("Create(queue member report) returned error: %v", err)
	}

	if got, err := repo.CountByLibrary(ctx, queueLibrary); err != nil || got != baseline+2 {
		t.Fatalf("CountByLibrary(queue after creates) = %d, %v; want baseline %d + 2", got, err, baseline)
	}
	fullPage, err := repo.ListByLibrary(ctx, queueLibrary, 10, 0)
	if err != nil {
		t.Fatalf("ListByLibrary(full page) returned error: %v", err)
	}
	if len(fullPage) != baseline+2 {
		t.Fatalf("ListByLibrary returned %d rows, want baseline %d + 2 contract rows", len(fullPage), baseline)
	}
	// id DESC: the newest id leads, so the contract delta occupies the front
	// of the page and the pre-baseline decoy rows trail behind it.
	if fullPage[0].ID != queuedMember.ID || fullPage[1].ID != queuedBook.ID {
		t.Fatalf("queue order = %d,%d, want %d,%d (id DESC)", fullPage[0].ID, fullPage[1].ID, queuedMember.ID, queuedBook.ID)
	}
	for i := 2; i < len(fullPage); i++ {
		if strings.HasPrefix(fullPage[i].Reason, contentReportContractReasonTag) {
			t.Fatalf("position %d holds unexpected contract row %q; want only non-contract decoys after the contract delta", i, fullPage[i].Reason)
		}
	}
	// LEFT JOIN enrichment resolves the subject fields; each view carries the
	// enrichment for its own subject kind and NULL for the other.
	bookView := fullPage[1]
	if bookView.BookTitle == nil || *bookView.BookTitle != contentReportContractBookTitlePrefix+"Main" || bookView.ReportedUserName != nil {
		t.Fatalf("book report view enrichment = %v/%v, want book title resolved + user name nil", bookView.BookTitle, bookView.ReportedUserName)
	}
	memberView := fullPage[0]
	if memberView.ReportedUserName == nil || *memberView.ReportedUserName != contentReportContractReportedDisplayName || memberView.BookTitle != nil {
		t.Fatalf("member report view enrichment = %v/%v, want user name resolved + book title nil", memberView.BookTitle, memberView.ReportedUserName)
	}

	// Pagination pages by id DESC; the contract delta fills offset 0 exactly.
	firstPage, err := repo.ListByLibrary(ctx, queueLibrary, 2, 0)
	if err != nil {
		t.Fatalf("ListByLibrary(page at offset 0) returned error: %v", err)
	}
	if len(firstPage) != 2 || firstPage[0].ID != queuedMember.ID || firstPage[1].ID != queuedBook.ID {
		t.Fatalf("page at offset 0 = %+v, want the two contract reports", firstPage)
	}
	tailPage, err := repo.ListByLibrary(ctx, queueLibrary, 10, 2)
	if err != nil {
		t.Fatalf("ListByLibrary(page past the contract delta) returned error: %v", err)
	}
	if len(tailPage) != baseline {
		t.Fatalf("page past the contract delta returned %d rows, want only the %d baseline decoy rows", len(tailPage), baseline)
	}
	for _, row := range tailPage {
		if strings.HasPrefix(row.Reason, contentReportContractReasonTag) {
			t.Fatalf("tail page holds contract row %q; want only the pre-baseline decoy", row.Reason)
		}
	}

	// Dismissing a queued report retires it from the open queue and count.
	if _, _, err := repo.Dismiss(ctx, queuedBook.ID, admin, "queued dismiss"); err != nil {
		t.Fatalf("Dismiss(queued book report) returned error: %v", err)
	}
	if got, err := repo.CountByLibrary(ctx, queueLibrary); err != nil || got != baseline+1 {
		t.Fatalf("CountByLibrary(queue after dismiss) = %d, %v; want baseline %d + 1", got, err, baseline)
	}
	afterDismiss, err := repo.ListByLibrary(ctx, queueLibrary, 10, 0)
	if err != nil {
		t.Fatalf("ListByLibrary(after dismiss) returned error: %v", err)
	}
	if len(afterDismiss) != baseline+1 {
		t.Fatalf("queue after dismiss returned %d rows, want baseline %d + 1", len(afterDismiss), baseline)
	}
	for _, row := range afterDismiss {
		if row.ID == queuedBook.ID {
			t.Fatalf("dismissed report %d still listed in the open queue", queuedBook.ID)
		}
	}
	if afterDismiss[0].ID != queuedMember.ID {
		t.Fatalf("queue after dismiss leads with %d, want %d (id DESC)", afterDismiss[0].ID, queuedMember.ID)
	}

	// --- CHECK constraints: status enum and reason length. ---
	if err := insertRawContentReport(t, database, library, reporter, "not-a-status"); err == nil {
		t.Fatal("raw insert with status 'not-a-status' returned nil error, want CHECK constraint failure")
	}
	if _, err := insertRawContentReportWithReason(t, database, library, reporter, models.ContentReportStatusOpen, ""); err == nil {
		t.Fatal("raw insert with empty reason returned nil error, want CHECK constraint failure")
	}
	if _, err := insertRawContentReportWithReason(t, database, library, reporter, models.ContentReportStatusOpen, strings.Repeat("x", 2001)); err == nil {
		t.Fatal("raw insert with 2001-character reason returned nil error, want CHECK constraint failure")
	}
}

// int64Ptr is a tiny helper for optional-id pointers in guard probes.
func int64Ptr(v int64) *int64 {
	return &v
}

// createContentReportContractLibrary inserts a libraries row via raw SQL so
// the contract seeds work on both dialects.
func createContentReportContractLibrary(t *testing.T, database *DB, name string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO libraries (name, created_at, updated_at)
		VALUES (?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; the library name is still bound as a parameter
	if err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		name,
		userContentContractBookTimestampMillis,
		userContentContractBookTimestampMillis,
	).Scan(&id); err != nil {
		t.Fatalf("creating content report contract library %q: %v", name, err)
	}
	return id
}

// insertContentReportDecoy adds a non-contract open report to the library so
// List/count assertions must stay baseline-relative (rule 32 isolation).
func insertContentReportDecoy(t *testing.T, database *DB, libraryID, reporterUserID int64) int64 {
	t.Helper()

	id, err := insertRawContentReportWithReason(t, database, libraryID, reporterUserID, models.ContentReportStatusOpen, contentReportContractDecoyReason)
	if err != nil {
		t.Fatalf("inserting decoy content report: %v", err)
	}
	return id
}

// insertRawContentReport inserts a content_reports row with an explicit
// status via raw SQL, used for CHECK-constraint probes.
func insertRawContentReport(t *testing.T, database *DB, libraryID, reporterUserID int64, status string) error {
	_, err := insertRawContentReportWithReason(t, database, libraryID, reporterUserID, status, contentReportContractReasonTag+"probe")
	return err
}

// insertRawContentReportWithReason inserts a content_reports row with an
// explicit status and reason via raw SQL and returns the new id.
func insertRawContentReportWithReason(t *testing.T, database *DB, libraryID, reporterUserID int64, status, reason string) (int64, error) {
	t.Helper()

	// The exactly-one-subject CHECK needs a real book id; the contract
	// fixture seeds its own book the probes reference.
	bookID := createUserContentContractBook(t, database, contentReportContractBookTitlePrefix+"Decoy")
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO content_reports (library_id, book_id, reporter_user_id, reason, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		libraryID,
		bookID,
		reporterUserID,
		reason,
		status,
		userContentContractBookTimestampMillis,
		userContentContractBookTimestampMillis,
	).Scan(&id)
	return id, err
}

// assertContentReportColumnIsNULL pins the on-disk NULL-ness of an optional
// content_reports column via a raw probe: the Go scanner resolves SQL NULL
// and an empty string identically for TEXT, so only the raw probe
// distinguishes them. The CASE expression normalizes Postgres's boolean IS
// NULL into a portable 0/1 scan target.
func assertContentReportColumnIsNULL(t *testing.T, database *DB, reportID int64, column string) {
	t.Helper()

	switch column {
	case "book_id", "reported_user_id", "dismissed_by_user_id", "dismissal_note":
	default:
		t.Fatalf("assertContentReportColumnIsNULL: unsupported column %q", column)
	}
	query := database.Dialect().RewritePlaceholders(fmt.Sprintf(
		`SELECT CASE WHEN %s IS NULL THEN 1 ELSE 0 END
		   FROM content_reports WHERE id = ?`, column))
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; report id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, reportID).Scan(&got); err != nil {
		t.Fatalf("assertContentReportColumnIsNULL(report=%d, column=%s) returned error: %v", reportID, column, err)
	}
	if got != 1 {
		t.Fatalf("content_reports.%s for report %d is non-NULL, want NULL", column, reportID)
	}
}
