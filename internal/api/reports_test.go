package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// reportsFixture bundles the seeded environment the reports API tests work
// against: two libraries (each with a book) and real bearer sessions for a
// reader of library A, a reported member of library A, a library_admin of
// library A, a library_admin of library B, and a user with no memberships.
type reportsFixture struct {
	e        *echo.Echo
	database *db.DB
	libraryA *models.Library
	libraryB *models.Library
	bookA    int64
	bookB    int64
	reader   bookAuthzPrincipal
	reported bookAuthzPrincipal
	adminA   bookAuthzPrincipal
	adminB   bookAuthzPrincipal
	outsider bookAuthzPrincipal
}

// newReportsFixture boots a full test server so every request flows through
// the production route-authentication middleware (the coarse library-admin
// gate) AND the handler-level per-library enforcement.
func newReportsFixture(t *testing.T) *reportsFixture {
	t.Helper()

	e, database := setupTestServer(t)

	libraryA := seedBookAuthzLibrary(t, database, "Reports Library A")
	libraryB := seedBookAuthzLibrary(t, database, "Reports Library B")
	reader := seedBookAuthzPrincipal(t, database, "reports-reader@example.test")
	reported := seedBookAuthzPrincipal(t, database, "reports-reported@example.test")
	adminA := seedBookAuthzPrincipal(t, database, "reports-admin-a@example.test")
	adminB := seedBookAuthzPrincipal(t, database, "reports-admin-b@example.test")
	outsider := seedBookAuthzPrincipal(t, database, "reports-outsider@example.test")

	seedBookAuthzMembership(t, database, libraryA.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, reported.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, libraryA.ID, adminA.UserID, models.InvitationRoleLibraryAdmin)
	seedBookAuthzMembership(t, database, libraryB.ID, adminB.UserID, models.InvitationRoleLibraryAdmin)

	return &reportsFixture{
		e:        e,
		database: database,
		libraryA: libraryA,
		libraryB: libraryB,
		bookA: seedBookAuthzBook(t, database, models.Book{
			LibraryID: libraryA.ID,
			Title:     "Reports Book A",
			Source:    "manual",
		}),
		bookB: seedBookAuthzBook(t, database, models.Book{
			LibraryID: libraryB.ID,
			Title:     "Reports Book B",
			Source:    "manual",
		}),
		reader:   reader,
		reported: reported,
		adminA:   adminA,
		adminB:   adminB,
		outsider: outsider,
	}
}

// seedBookReport files a book report through the API as the given member and
// returns the new report id.
func (fx *reportsFixture) seedBookReport(t *testing.T, bookID int64, member bookAuthzPrincipal) int64 {
	t.Helper()

	rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/books/%d/report", bookID),
		fmt.Sprintf(`{"reason":"report on book %d"}`, bookID), bearer(member.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("seeding book report (book=%d): status = %d, want 201. body=%s", bookID, rec.Code, rec.Body.String())
	}
	var created contentReportResponse
	parseJSON(t, rec.Body, &created)
	return created.Data.ID
}

// reportsListRow mirrors the ContentReportViewPayload the queue returns.
type reportsListRow struct {
	ID               int64   `json:"id"`
	LibraryID        int64   `json:"libraryId"`
	BookID           *int64  `json:"bookId"`
	ReportedUserID   *int64  `json:"reportedUserId"`
	ReporterUserID   int64   `json:"reporterUserId"`
	Reason           string  `json:"reason"`
	Status           string  `json:"status"`
	BookTitle        *string `json:"bookTitle"`
	ReportedUserName *string `json:"reportedUserName"`
}

