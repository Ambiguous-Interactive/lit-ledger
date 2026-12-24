package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// reportServiceFixture bundles the seeded catalog rows one report-service
// test works against: two libraries, a book in the main library, and three
// users (a reader member, a reported member, and a library admin).
type reportServiceFixture struct {
	database      *db.DB
	svc           *ReportService
	library       *models.Library
	otherLibrary  *models.Library
	book          *models.Book
	readerID      int64
	reportedID    int64
	adminID       int64
	readerToken   *AuthPrincipal
	adminToken    *AuthPrincipal
	otherAdminTok *AuthPrincipal
	instanceAdmin *AuthPrincipal
	outsider      *AuthPrincipal
}

// newReportServiceFixture seeds a private SQLite fixture with:
//   - library: holds book; reader has an active reader role, reported has an
//     active contributor role, admin holds library_admin
//   - otherLibrary: otherAdminTok holds library_admin; nobody else
//   - outsider: no memberships anywhere
//   - instanceAdmin: InstanceAdmin=true, no memberships
func newReportServiceFixture(t *testing.T) *reportServiceFixture {
	t.Helper()

	ctx := context.Background()
	database := OpenSQLiteTestFixture(t, "report-service.db")

	userRepo := db.NewUserRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	bookRepo := db.NewBookRepository(database)

	newUser := func(displayName string) int64 {
		user := &models.User{DisplayName: displayName, Status: models.UserStatusActive}
		if _, err := userRepo.Create(ctx, user); err != nil {
			t.Fatalf("creating user %q: %v", displayName, err)
		}
		return user.ID
	}
	readerID := newUser("Report Reader")
	reportedID := newUser("Report Reported")
	adminID := newUser("Report Admin")
	otherAdminID := newUser("Report Other Admin")
	instanceAdminID := newUser("Report Instance Admin")
	outsiderID := newUser("Report Outsider")

	library := &models.Library{Name: "Report Service Library"}
	if _, err := libraryRepo.Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	otherLibrary := &models.Library{Name: "Report Service Other Library"}
	if _, err := libraryRepo.Create(ctx, otherLibrary); err != nil {
		t.Fatalf("creating other library: %v", err)
	}

	for _, m := range []models.LibraryMembership{
		{LibraryID: library.ID, UserID: readerID, Role: models.InvitationRoleReader},
		{LibraryID: library.ID, UserID: reportedID, Role: models.InvitationRoleContributor},
		{LibraryID: library.ID, UserID: adminID, Role: models.InvitationRoleLibraryAdmin},
		{LibraryID: otherLibrary.ID, UserID: otherAdminID, Role: models.InvitationRoleLibraryAdmin},
	} {
		m := m
		if err := membershipRepo.Upsert(ctx, &m); err != nil {
			t.Fatalf("upserting membership (library=%d user=%d role=%s): %v", m.LibraryID, m.UserID, m.Role, err)
		}
	}

	book := &models.Book{LibraryID: library.ID, Title: "Report Service Book", Source: "manual"}
	if _, err := bookRepo.Create(ctx, book); err != nil {
		t.Fatalf("creating book: %v", err)
	}

	principalFor := func(userID int64, adminLibraries ...int64) *AuthPrincipal {
		roles := make(map[int64]string, len(adminLibraries))
		for _, id := range adminLibraries {
			roles[id] = models.InvitationRoleLibraryAdmin
		}
		return &AuthPrincipal{
			User:         UserView{ID: userID, Status: models.UserStatusActive},
			LibraryRoles: roles,
		}
	}
	// The reader token carries the SAME role map the bearer-auth middleware
	// would load from memberships, so principal.IsLibraryAdminOf decisions in
	// the service match production principal construction.
	readerRoles := map[int64]string{library.ID: models.InvitationRoleReader}
	otherAdminRoles := map[int64]string{otherLibrary.ID: models.InvitationRoleLibraryAdmin}

	return &reportServiceFixture{
		database: database,
		svc: NewReportService(
			db.NewContentReportRepository(database),
			bookRepo,
			libraryRepo,
			membershipRepo,
		),
		library:       library,
		otherLibrary:  otherLibrary,
		book:          book,
		readerID:      readerID,
		reportedID:    reportedID,
		adminID:       adminID,
		readerToken:   &AuthPrincipal{User: UserView{ID: readerID, Status: models.UserStatusActive}, LibraryRoles: readerRoles},
		adminToken:    principalFor(adminID, library.ID),
		otherAdminTok: &AuthPrincipal{User: UserView{ID: otherAdminID, Status: models.UserStatusActive}, LibraryRoles: otherAdminRoles},
		instanceAdmin: &AuthPrincipal{User: UserView{ID: instanceAdminID, Status: models.UserStatusActive}, InstanceAdmin: true},
		outsider:      &AuthPrincipal{User: UserView{ID: outsiderID, Status: models.UserStatusActive}},
	}
}

