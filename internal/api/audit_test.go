package api_test

import (
	"fmt"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

type auditEventAPIResponse struct {
	Data []models.AuditEvent `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

func TestAuditEventsListRequiresInstanceAdmin(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	nonAdmin := seedBookAuthzPrincipal(t, database, "audit-non-admin@example.test")

	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/audit/events", "", bearer(nonAdmin.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin audit list status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	adminToken := defaultAuthTokenForTest(t, e)
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/audit/events?limit=5", "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin audit list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp auditEventAPIResponse
	parseJSON(t, rec.Body, &resp)
	if resp.Meta.Limit != 5 {
		t.Fatalf("audit list limit = %d, want 5", resp.Meta.Limit)
	}
	if resp.Meta.Total == 0 {
		t.Fatal("audit list total = 0, want bootstrap audit event")
	}
}

func TestAuditEventsBootstrapUsesTrustedProxyClientIP(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:            filepath.Join(t.TempDir(), "audit-bootstrap-proxy.db"),
		DataDir:           t.TempDir(),
		TrustProxyHeaders: true,
		TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	})
	rec := doRequestRaw(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"Proxy Bootstrap Admin"}`,
		"127.0.0.1:4450",
		map[string]string{"X-Forwarded-For": "198.51.100.88"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap through proxy status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &created)

	assertAuditEventPresent(t, e, created.Data.SessionToken, models.AuditEventFirstAdminBootstrapped, func(event models.AuditEvent) bool {
		return event.Outcome == models.AuditOutcomeSuccess && event.IPAddress == "198.51.100.88"
	})
}

func TestAuditEventsCaptureAuthMembershipAndDownloadEvents(t *testing.T) {
	t.Parallel()

	e, libraryRoot, database := setupCoverTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)

	create := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		`{"label":"Reader Invite","role":"reader","libraryScope":"library:1"}`,
		bearer(adminToken))
	if create.Code != http.StatusCreated {
		t.Fatalf("create invitation status = %d, want 201. body=%s", create.Code, create.Body.String())
	}
	var created struct {
		Data struct {
			ID              int64  `json:"id"`
			InvitationToken string `json:"invitationToken"`
		} `json:"data"`
	}
	parseJSON(t, create.Body, &created)
	if created.Data.InvitationToken == "" {
		t.Fatal("created invitation token is empty")
	}

	redeem := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		fmt.Sprintf(`{"invitationToken":%q,"displayName":"Audit Reader","email":"audit-reader@example.test"}`, created.Data.InvitationToken),
		nil)
	if redeem.Code != http.StatusCreated {
		t.Fatalf("redeem invitation status = %d, want 201. body=%s", redeem.Code, redeem.Body.String())
	}
	var redeemed struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
			User         struct {
				ID int64 `json:"id"`
			} `json:"user"`
		} `json:"data"`
	}
	parseJSON(t, redeem.Body, &redeemed)

	formatPath := filepath.Join("Audit Author", "Audit Book", "book.epub")
	writeBookAuthzFile(t, libraryRoot, formatPath, []byte("audited epub"))
	bookID := seedBookAuthzBook(t, database, models.Book{
		LibraryID: models.DefaultLibraryID,
		Title:     "Audited Download",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})
	seedBookFormats(t, database, bookID, []models.BookFormat{{
		BookID:       bookID,
		Format:       "epub",
		RelativePath: formatPath,
		SizeBytes:    12,
	}})

	download := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), "", "", bearer(redeemed.Data.SessionToken))
	if download.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. body=%s", download.Code, download.Body.String())
	}

	assertAuditEventPresent(t, e, adminToken, models.AuditEventInvitationCreated, func(event models.AuditEvent) bool {
		return event.TargetType == models.AuditTargetInvitation && event.TargetID == fmt.Sprintf("%d", created.Data.ID)
	})
	assertAuditEventPresent(t, e, adminToken, models.AuditEventInvitationRedeemed, func(event models.AuditEvent) bool {
		return event.TargetUserID != nil && *event.TargetUserID == redeemed.Data.User.ID &&
			event.LibraryID != nil && *event.LibraryID == models.DefaultLibraryID
	})
	assertAuditEventPresent(t, e, adminToken, models.AuditEventMembershipGranted, func(event models.AuditEvent) bool {
		return event.LibraryID != nil && *event.LibraryID == models.DefaultLibraryID &&
			event.TargetUserID != nil && *event.TargetUserID == redeemed.Data.User.ID
	})
	assertAuditEventPresent(t, e, adminToken, models.AuditEventBookFormatDownloaded, func(event models.AuditEvent) bool {
		return event.TargetType == models.AuditTargetBookFormat &&
			event.TargetID == fmt.Sprintf("%d:epub", bookID) &&
			event.Metadata["format"] == "epub"
	})

	revokeCreate := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		`{"label":"Revoke Invite","role":"reader","libraryScope":"library:1"}`,
		bearer(adminToken))
	if revokeCreate.Code != http.StatusCreated {
		t.Fatalf("create revoke invitation status = %d, want 201. body=%s", revokeCreate.Code, revokeCreate.Body.String())
	}
	var revokeCreated struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, revokeCreate.Body, &revokeCreated)
	revoke := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/revoke",
		fmt.Sprintf(`{"id":%d}`, revokeCreated.Data.ID), bearer(adminToken))
	if revoke.Code != http.StatusOK {
		t.Fatalf("revoke invitation status = %d, want 200. body=%s", revoke.Code, revoke.Body.String())
	}
	assertAuditEventPresent(t, e, adminToken, models.AuditEventInvitationRevoked, func(event models.AuditEvent) bool {
		return event.TargetID == fmt.Sprintf("%d", revokeCreated.Data.ID) &&
			event.LibraryID != nil && *event.LibraryID == models.DefaultLibraryID
	})

	assertAuditEventPresentAtPath(t, e, adminToken, "/api/audit/events?eventType="+models.AuditEventInvitationRedeemed+"&libraryId=1&limit=20", models.AuditEventInvitationRedeemed, func(event models.AuditEvent) bool {
		return event.TargetUserID != nil && *event.TargetUserID == redeemed.Data.User.ID
	})
	assertAuditEventPresentAtPath(t, e, adminToken, "/api/audit/events?eventType="+models.AuditEventInvitationRevoked+"&libraryId=1&limit=20", models.AuditEventInvitationRevoked, func(event models.AuditEvent) bool {
		return event.TargetID == fmt.Sprintf("%d", revokeCreated.Data.ID)
	})
}