type reportsListResponse struct {
	Data []reportsListRow `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type contentReportResponse struct {
	Data struct {
		ID             int64   `json:"id"`
		LibraryID      int64   `json:"libraryId"`
		BookID         *int64  `json:"bookId"`
		ReportedUserID *int64  `json:"reportedUserId"`
		ReporterUserID int64   `json:"reporterUserId"`
		Reason         string  `json:"reason"`
		Status         string  `json:"status"`
		DismissalNote  *string `json:"dismissalNote"`
	} `json:"data"`
}

func errorResponseMessage(t *testing.T, body string) string {
	t.Helper()
	var resp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decoding error response %q: %v", body, err)
	}
	return resp.Error.Message
}

// countReportAuditEvents counts audit rows of the given event type scoped to
// one library.
func countReportAuditEvents(t *testing.T, database *db.DB, eventType string, libraryID int64) int {
	t.Helper()

	auditRepo := db.NewAuditEventRepository(database)
	_, total, err := auditRepo.List(context.Background(), db.AuditEventListFilter{
		EventType: eventType,
		LibraryID: libraryID,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("listing %s audit rows for library %d: %v", eventType, libraryID, err)
	}
	return total
}

// TestReportsRequireSession pins that the whole reports surface is
// session-authenticated: no bearer token, no create, no queue, no dismissal.
func TestReportsRequireSession(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "test.db"),
		DataDir: t.TempDir(),
	})

	library := seedBookAuthzLibrary(t, database, "Reports Auth Gate Library")
	book := seedBookAuthzBook(t, database, models.Book{LibraryID: library.ID, Title: "Reports Auth Gate Book", Source: "manual"})

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "book report", method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/report", book), body: `{"reason":"no session"}`},
		{name: "member report", method: http.MethodPost, path: "/api/library-memberships/report", body: fmt.Sprintf(`{"libraryId":%d,"userId":1,"reason":"no session"}`, library.ID)},
		{name: "list", method: http.MethodGet, path: fmt.Sprintf("/api/reports?libraryId=%d", library.ID)},
		{name: "dismiss", method: http.MethodPost, path: "/api/reports/1/dismiss", body: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated %s status = %d, want 401. body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

// TestBookReportRoundTrip covers the create surfaces end to end: an active
// member files 201 reports scoped to the book's library, both subjects join
// into the admin queue with pagination meta, validation failures echo
// client-safe messages, and the audit rows record the creates.
func TestBookReportRoundTrip(t *testing.T) {
	t.Parallel()
	fx := newReportsFixture(t)

	createRec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/books/%d/report", fx.bookA),
		`{"reason":"the summary is advertising"}`, bearer(fx.reader.Token))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("member book report status = %d, want 201. body=%s", createRec.Code, createRec.Body.String())
	}
	var created contentReportResponse
	parseJSON(t, createRec.Body, &created)
	if created.Data.LibraryID != fx.libraryA.ID || created.Data.BookID == nil || *created.Data.BookID != fx.bookA {
		t.Fatalf("created report = %+v, want the book's library scope", created.Data)
	}
	if created.Data.ReporterUserID != fx.reader.UserID || created.Data.Status != models.ContentReportStatusOpen {
		t.Fatalf("created report = %+v, want the member's open report", created.Data)
	}

	// A member report created through the member route lands in the same queue.
	memberRec := doRequestWithHeaders(t, fx.e, http.MethodPost, "/api/library-memberships/report",
		fmt.Sprintf(`{"libraryId":%d,"userId":%d,"reason":"spam in reviews"}`, fx.libraryA.ID, fx.reported.UserID), bearer(fx.reader.Token))
	if memberRec.Code != http.StatusCreated {
		t.Fatalf("member report status = %d, want 201. body=%s", memberRec.Code, memberRec.Body.String())
	}
	var memberReport contentReportResponse
	parseJSON(t, memberRec.Body, &memberReport)
	if memberReport.Data.BookID != nil || memberReport.Data.ReportedUserID == nil || *memberReport.Data.ReportedUserID != fx.reported.UserID {
		t.Fatalf("member report = %+v, want the reported member scope", memberReport.Data)
	}

	// The instance admin (the default bearer) reads the queue through the
	// admin-scope gate; rows join their subjects' display fields.
	listRec := doRequestWithHeaders(t, fx.e, http.MethodGet, fmt.Sprintf("/api/reports?libraryId=%d", fx.libraryA.ID), "", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("instance admin list status = %d, want 200. body=%s", listRec.Code, listRec.Body.String())
	}
	var list reportsListResponse
	parseJSON(t, listRec.Body, &list)
	if list.Meta.Total != 2 || len(list.Data) != 2 {
		t.Fatalf("queue = %d rows total %d, want 2/2", len(list.Data), list.Meta.Total)
	}
	if list.Data[0].ID <= list.Data[1].ID {
		t.Fatalf("queue order = %d then %d, want newest first", list.Data[0].ID, list.Data[1].ID)
	}
	if list.Data[1].BookTitle == nil || *list.Data[1].BookTitle != "Reports Book A" || list.Data[1].ReportedUserName != nil {
		t.Fatalf("book report row enrichment = %v/%v, want joined title + nil user", list.Data[1].BookTitle, list.Data[1].ReportedUserName)
	}
	if list.Data[0].ReportedUserName == nil || *list.Data[0].ReportedUserName == "" || list.Data[0].BookTitle != nil {
		t.Fatalf("member report row enrichment = %v/%v, want joined user name + nil title", list.Data[0].BookTitle, list.Data[0].ReportedUserName)
	}

	// Pagination meta correctness.
	pageRec := doRequestWithHeaders(t, fx.e, http.MethodGet,
		fmt.Sprintf("/api/reports?libraryId=%d&limit=1&offset=1", fx.libraryA.ID), "", nil)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("queue page status = %d, want 200. body=%s", pageRec.Code, pageRec.Body.String())
	}
	var page reportsListResponse
	parseJSON(t, pageRec.Body, &page)
	if page.Meta.Total != 2 || page.Meta.Limit != 1 || page.Meta.Offset != 1 || len(page.Data) != 1 {
		t.Fatalf("queue page meta = %+v rows %d, want total 2 limit 1 offset 1 with one row", page.Meta, len(page.Data))
	}
	if page.Data[0].ID != list.Data[1].ID {
		t.Fatalf("page row = %d, want the second queued row %d", page.Data[0].ID, list.Data[1].ID)
	}

	// Validation failures echo client-safe messages without internals.
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "empty reason", body: `{"reason":""}`},
		{name: "2001 character reason", body: fmt.Sprintf(`{"reason":%q}`, strings.Repeat("x", 2001))},
		{name: "malformed json", body: `{`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/books/%d/report", fx.bookA), tc.body, bearer(fx.reader.Token))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400. body=%s", tc.name, rec.Code, rec.Body.String())
			}
			message := errorResponseMessage(t, rec.Body.String())
			if message == "" {
				t.Fatalf("%s returned an empty error message", tc.name)
			}
			lower := strings.ToLower(message)
			for _, leak := range []string{"constraint", "sql", "content_reports", "sqlite"} {
				if strings.Contains(lower, leak) {
					t.Fatalf("%s error message leaks internals: %q", tc.name, message)
				}
			}
		})
	}

	// Parent-scoped: a missing book is a 404 even for the instance admin.
	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, "/api/books/999999/report", `{"reason":"missing book"}`, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing book report status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// A user with no membership in the book's library is 403.
	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/books/%d/report", fx.bookA),
		`{"reason":"not a member"}`, bearer(fx.outsider.Token)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-member book report status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	if got := countReportAuditEvents(t, fx.database, models.AuditEventContentReportCreated, fx.libraryA.ID); got != 2 {
		t.Fatalf("content_report_created audit rows for library A = %d, want 2 (one per create)", got)
	}
}

// TestMemberReportScopes covers POST /api/library-memberships/report scope
// errors: missing library and non-member targets are existence-hidden 404s,
// a non-member caller is 403, and malformed ids answer 400.
func TestMemberReportScopes(t *testing.T) {
	t.Parallel()
	fx := newReportsFixture(t)

	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, "/api/library-memberships/report",
		fmt.Sprintf(`{"libraryId":%d,"userId":%d,"reason":"ok"}`, fx.libraryA.ID, fx.reported.UserID), bearer(fx.reader.Token)); rec.Code != http.StatusCreated {
		t.Fatalf("member report status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	for _, tc := range []struct {
		name   string
		token  string
		body   string
		status int
	}{
		{
			name:   "missing library",
			token:  fx.reader.Token,
			body:   fmt.Sprintf(`{"libraryId":999999,"userId":%d,"reason":"ok"}`, fx.reported.UserID),
			status: http.StatusNotFound,
		},
		{
			name:   "target without active membership",
			token:  fx.reader.Token,
			body:   fmt.Sprintf(`{"libraryId":%d,"userId":%d,"reason":"ok"}`, fx.libraryA.ID, fx.adminB.UserID),
			status: http.StatusNotFound,
		},
		{
			name:   "caller is not a member",
			token:  fx.outsider.Token,
			body:   fmt.Sprintf(`{"libraryId":%d,"userId":%d,"reason":"ok"}`, fx.libraryA.ID, fx.reported.UserID),
			status: http.StatusForbidden,
		},
		{
			name:   "library admin of another library is not a member of A",
			token:  fx.adminB.Token,
			body:   fmt.Sprintf(`{"libraryId":%d,"userId":%d,"reason":"ok"}`, fx.libraryA.ID, fx.reported.UserID),
			status: http.StatusForbidden,
		},
		{
			name:   "libraryId zero",
			token:  fx.reader.Token,
			body:   fmt.Sprintf(`{"libraryId":0,"userId":%d,"reason":"ok"}`, fx.reported.UserID),
			status: http.StatusBadRequest,
		},
		{
			name:   "userId zero",
			token:  fx.reader.Token,
			body:   fmt.Sprintf(`{"libraryId":%d,"userId":0,"reason":"ok"}`, fx.libraryA.ID),
			status: http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, fx.e, http.MethodPost, "/api/library-memberships/report", tc.body, bearer(tc.token))
			if rec.Code != tc.status {
				t.Fatalf("%s status = %d, want %d. body=%s", tc.name, rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}

// TestReportsHandler_LibraryAdminPerLibraryEnforcement proves the dual-layer
// library-admin gate end to end through the real middleware: a library_admin
// of library A reads and dismisses exactly A's queue, is 403 on B's queue,
// gets an existence-hiding 404 for B's reports (which survive), and a plain
// reader of A is 403 on the queue.
func TestReportsHandler_LibraryAdminPerLibraryEnforcement(t *testing.T) {
	t.Parallel()
	fx := newReportsFixture(t)

	reportA := fx.seedBookReport(t, fx.bookA, fx.reader)
	reportB := fx.seedBookReport(t, fx.bookB, fx.adminB)

	// LIST: library admin of A reads A's queue only.
	listA := doRequestWithHeaders(t, fx.e, http.MethodGet, fmt.Sprintf("/api/reports?libraryId=%d", fx.libraryA.ID), "", bearer(fx.adminA.Token))
	if listA.Code != http.StatusOK {
		t.Fatalf("library admin A list status = %d, want 200. body=%s", listA.Code, listA.Body.String())
	}
	var queueA reportsListResponse
	parseJSON(t, listA.Body, &queueA)
	if queueA.Meta.Total != 1 || len(queueA.Data) != 1 || queueA.Data[0].ID != reportA {
		t.Fatalf("library admin A queue = %+v (total %d), want exactly report %d", queueA.Data, queueA.Meta.Total, reportA)
	}
	for _, row := range queueA.Data {
		if row.LibraryID != fx.libraryA.ID {
			t.Fatalf("library admin A queue leaked a row from library %d", row.LibraryID)
		}
	}
	if rec := doRequestWithHeaders(t, fx.e, http.MethodGet, fmt.Sprintf("/api/reports?libraryId=%d", fx.libraryB.ID), "", bearer(fx.adminA.Token)); rec.Code != http.StatusForbidden {
		t.Fatalf("library admin A list of B status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	if rec := doRequestWithHeaders(t, fx.e, http.MethodGet, fmt.Sprintf("/api/reports?libraryId=%d", fx.libraryA.ID), "", bearer(fx.reader.Token)); rec.Code != http.StatusForbidden {
		t.Fatalf("reader list status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	if rec := doRequestWithHeaders(t, fx.e, http.MethodGet, "/api/reports", "", bearer(fx.adminA.Token)); rec.Code != http.StatusBadRequest {
		t.Fatalf("list without libraryId status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}

	// DISMISS: B's report is existence-hidden (404) for A's admin and
	// survives; A's own report dismisses with a 200 and the note.
	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/reports/%d/dismiss", reportB), `{"note":"not mine"}`, bearer(fx.adminA.Token)); rec.Code != http.StatusNotFound {
		t.Fatalf("library admin A dismiss of B's report status = %d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}
	dismissRec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/reports/%d/dismiss", reportA), `{"note":"handled"}`, bearer(fx.adminA.Token))
	if dismissRec.Code != http.StatusOK {
		t.Fatalf("library admin A dismiss status = %d, want 200. body=%s", dismissRec.Code, dismissRec.Body.String())
	}
	var dismissed contentReportResponse
	parseJSON(t, dismissRec.Body, &dismissed)
	if dismissed.Data.ID != reportA || dismissed.Data.Status != models.ContentReportStatusDismissed {
		t.Fatalf("dismissed report = %+v, want the closed row for report %d", dismissed.Data, reportA)
	}
	if dismissed.Data.DismissalNote == nil || *dismissed.Data.DismissalNote != "handled" {
		t.Fatalf("dismissal note = %v, want the stored note", dismissed.Data.DismissalNote)
	}

	// B's report still exists for B's own admin.
	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/reports/%d/dismiss", reportB), "", bearer(fx.adminB.Token)); rec.Code != http.StatusOK {
		t.Fatalf("library admin B dismiss of own report status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	// The dismissed report left A's queue.
	listA = doRequestWithHeaders(t, fx.e, http.MethodGet, fmt.Sprintf("/api/reports?libraryId=%d", fx.libraryA.ID), "", bearer(fx.adminA.Token))
	parseJSON(t, listA.Body, &queueA)
	if queueA.Meta.Total != 0 || len(queueA.Data) != 0 {
		t.Fatalf("queue after dismiss = %d rows (total %d), want empty", len(queueA.Data), queueA.Meta.Total)
	}

	// Audit rows record the dismissal scoped to the report's library.
	auditRepo := db.NewAuditEventRepository(fx.database)
	events, total, err := auditRepo.List(context.Background(), db.AuditEventListFilter{
		EventType: models.AuditEventContentReportDismissed,
		LibraryID: fx.libraryA.ID,
		Limit:     10,
	})
	if err != nil || total < 1 {
		t.Fatalf("dismissal audit rows = %d, err %v; want at least one for library A", total, err)
	}
	found := false
	for _, event := range events {
		if event.TargetType == models.AuditTargetContentReport && event.TargetID == fmt.Sprintf("%d", reportA) {
			found = true
		}
	}
	if !found {
		t.Fatalf("dismissal audit row for report %d missing from %+v", reportA, events)
	}
}

// TestReportsQueueAdminScopes pins the instance-admin path of the queue and
// dismissal, the missing-report 404, the libraryId query validation, and the
// oversized-note validation.
func TestReportsQueueAdminScopes(t *testing.T) {
	t.Parallel()
	fx := newReportsFixture(t)

	// The instance admin (default bearer) lists and dismisses anywhere.
	reportID := fx.seedBookReport(t, fx.bookA, fx.reader)
	dismissRec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/reports/%d/dismiss", reportID), "", nil)
	if dismissRec.Code != http.StatusOK {
		t.Fatalf("instance admin dismiss status = %d, want 200. body=%s", dismissRec.Code, dismissRec.Body.String())
	}
	var dismissed contentReportResponse
	parseJSON(t, dismissRec.Body, &dismissed)
	if dismissed.Data.Status != models.ContentReportStatusDismissed || dismissed.Data.DismissalNote != nil {
		t.Fatalf("dismissed report = %+v, want dismissed status + NULL note", dismissed.Data)
	}

	// A missing report answers 404 for the instance admin too.
	if rec := doRequestWithHeaders(t, fx.e, http.MethodPost, "/api/reports/999999/dismiss", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing report dismiss status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// Invalid libraryId query values answer 400, not an empty queue.
	for _, raw := range []string{"", "abc", "0", "-2"} {
		path := "/api/reports"
		if raw != "" {
			path += "?libraryId=" + raw
		}
		if rec := doRequestWithHeaders(t, fx.e, http.MethodGet, path, "", nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("list with libraryId %q status = %d, want 400. body=%s", raw, rec.Code, rec.Body.String())
		}
	}

	// A malformed dismissal note answers 400.
	nextID := fx.seedBookReport(t, fx.bookA, fx.reader)
	rec := doRequestWithHeaders(t, fx.e, http.MethodPost, fmt.Sprintf("/api/reports/%d/dismiss", nextID),
		fmt.Sprintf(`{"note":%q}`, strings.Repeat("n", 2001)), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized note dismiss status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
}
