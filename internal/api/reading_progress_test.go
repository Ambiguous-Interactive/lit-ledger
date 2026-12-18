package api_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// TestReadingProgressRequiresSession pins that the progress surface is
// session-authenticated: no bearer session, no read and no write. The plain
// test setup injects the default admin bearer into every request, so this
// test runs against a server without that helper.
func TestReadingProgressRequiresSession(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "test.db"),
		DataDir: t.TempDir(),
	})

	library := seedBookAuthzLibrary(t, database, "Progress Auth Gate")
	book := seedBookAuthzBook(t, database, models.Book{LibraryID: library.ID, Title: "Progress Auth Book", Source: "manual"})

	path := fmt.Sprintf("/api/books/%d/progress", book)
	for _, tc := range []struct {
		name   string
		method string
		body   string
	}{
		{name: "get", method: http.MethodGet},
		{name: "put", method: http.MethodPut, body: `{"percentage":0.5}`},
		{name: "delete", method: http.MethodDelete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, path, tc.body, nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated %s progress status = %d, want 401. body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

// TestReadingProgressRoundTrip covers the client-neutral progress contract:
// percentage is required and bounded, optional asset/locator/device fields
// round-trip, writes are last-write-wins with a bumped last-read time, the
// first write records the work-level "reading" status without ever
// overwriting an existing one, DELETE clears, and missing rows answer 404.
func TestReadingProgressRoundTrip(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	library := seedBookAuthzLibrary(t, database, "Progress Round Trip")
	alice := seedBookAuthzPrincipal(t, database, "progress-roundtrip-alice@example.test")
	seedBookAuthzMembership(t, database, library.ID, alice.UserID, models.InvitationRoleReader)
	bookA := seedBookAuthzBook(t, database, models.Book{LibraryID: library.ID, Title: "Progress Round Trip A", Source: "manual"})
	bookB := seedBookAuthzBook(t, database, models.Book{LibraryID: library.ID, Title: "Progress Round Trip B", Source: "manual"})
	pathA := fmt.Sprintf("/api/books/%d/progress", bookA)
	pathB := fmt.Sprintf("/api/books/%d/progress", bookB)

	// Independent validation cases, each answering 400 on its own.
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "missing percentage", body: `{"device":"phone"}`},
		{name: "percentage above one", body: `{"percentage":1.5}`},
		{name: "negative percentage", body: `{"percentage":-0.1}`},
		{name: "short asset id", body: `{"percentage":0.5,"assetId":"short"}`},
		{name: "35-character asset id", body: `{"percentage":0.5,"assetId":"0123456789abcdef0123456789abcdef012"}`},
		{name: "oversized ascii locator", body: fmt.Sprintf(`{"percentage":0.5,"locator":"%s"}`, strings.Repeat("x", 4097))},
		{
			// 4,097 Japanese characters are 12,291 bytes and 4,097
			// characters: the service counts characters like the database
			// CHECK does, so this is above the locator bound in both.
			name: "locator above the character bound",
			body: fmt.Sprintf(`{"percentage":0.5,"locator":"%s"}`, strings.Repeat("あ", 4097)),
		},
		{
			// An embedded NUL would make Postgres reject the TEXT write with
			// a database error (500); validation refuses it as a 400.
			name: "locator with an embedded NUL",
			body: `{"percentage":0.5,"locator":"x\u0000y"}`,
		},
		{
			name: "device with an embedded NUL",
			body: `{"percentage":0.5,"device":"desk\u0000top"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, http.MethodPut, pathA, tc.body, bearer(alice.Token))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("PUT progress with %s status = %d, want 400. body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// A multibyte locator within the character bound is valid: 2,000
	// Japanese characters are 6,000 bytes but only 2,000 characters.
	multibyteBody := fmt.Sprintf(`{"percentage":0.5,"locator":"%s"}`, strings.Repeat("あ", 2000))
	rec := doRequestWithHeaders(t, e, http.MethodPut, pathA, multibyteBody, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT progress with 2000-character multibyte locator status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	// Nothing recorded yet: GET and DELETE answer 404.
	for _, tc := range []struct {
		name   string
		method string
	}{
		{name: "get", method: http.MethodGet},
		{name: "delete", method: http.MethodDelete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, pathB, "", bearer(alice.Token))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s progress before any write status = %d, want 404. body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// First write with the full client-neutral payload.
	putBody := `{"percentage":0.42,"assetId":"0123456789abcdef0123456789abcdef0123","locator":"/body/Chapter[1]","device":"phone","deviceId":"device-7"}`
	rec = doRequestWithHeaders(t, e, http.MethodPut, pathA, putBody, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT progress status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var stored struct {
		Data models.ReadingProgress `json:"data"`
	}
	parseJSON(t, rec.Body, &stored)
	if stored.Data.Percentage != 0.42 {
		t.Fatalf("stored percentage = %v, want 0.42", stored.Data.Percentage)
	}
	if stored.Data.AssetID == nil || *stored.Data.AssetID != "0123456789abcdef0123456789abcdef0123" {
		t.Fatalf("stored assetId = %v, want the 36-char asset id", stored.Data.AssetID)
	}
	if stored.Data.Locator == nil || *stored.Data.Locator != "/body/Chapter[1]" {
		t.Fatalf("stored locator = %v, want /body/Chapter[1]", stored.Data.Locator)
	}
	if stored.Data.Device != "phone" || stored.Data.DeviceID != "device-7" {
		t.Fatalf("stored device = %q/%q, want phone/device-7", stored.Data.Device, stored.Data.DeviceID)
	}
	firstUpdatedAt := stored.Data.UpdatedAt

	// The first progress write records the work-level "reading" status.
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/reading-status", bookA), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET reading status after first progress write status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var statusStored struct {
		Data models.ReadingStatus `json:"data"`
	}
	parseJSON(t, rec.Body, &statusStored)
	if statusStored.Data.Status != "reading" {
		t.Fatalf("reading status after first progress write = %q, want reading", statusStored.Data.Status)
	}

	// GET round-trips the stored progress.
	rec = doRequestWithHeaders(t, e, http.MethodGet, pathA, "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET progress status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Data models.ReadingProgress `json:"data"`
	}
	parseJSON(t, rec.Body, &got)
	if got.Data.Percentage != 0.42 || got.Data.Device != "phone" || got.Data.DeviceID != "device-7" {
		t.Fatalf("GET progress round-trip mismatch: %+v", got.Data)
	}
	if got.Data.UpdatedAt.Time.UnixMilli() != firstUpdatedAt.Time.UnixMilli() {
		t.Fatalf("GET progress updatedAt = %v, want the stored %v", got.Data.UpdatedAt, firstUpdatedAt)
	}

	// Second write is last-write-wins; omitted fields clear and device
	// defaults to "unknown".
	rec = doRequestWithHeaders(t, e, http.MethodPut, pathA, `{"percentage":0.9}`, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("second PUT progress status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var updated struct {
		Data models.ReadingProgress `json:"data"`
	}
	parseJSON(t, rec.Body, &updated)
	if updated.Data.Percentage != 0.9 {
		t.Fatalf("updated percentage = %v, want 0.9 (last write wins)", updated.Data.Percentage)
	}
	if updated.Data.AssetID != nil || updated.Data.Locator != nil {
		t.Fatalf("updated asset/locator = %v/%v, want cleared by the omitting write", updated.Data.AssetID, updated.Data.Locator)
	}
	if updated.Data.Device != "unknown" || updated.Data.DeviceID != "unknown" {
		t.Fatalf("updated device = %q/%q, want the unknown default", updated.Data.Device, updated.Data.DeviceID)
	}
	if updated.Data.UpdatedAt.Time.UnixMilli() < firstUpdatedAt.Time.UnixMilli() {
		t.Fatalf("updated updatedAt %v predates the first write %v", updated.Data.UpdatedAt, firstUpdatedAt)
	}

	// An existing reading status is never overwritten by progress updates.
	statusRepo := db.NewReadingStatusRepository(database)
	if err := statusRepo.Upsert(ctx, alice.UserID, &models.ReadingStatus{BookID: bookB, Status: "read"}); err != nil {
		t.Fatalf("seeding read status: %v", err)
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, pathB, `{"percentage":0.1}`, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT progress on status-read book status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/reading-status", bookB), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET reading status after progress write status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var preserved struct {
		Data models.ReadingStatus `json:"data"`
	}
	parseJSON(t, rec.Body, &preserved)
	if preserved.Data.Status != "read" {
		t.Fatalf("reading status after progress write = %q, want preserved read", preserved.Data.Status)
	}

	// Percentage 0 is a legitimate position (just opened).
	rec = doRequestWithHeaders(t, e, http.MethodPut, pathB, `{"percentage":0}`, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT progress percentage 0 status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	// DELETE clears the row.
	rec = doRequestWithHeaders(t, e, http.MethodDelete, pathB, "", bearer(alice.Token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE progress status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, pathB, "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET progress after delete status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

// TestReadingProgressRequiresVisibleBooks pins that progress on a book
// outside the caller's membership is invisible and unwritable, mirroring the
// other user-content surfaces.
func TestReadingProgressRequiresVisibleBooks(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	libraryA := seedBookAuthzLibrary(t, database, "Progress Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Progress Authz B")
	alice := seedBookAuthzPrincipal(t, database, "progress-authz-alice@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)

	bookB := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryB.ID, Title: "Hidden Progress Book", Source: "manual"})

	rec := doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/progress", bookB), `{"percentage":0.5}`, bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden book PUT progress status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	progressRepo := db.NewReadingProgressRepository(database)
	if _, err := progressRepo.Upsert(context.Background(), alice.UserID, &models.ReadingProgress{BookID: bookB, Percentage: 0.5, Device: "seed", DeviceID: "seed"}); err != nil {
		t.Fatalf("seeding hidden progress: %v", err)
	}
	for _, tc := range []struct {
		name   string
		method string
		want   int
	}{
		{name: "get", method: http.MethodGet, want: http.StatusNotFound},
		{name: "delete", method: http.MethodDelete, want: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, fmt.Sprintf("/api/books/%d/progress", bookB), "", bearer(alice.Token))
			if rec.Code != tc.want {
				t.Fatalf("hidden book %s progress status = %d, want %d. body=%s", tc.name, rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