// TestReportServiceCreateBookReport covers the parent-scoped book report:
// any active member may file one, the report lands in the book's library
// with status open, and the validation/parent/authorization failures answer
// the documented sentinels.
func TestReportServiceCreateBookReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newReportServiceFixture(t)

	report, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.readerToken, fx.book.ID, "wrong cover art")
	if err != nil {
		t.Fatalf("CreateBookReportForPrincipal(reader) returned error: %v", err)
	}
	if report.LibraryID != fx.library.ID || report.BookID == nil || *report.BookID != fx.book.ID {
		t.Fatalf("book report scope = %+v, want the book's library", report)
	}
	if report.ReporterUserID != fx.readerID || report.ReportedUserID != nil || report.Status != models.ContentReportStatusOpen {
		t.Fatalf("book report = %+v, want reader-reported open book report", report)
	}

	// An instance admin may file into any library without a membership row.
	adminReport, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.instanceAdmin, fx.book.ID, "instance admin report")
	if err != nil {
		t.Fatalf("CreateBookReportForPrincipal(instance admin) returned error: %v", err)
	}
	if adminReport.ReporterUserID != fx.instanceAdmin.User.ID {
		t.Fatalf("instance-admin report actor = %d, want %d", adminReport.ReporterUserID, fx.instanceAdmin.User.ID)
	}

	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			reason string
		}{
			{name: "empty reason", reason: ""},
			{name: "2001 characters", reason: strings.Repeat("x", 2001)},
			{name: "embedded NUL", reason: "hidden\x00nul"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.readerToken, fx.book.ID, tc.reason)
				var valErr *ValidationError
				if !errors.As(err, &valErr) {
					t.Fatalf("reason %q error = %v, want ValidationError", tc.reason, err)
				}
				if valErr.Field != "reason" {
					t.Fatalf("validation field = %q, want reason", valErr.Field)
				}
			})
		}
	})

	t.Run("parents and authorization", func(t *testing.T) {
		t.Parallel()
		if _, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.readerToken, 9_999_999, "missing book"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("missing book error = %v, want ErrNotFound", err)
		}
		if _, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.outsider, fx.book.ID, "not a member"); !errors.Is(err, ErrForbidden) {
			t.Fatalf("non-member error = %v, want ErrForbidden", err)
		}
		if _, err := fx.svc.CreateBookReportForPrincipal(ctx, nil, fx.book.ID, "no principal"); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("nil principal error = %v, want ErrUnauthenticated", err)
		}
	})
}

// TestReportServiceCreateMemberReport covers the member report: the library
// and the target's active membership are existence-hidden (404), the caller
// must be an active member (403), and ids validate before any lookup.
func TestReportServiceCreateMemberReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newReportServiceFixture(t)

	report, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.readerToken, fx.library.ID, fx.reportedID, "harassing messages")
	if err != nil {
		t.Fatalf("CreateMemberReportForPrincipal(reader) returned error: %v", err)
	}
	if report.LibraryID != fx.library.ID || report.BookID != nil || report.ReportedUserID == nil || *report.ReportedUserID != fx.reportedID {
		t.Fatalf("member report = %+v, want the library + reported user scope", report)
	}
	if report.ReporterUserID != fx.readerID || report.Status != models.ContentReportStatusOpen {
		t.Fatalf("member report = %+v, want reader-reported open row", report)
	}

	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name      string
			libraryID int64
			userID    int64
			reason    string
			wantField string
		}{
			{name: "library zero", libraryID: 0, userID: fx.reportedID, reason: "ok", wantField: "libraryId"},
			{name: "library negative", libraryID: -3, userID: fx.reportedID, reason: "ok", wantField: "libraryId"},
			{name: "user zero", libraryID: fx.library.ID, userID: 0, reason: "ok", wantField: "userId"},
			{name: "empty reason", libraryID: fx.library.ID, userID: fx.reportedID, reason: "", wantField: "reason"},
			{name: "2001 character reason", libraryID: fx.library.ID, userID: fx.reportedID, reason: strings.Repeat("y", 2001), wantField: "reason"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.readerToken, tc.libraryID, tc.userID, tc.reason)
				var valErr *ValidationError
				if !errors.As(err, &valErr) {
					t.Fatalf("error = %v, want ValidationError", err)
				}
				if valErr.Field != tc.wantField {
					t.Fatalf("validation field = %q, want %q", valErr.Field, tc.wantField)
				}
			})
		}
	})

	t.Run("parents and authorization", func(t *testing.T) {
		t.Parallel()
		if _, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.readerToken, 9_999_999, fx.reportedID, "missing library"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("missing library error = %v, want ErrNotFound", err)
		}
		// A target user without an active membership is existence-hidden.
		if _, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.readerToken, fx.library.ID, fx.otherAdminTok.User.ID, "not a member here"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("non-member target error = %v, want ErrNotFound", err)
		}
		// A non-member caller is forbidden even when the target is real.
		if _, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.outsider, fx.library.ID, fx.reportedID, "not a member"); !errors.Is(err, ErrForbidden) {
			t.Fatalf("non-member caller error = %v, want ErrForbidden", err)
		}
		if _, err := fx.svc.CreateMemberReportForPrincipal(ctx, nil, fx.library.ID, fx.reportedID, "no principal"); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("nil principal error = %v, want ErrUnauthenticated", err)
		}
	})
}