func assertAuditEventPresent(t *testing.T, e *echo.Echo, adminToken, eventType string, match func(models.AuditEvent) bool) {
	t.Helper()

	assertAuditEventPresentAtPath(t, e, adminToken, "/api/audit/events?eventType="+eventType+"&limit=20", eventType, match)
}

func assertAuditEventPresentAtPath(t *testing.T, e *echo.Echo, adminToken, path, eventType string, match func(models.AuditEvent) bool) {
	t.Helper()

	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("audit list %s status = %d, want 200. body=%s", eventType, rec.Code, rec.Body.String())
	}
	var resp auditEventAPIResponse
	parseJSON(t, rec.Body, &resp)
	for _, event := range resp.Data {
		if event.EventType == eventType && match(event) {
			return
		}
	}
	t.Fatalf("audit event %s not found in %+v", eventType, resp.Data)
}

func TestAuditEventsCaptureFailureOutcomesProxyIPAndUserAgentCap(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithConfig(t, &config.Config{
		DBPath:            filepath.Join(t.TempDir(), "audit-failures.db"),
		DataDir:           t.TempDir(),
		RecoveryToken:     "expected-recovery-token",
		TrustProxyHeaders: true,
		TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	})
	adminToken := defaultAuthTokenForTest(t, e)

	longUserAgent := strings.Repeat("a", models.MaxAuditUserAgentBytes+25)
	proxyHeaders := map[string]string{
		"User-Agent":      longUserAgent,
		"X-Forwarded-For": "198.51.100.77",
	}
	bootstrapLimited := doRequestRaw(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"Audit Rate Limited Bootstrap"}`,
		"", nil)
	if bootstrapLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited bootstrap status = %d, want 429. body=%s", bootstrapLimited.Code, bootstrapLimited.Body.String())
	}

	oidcStart := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "",
		"127.0.0.1:4442", proxyHeaders)
	if oidcStart.Code < http.StatusBadRequest {
		t.Fatalf("oidc start status = %d, want failure. body=%s", oidcStart.Code, oidcStart.Body.String())
	}
	oidcStartLimited := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "",
		"127.0.0.1:4442", proxyHeaders)
	if oidcStartLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited oidc start status = %d, want 429. body=%s", oidcStartLimited.Code, oidcStartLimited.Body.String())
	}
	redeem := doRequestRaw(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"invalid-token","displayName":"Invalid Invite"}`,
		"127.0.0.1:4444", proxyHeaders)
	if redeem.Code < http.StatusBadRequest {
		t.Fatalf("invalid redeem status = %d, want failure. body=%s", redeem.Code, redeem.Body.String())
	}
	redeemLimited := doRequestRaw(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"another-invalid-token","displayName":"Invalid Invite"}`,
		"127.0.0.1:4444", proxyHeaders)
	if redeemLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited redeem status = %d, want 429. body=%s", redeemLimited.Code, redeemLimited.Body.String())
	}

	oidc := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		`{"code":"provider-code","state":"provider-state"}`,
		"127.0.0.1:4445", proxyHeaders)
	if oidc.Code < http.StatusBadRequest {
		t.Fatalf("invalid oidc callback status = %d, want failure. body=%s", oidc.Code, oidc.Body.String())
	}
	oidcLimited := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		`{"code":"provider-code-2","state":"provider-state-2"}`,
		"127.0.0.1:4445", proxyHeaders)
	if oidcLimited.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited oidc callback status = %d, want 429. body=%s", oidcLimited.Code, oidcLimited.Body.String())
	}

	recovery := doRequestRaw(t, e, http.MethodPost, "/api/auth/recovery-session", "",
		"127.0.0.1:4446", map[string]string{
			"User-Agent":       "bad-recovery-agent",
			"X-Recovery-Token": "wrong-recovery-token",
		})
	if recovery.Code != http.StatusUnauthorized {
		t.Fatalf("invalid recovery status = %d, want 401. body=%s", recovery.Code, recovery.Body.String())
	}

	firstRefresh := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", bearer(adminToken))
	if firstRefresh.Code != http.StatusCreated {
		t.Fatalf("first refresh status = %d, want 201. body=%s", firstRefresh.Code, firstRefresh.Body.String())
	}
	var refreshResp struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
		} `json:"data"`
	}
	parseJSON(t, firstRefresh.Body, &refreshResp)
	secondRefresh := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", bearer(refreshResp.Data.SessionToken))
	if secondRefresh.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited refresh status = %d, want 429. body=%s", secondRefresh.Code, secondRefresh.Body.String())
	}

	events, _, err := db.NewAuditEventRepository(database).List(t.Context(), db.AuditEventListFilter{Limit: 50})
	if err != nil {
		t.Fatalf("List(audit failure events) returned error: %v", err)
	}

	var sawBootstrapRateLimit, sawOIDCStartRateLimit, sawRedeemFailure, sawRedeemRateLimit, sawOIDCFailure, sawOIDCRateLimit, sawRecoveryFailure, sawRefreshRateLimit bool
	for _, event := range events {
		if event.Outcome != models.AuditOutcomeFailure {
			continue
		}
		switch event.EventType {
		case models.AuditEventFirstAdminBootstrapped:
			if event.TargetType == models.AuditTargetUser &&
				event.TargetID == "bootstrap_admin" &&
				event.Metadata["reason"] == "rate_limited" {
				sawBootstrapRateLimit = true
			}
		case models.AuditEventOIDCLoginStarted:
			if event.TargetType == models.AuditTargetSession &&
				event.TargetID == "oidc_start" &&
				event.Metadata["reason"] == "rate_limited" {
				sawOIDCStartRateLimit = true
			}
		case models.AuditEventInvitationRedeemed:
			if event.TargetType == models.AuditTargetInvitation &&
				event.TargetID == "unknown" &&
				event.IPAddress == "198.51.100.77" &&
				len(event.UserAgent) == models.MaxAuditUserAgentBytes &&
				event.Metadata["reason"] != "" {
				sawRedeemFailure = true
				if event.Metadata["reason"] == "rate_limited" {
					sawRedeemRateLimit = true
				}
			}
		case models.AuditEventOIDCLoginCompleted:
			if event.TargetType == models.AuditTargetSession &&
				event.TargetID == "oidc_callback" &&
				event.IPAddress == "198.51.100.77" &&
				len(event.UserAgent) == models.MaxAuditUserAgentBytes &&
				event.Metadata["reason"] == "oidc_not_configured" {
				if strings.Contains(fmt.Sprint(event.Metadata), "provider-code") ||
					strings.Contains(fmt.Sprint(event.Metadata), "provider-state") {
					t.Fatalf("oidc failure audit metadata leaked callback secrets: %+v", event.Metadata)
				}
				sawOIDCFailure = true
			}
			if event.TargetType == models.AuditTargetSession &&
				event.TargetID == "oidc_callback" &&
				event.Metadata["reason"] == "rate_limited" {
				sawOIDCRateLimit = true
			}
		case models.AuditEventRecoverySessionCreated:
			if event.TargetType == models.AuditTargetSession &&
				event.TargetID == "recovery_session" &&
				event.Metadata["reason"] == "invalid_recovery_token" {
				if strings.Contains(fmt.Sprint(event.Metadata), "wrong-recovery-token") {
					t.Fatalf("recovery failure audit metadata leaked token: %+v", event.Metadata)
				}
				sawRecoveryFailure = true
			}
		case models.AuditEventSessionRefreshed:
			if event.TargetType == models.AuditTargetSession &&
				event.Metadata["reason"] == "rate_limited" {
				sawRefreshRateLimit = true
			}
		}
	}
	if !sawBootstrapRateLimit {
		t.Fatalf("missing bootstrap rate-limit audit in %+v", events)
	}
	if !sawOIDCStartRateLimit {
		t.Fatalf("missing oidc start rate-limit audit in %+v", events)
	}
	if !sawRedeemFailure {
		t.Fatalf("missing invitation redemption failure audit in %+v", events)
	}
	if !sawRedeemRateLimit {
		t.Fatalf("missing invitation redemption rate-limit audit in %+v", events)
	}
	if !sawOIDCFailure {
		t.Fatalf("missing oidc callback failure audit in %+v", events)
	}
	if !sawOIDCRateLimit {
		t.Fatalf("missing oidc callback rate-limit audit in %+v", events)
	}
	if !sawRecoveryFailure {
		t.Fatalf("missing recovery-token failure audit in %+v", events)
	}
	if !sawRefreshRateLimit {
		t.Fatalf("missing refresh rate-limit audit in %+v", events)
	}
}

func TestRecoveryFailureAuditUsesTransportRemoteWhenProxyHeadersRejected(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithConfig(t, &config.Config{
		DBPath:            filepath.Join(t.TempDir(), "recovery-audit-ip.db"),
		DataDir:           t.TempDir(),
		RecoveryToken:     "expected-recovery-token",
		TrustProxyHeaders: true,
		TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	})
	_ = defaultAuthTokenForTest(t, e)

	rec := doRequestRaw(t, e, http.MethodPost, "/api/auth/recovery-session", "",
		"127.0.0.1:4446", map[string]string{
			"X-Recovery-Token": "expected-recovery-token",
			"X-Forwarded-For":  "198.51.100.77",
			"User-Agent":       "recovery-forwarded-rejection",
		})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("recovery with forwarded header status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	events, _, err := db.NewAuditEventRepository(database).List(t.Context(), db.AuditEventListFilter{Limit: 20})
	if err != nil {
		t.Fatalf("List(audit events) returned error: %v", err)
	}
	for _, event := range events {
		if event.EventType != models.AuditEventRecoverySessionCreated ||
			event.Outcome != models.AuditOutcomeFailure ||
			event.Metadata["reason"] != "forwarded_client_header" {
			continue
		}
		if event.IPAddress != "127.0.0.1" {
			t.Fatalf("recovery failure audit IPAddress = %q, want transport remote 127.0.0.1", event.IPAddress)
		}
		if event.UserAgent != "recovery-forwarded-rejection" {
			t.Fatalf("recovery failure audit UserAgent = %q, want recovery-forwarded-rejection", event.UserAgent)
		}
		return
	}
	t.Fatalf("missing recovery forwarded-header failure audit in %+v", events)
}

func TestAuditRepositoryRecordsBookDownloadEvent(t *testing.T) {
	t.Parallel()

	e, libraryRoot, database := setupCoverTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)

	formatPath := filepath.Join("Download Audit", "Book", "book.epub")
	writeBookAuthzFile(t, libraryRoot, formatPath, []byte("download audit"))
	bookID := seedBookAuthzBook(t, database, models.Book{
		LibraryID: models.DefaultLibraryID,
		Title:     "Download Audit Book",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})
	seedBookFormats(t, database, bookID, []models.BookFormat{{
		BookID:       bookID,
		Format:       "epub",
		RelativePath: formatPath,
		SizeBytes:    14,
	}})

	rec := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), "", "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	events, total, err := db.NewAuditEventRepository(database).List(t.Context(), db.AuditEventListFilter{
		EventType: models.AuditEventBookFormatDownloaded,
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("List(download audits) returned error: %v", err)
	}
	if total != 1 || len(events) != 1 {
		t.Fatalf("download audit count len=%d total=%d rows=%+v, want exactly one", len(events), total, events)
	}
	if events[0].TargetID != fmt.Sprintf("%d:epub", bookID) {
		t.Fatalf("download audit target = %q, want %d:epub", events[0].TargetID, bookID)
	}
	if _, ok := events[0].Metadata["relativePath"]; ok {
		t.Fatalf("download audit metadata leaked relative path: %+v", events[0].Metadata)
	}
}