// TestReportServiceListReportsForLibrary covers the admin-scoped queue:
// library admins and instance admins read the open queue with a correct
// total, readers and other principals are 403, and the libraryId scope
// validates before any lookup.
func TestReportServiceListReportsForLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newReportServiceFixture(t)

	for _, reason := range []string{"first report", "second report"} {
		if _, err := fx.svc.CreateBookReportForPrincipal(ctx, fx.readerToken, fx.book.ID, reason); err != nil {
			t.Fatalf("seeding report %q: %v", reason, err)
		}
	}

	reports, total, err := fx.svc.ListReportsForLibrary(ctx, fx.adminToken, fx.library.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListReportsForLibrary(library admin) returned error: %v", err)
	}
	if total != 2 || len(reports) != 2 {
		t.Fatalf("queue = %d rows total %d, want 2/2", len(reports), total)
	}
	if reports[0].ID <= reports[1].ID {
		t.Fatalf("queue order = %d then %d, want newest first", reports[0].ID, reports[1].ID)
	}
	if reports[1].BookTitle == nil || *reports[1].BookTitle != fx.book.Title {
		t.Fatalf("book title enrichment = %v, want %q", reports[1].BookTitle, fx.book.Title)
	}

	if _, _, err := fx.svc.ListReportsForLibrary(ctx, fx.instanceAdmin, fx.library.ID, 10, 0); err != nil {
		t.Fatalf("ListReportsForLibrary(instance admin) returned error: %v", err)
	}

	t.Run("forbidden", func(t *testing.T) {
		t.Parallel()
		// A reader of the same library is not an admin of it.
		if _, _, err := fx.svc.ListReportsForLibrary(ctx, fx.readerToken, fx.library.ID, 10, 0); !errors.Is(err, ErrForbidden) {
			t.Fatalf("reader list error = %v, want ErrForbidden", err)
		}
		// A library admin of a DIFFERENT library is 403 too.
		if _, _, err := fx.svc.ListReportsForLibrary(ctx, fx.otherAdminTok, fx.library.ID, 10, 0); !errors.Is(err, ErrForbidden) {
			t.Fatalf("cross-library admin list error = %v, want ErrForbidden", err)
		}
		if _, _, err := fx.svc.ListReportsForLibrary(ctx, nil, fx.library.ID, 10, 0); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("nil principal error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("validation", func(t *testing.T) {
		t.Parallel()
		for _, libraryID := range []int64{0, -1} {
			_, _, err := fx.svc.ListReportsForLibrary(ctx, fx.adminToken, libraryID, 10, 0)
			var valErr *ValidationError
			if !errors.As(err, &valErr) || valErr.Field != "libraryId" {
				t.Fatalf("libraryId %d error = %v, want libraryId ValidationError", libraryID, err)
			}
		}
	})
}

// TestReportServiceDismissReport covers the dismissal flow: the owning
// library's admin closes the report (only dismissal fields change), a
// foreign library admin and any reader get an existence-hiding 404, and the
// optional note validates.
func TestReportServiceDismissReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newReportServiceFixture(t)

	report, err := fx.svc.CreateMemberReportForPrincipal(ctx, fx.readerToken, fx.library.ID, fx.reportedID, "please review")
	if err != nil {
		t.Fatalf("seeding report: %v", err)
	}

	dismissed, transitioned, err := fx.svc.DismissReportForPrincipal(ctx, fx.adminToken, report.ID, "handled with the member")
	if err != nil {
		t.Fatalf("DismissReportForPrincipal(library admin) returned error: %v", err)
	}
	if !transitioned {
		t.Fatal("library-admin dismissal reported transitioned=false, want a real transition")
	}
	if dismissed.ID != report.ID || dismissed.Status != models.ContentReportStatusDismissed {
		t.Fatalf("dismissed report = %+v, want the closed row", dismissed)
	}
	if dismissed.DismissedByUserID == nil || *dismissed.DismissedByUserID != fx.adminID || dismissed.DismissalNote == nil || *dismissed.DismissalNote != "handled with the member" {
		t.Fatalf("dismissal fields = %+v/%+v, want the admin + note", dismissed.DismissedByUserID, dismissed.DismissalNote)
	}
	if dismissed.ReporterUserID != report.ReporterUserID || dismissed.Reason != report.Reason || dismissed.CreatedAt != report.CreatedAt {
		t.Fatalf("dismiss rewrote create-time fields: %+v vs %+v", dismissed, report)
	}

	// The dismissed report leaves the open queue.
	_, total, err := fx.svc.ListReportsForLibrary(ctx, fx.adminToken, fx.library.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListReportsForLibrary(after dismiss) returned error: %v", err)
	}
	if total != 0 {
		t.Fatalf("open total after dismiss = %d, want 0", total)
	}

	t.Run("existence hiding", func(t *testing.T) {
		t.Parallel()
		if _, _, err := fx.svc.DismissReportForPrincipal(ctx, fx.adminToken, 9_999_999, ""); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("missing report error = %v, want ErrNotFound", err)
		}
		// A library admin of another library cannot see (or close) the report.
		if _, _, err := fx.svc.DismissReportForPrincipal(ctx, fx.otherAdminTok, report.ID, ""); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("cross-library admin dismiss error = %v, want ErrNotFound", err)
		}
		// A reader of the same library is not an admin of it.
		if _, _, err := fx.svc.DismissReportForPrincipal(ctx, fx.readerToken, report.ID, ""); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("reader dismiss error = %v, want ErrNotFound", err)
		}
		if _, _, err := fx.svc.DismissReportForPrincipal(ctx, nil, report.ID, ""); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("nil principal error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("note validation", func(t *testing.T) {
		t.Parallel()
		for _, note := range []string{strings.Repeat("n", 2001), "bad\x00note"} {
			_, _, err := fx.svc.DismissReportForPrincipal(ctx, fx.adminToken, report.ID, note)
			var valErr *ValidationError
			if !errors.As(err, &valErr) || valErr.Field != "note" {
				t.Fatalf("note %q error = %v, want note ValidationError", note, err)
			}
		}
		// An empty note is allowed (stored as NULL by the repository).
		if _, _, err := fx.svc.DismissReportForPrincipal(ctx, fx.adminToken, report.ID, ""); err != nil {
			t.Fatalf("DismissReportForPrincipal(empty note) returned error: %v", err)
		}
	})
}

// TestReportServiceNilMembershipWiringFailsClosed pins the rule-57
// fail-closed contract: a ReportService whose optional membership wiring is
// nil must answer ErrForbidden BEFORE any repository or parent lookup for
// membership-gated operations, even for a well-formed member principal.
func TestReportServiceNilMembershipWiringFailsClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newReportServiceFixture(t)

	unwired := NewReportService(
		db.NewContentReportRepository(fx.database),
		db.NewBookRepository(fx.database),
		db.NewLibraryRepository(fx.database),
		nil,
	)

	if _, err := unwired.CreateBookReportForPrincipal(ctx, fx.outsider, 9_999_999, "missing book, unwired"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unwired book report error = %v, want ErrForbidden before the parent lookup", err)
	}
	if _, err := unwired.CreateMemberReportForPrincipal(ctx, fx.outsider, fx.library.ID, fx.reportedID, "unwired"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unwired member report error = %v, want ErrForbidden", err)
	}

	// An instance admin does not need membership wiring for the book
	// report path (it never reads the reporter's membership).
	if _, err := unwired.CreateBookReportForPrincipal(ctx, fx.instanceAdmin, fx.book.ID, "instance admin, unwired"); err != nil {
		t.Fatalf("unwired instance-admin report returned error: %v", err)
	}

	// But the member report path reads the TARGET's membership through the
	// optional wiring, so even an instance admin fails closed instead of
	// dereferencing the nil repository (finding: service:184).
	if _, err := unwired.CreateMemberReportForPrincipal(ctx, fx.instanceAdmin, fx.library.ID, fx.reportedID, "instance admin, unwired"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unwired instance-admin member report error = %v, want ErrForbidden before the target lookup", err)
	}
}
