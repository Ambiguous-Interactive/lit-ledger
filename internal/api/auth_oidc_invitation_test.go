package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/golang-jwt/jwt/v5"
)

const testInvitationOIDCClient = "lit-ledger-test"

func TestOIDCInvitationGrantsAndRevokesLibraryAccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	issuer, issueCode := newInvitationTestProvider(t)
	root := t.TempDir()
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:          filepath.Join(root, "oidc-invitation.db"),
		DataDir:         t.TempDir(),
		OIDCIssuerURL:   issuer,
		OIDCClientID:    testInvitationOIDCClient,
		OIDCRedirectURL: "http://127.0.0.1/auth/callback",
	})

	admin := bootstrapAdminSessionToken(t, e, "Library operator")
	library := seedBookAuthzLibrary(t, database, "Invited library")
	hidden := seedBookAuthzLibrary(t, database, "Other library")
	const address = "invited@example.test"
	otherUser := seedBookAuthzPrincipal(t, database, address)
	seedBookAuthzMembership(t, database, hidden.ID, otherUser.UserID, models.InvitationRoleLibraryAdmin)

	if err := os.WriteFile(filepath.Join(root, "metadata.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		"INSERT INTO calibre_libraries (name, library_path, is_active, created_at, updated_at) VALUES ('media', ?, 1, 1000, 1000)", root); err != nil {
		t.Fatal(err)
	}
	const cover = "cover.jpg"
	const epub = "reader.epub"
	writeBookAuthzFile(t, root, cover, []byte{0xff, 0xd8, 0xff, 0xe0})
	writeBookAuthzFile(t, root, epub, []byte("reader epub"))
	book := seedBookAuthzBook(t, database, models.Book{LibraryID: library.ID, Title: "Invited VisibilityNeedle", Source: "manual", CoverImagePath: cover})
	otherBook := seedBookAuthzBook(t, database, models.Book{LibraryID: hidden.ID, Title: "Hidden VisibilityNeedle", Source: "manual", CoverImagePath: cover})
	for _, id := range []int64{book, otherBook} {
		seedBookFormats(t, database, id, []models.BookFormat{{BookID: id, Format: "epub", RelativePath: epub, SizeBytes: 11}})
	}
	createCollection := func(libraryID int64) int64 {
		rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/collections",
			fmt.Sprintf(`{"libraryId":%d,"name":"Bookshelf"}`, libraryID), bearer(admin))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create collection: %d %s", rec.Code, rec.Body)
		}
		var response collectionAPIResponse
		parseJSON(t, rec.Body, &response)
		return response.Data.ID
	}
	collection, otherCollection := createCollection(library.ID), createCollection(hidden.ID)

	const oidcCreatePath = "/api/auth/invitations/oidc"
	createInvite := func(creatorToken string, libraryID int64, role string, expiresAt time.Time) (string, int64) {
		body := fmt.Sprintf(`{"targetEmail":%q,"libraryScope":%q,"role":%q,"expiresAt":%q}`,
			address, models.FormatLibraryScope(libraryID), role, expiresAt.Format(time.RFC3339))
		rec := doRequestWithHeaders(t, e, http.MethodPost, oidcCreatePath, body, bearer(creatorToken))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create OIDC invitation: %d %s", rec.Code, rec.Body)
		}
		var response struct {
			Data struct {
				ID              int64  `json:"id"`
				InvitationToken string `json:"invitationToken"`
				RequireOIDC     bool   `json:"requireOidc"`
			} `json:"data"`
		}
		parseJSON(t, rec.Body, &response)
		if !response.Data.RequireOIDC || response.Data.InvitationToken == "" || response.Data.ID <= 0 {
			t.Fatal("creation response did not confirm an OIDC invitation")
		}
		return response.Data.InvitationToken, response.Data.ID
	}
	crossLibrary := doRequestWithHeaders(t, e, http.MethodPost, oidcCreatePath,
		fmt.Sprintf(`{"targetEmail":%q,"libraryScope":%q,"role":"reader"}`, address, models.FormatLibraryScope(library.ID)),
		bearer(otherUser.Token))
	if crossLibrary.Code != http.StatusForbidden {
		t.Fatalf("cross-library OIDC invitation creation: %d", crossLibrary.Code)
	}
	raw, inviteID := createInvite(admin, library.ID, models.InvitationRoleReader, time.Now().Add(time.Hour))
	invites := db.NewInvitationRepository(database)
	assertPending := func(id int64) {
		t.Helper()
		row, err := invites.GetByID(ctx, id)
		if err != nil || row.RedeemedAt != nil {
			t.Fatalf("invitation must remain pending: %+v, %v", row, err)
		}
	}

	const startPath = "/api/auth/invitations/oidc/start"
	const callbackPath = "/api/auth/oidc/callback"
	send := func(t *testing.T, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		headers := make(map[string]string)
		if len(cookies) != 0 {
			headers["Cookie"] = cookies[0].Name + "=" + cookies[0].Value
		}
		return doRequestRaw(t, e, http.MethodPost, path, body, uniqueNonLoopbackRemoteAddrForTest(t), headers)
	}
	assertCookieCleared := func(rec *httptest.ResponseRecorder, proof *http.Cookie) {
		t.Helper()
		cleared := (&http.Response{Header: rec.Header()}).Cookies()
		if len(cleared) != 1 || cleared[0].Name != proof.Name || cleared[0].Path != callbackPath || cleared[0].MaxAge >= 0 {
			t.Fatal("invitation callback did not clear the browser proof")
		}
	}
	request := func(t *testing.T, path, body string, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		rec := send(t, path, body, cookies...)
		if rec.Code != want {
			t.Fatalf("POST %s: %d, want %d. body=%s", path, rec.Code, want, rec.Body)
		}
		if len(cookies) != 0 {
			assertCookieCleared(rec, cookies[0])
		}
		return rec
	}
	browserProofs := make(map[string]*http.Cookie)
	authorizationParams := func(t *testing.T, rec *httptest.ResponseRecorder) url.Values {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("authorization URL status = %d, want 200", rec.Code)
		}
		var response struct {
			Data struct {
				AuthorizationURL string `json:"authorizationUrl"`
			} `json:"data"`
		}
		parseJSON(t, rec.Body, &response)
		authURL, err := url.Parse(response.Data.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		query := authURL.Query()
		if query.Get("state") == "" || query.Get("nonce") == "" || query.Get("code_challenge_method") != "S256" {
			t.Fatalf("incomplete authorization URL")
		}
		return query
	}
	start := func(t *testing.T, raw string) url.Values {
		t.Helper()
		rec := request(t, startPath, fmt.Sprintf(`{"invitationToken":%q}`, raw), http.StatusOK)
		query := authorizationParams(t, rec)
		cookies := (&http.Response{Header: rec.Header()}).Cookies()
		if len(cookies) != 1 {
			t.Fatalf("invitation start set %d browser proof cookies, want 1", len(cookies))
		}
		proof := cookies[0]
		if !proof.HttpOnly || proof.Path != callbackPath || proof.SameSite != http.SameSiteLaxMode ||
			proof.Secure || !proof.Expires.After(time.Now()) || proof.Value == "" || proof.Domain != "" {
			t.Fatal("invitation browser proof must be a transient, host-only callback cookie")
		}
		browserProofs[query.Get("state")] = proof
		for _, values := range query {
			for _, value := range values {
				if value == raw || value == proof.Value {
					t.Fatal("authorization URL includes a local credential")
				}
			}
		}
		return query
	}
	type callbackResponse struct {
		Data struct {
			SessionToken string           `json:"sessionToken"`
			LibraryRoles map[int64]string `json:"libraryRoles"`
			User         struct {
				ID int64 `json:"id"`
			} `json:"user"`
		} `json:"data"`
	}
	exchange := func(t *testing.T, params url.Values, email string, verified bool, audience any, want int) (callbackResponse, string) {
		t.Helper()
		code := issueCode(t, params.Get("nonce"), email, verified, audience)
		body := fmt.Sprintf(`{"code":%q,"state":%q}`, code, params.Get("state"))
		var cookies []*http.Cookie
		if proof := browserProofs[params.Get("state")]; proof != nil {
			cookies = append(cookies, proof)
		}
		rec := request(t, callbackPath, body, want, cookies...)
		var response callbackResponse
		if want == http.StatusCreated {
			parseJSON(t, rec.Body, &response)
		}
		return response, body
	}

	request(t, "/api/auth/invitations/redeem", fmt.Sprintf(`{"invitationToken":%q}`, raw), http.StatusForbidden)
	assertPending(inviteID)

	for _, tc := range []struct {
		name     string
		email    string
		verified bool
		audience any
	}{
		{"different account", "other@example.test", true, testInvitationOIDCClient},
		{"unverified address", address, false, testInvitationOIDCClient},
		{"different client", address, true, "another-client"},
		{"multiple audiences", address, true, []string{testInvitationOIDCClient, "another-client"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exchange(t, start(t, raw), tc.email, tc.verified, tc.audience, http.StatusUnauthorized)
			assertPending(inviteID)
			users, total, err := db.NewUserRepository(database).List(ctx, 10, 0)
			if err != nil || total != 2 {
				t.Fatalf("rejected sign-in changed users: %+v, total=%d, err=%v", users, total, err)
			}
		})
	}

	expired, expiredID := createInvite(admin, library.ID, models.InvitationRoleReader, time.Now().Add(time.Hour))
	expiredState := start(t, expired)
	if _, err := database.Writer().ExecContext(ctx, "UPDATE invitations SET expires_at = 1 WHERE id = ?", expiredID); err != nil {
		t.Fatal(err)
	}
	exchange(t, expiredState, address, true, testInvitationOIDCClient, http.StatusGone)
	assertPending(expiredID)

	validState := start(t, raw)
	code := issueCode(t, validState.Get("nonce"), address, true, testInvitationOIDCClient)
	callbackBody := fmt.Sprintf(`{"code":%q,"state":%q}`, code, validState.Get("state"))
	request(t, callbackPath, callbackBody, http.StatusUnauthorized)
	assertPending(inviteID)
	proof := browserProofs[validState.Get("state")]
	parallelState := start(t, raw)
	parallelCode := issueCode(t, parallelState.Get("nonce"), address, true, testInvitationOIDCClient)
	parallelBody := fmt.Sprintf(`{"code":%q,"state":%q}`, parallelCode, parallelState.Get("state"))
	parallelProof := browserProofs[parallelState.Get("state")]
	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { firstDone <- send(t, callbackPath, callbackBody, proof) }()
	secondResult := send(t, callbackPath, parallelBody, parallelProof)
	firstResult := <-firstDone
	assertCookieCleared(firstResult, proof)
	assertCookieCleared(secondResult, parallelProof)
	winner, loser := firstResult, secondResult
	if secondResult.Code == http.StatusCreated {
		winner, loser = secondResult, firstResult
	}
	if winner.Code != http.StatusCreated || loser.Code != http.StatusConflict {
		t.Fatalf("concurrent callback results = %d and %d, want 201 and 409", winner.Code, loser.Code)
	}
	var response callbackResponse
	parseJSON(t, winner.Body, &response)
	reader := response.Data
	if reader.User.ID == 0 || reader.User.ID == otherUser.UserID || reader.SessionToken == "" ||
		len(reader.LibraryRoles) != 1 || reader.LibraryRoles[library.ID] != models.InvitationRoleReader {
		t.Fatalf("unexpected reader principal: user=%d roles=%v", reader.User.ID, reader.LibraryRoles)
	}
	request(t, callbackPath, callbackBody, http.StatusUnauthorized, proof)
	request(t, startPath, fmt.Sprintf(`{"invitationToken":%q}`, raw), http.StatusConflict)

	loginStart := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "", uniqueNonLoopbackRemoteAddrForTest(t), nil)
	loginParams := authorizationParams(t, loginStart)
	loginCookies := loginStart.Result().Cookies()
	if len(loginCookies) != 1 {
		t.Fatalf("regular OIDC sign-in set %d browser cookies, want 1", len(loginCookies))
	}
	browserProofs[loginParams.Get("state")] = loginCookies[0]
	login, _ := exchange(t, loginParams, address, true, testInvitationOIDCClient, http.StatusCreated)
	if login.Data.User.ID != reader.User.ID || login.Data.LibraryRoles[library.ID] != models.InvitationRoleReader {
		t.Fatalf("regular OIDC sign-in missed the invited reader: user=%d roles=%v", login.Data.User.ID, login.Data.LibraryRoles)
	}

	headers := bearer(reader.SessionToken)
	assertBookAuthzSearchIDs(t, e, headers, []int64{book})
	assertBookAuthzSearchIDs(t, e, bearer(otherUser.Token), []int64{otherBook})
	checkResources := func(bookID, collectionID int64, want int) {
		t.Helper()
		for _, path := range []string{
			fmt.Sprintf("/api/books/%d", bookID),
			fmt.Sprintf("/api/books/%d/cover", bookID),
			fmt.Sprintf("/api/books/%d/formats/epub/download", bookID),
			fmt.Sprintf("/api/collections/detail?collectionId=%d", collectionID),
		} {
			rec := doRequestRaw(t, e, http.MethodGet, path, "", "", headers)
			if rec.Code != want {
				t.Fatalf("GET %s: status %d, want %d", path, rec.Code, want)
			}
		}
	}
	checkResources(book, collection, http.StatusOK)
	checkResources(otherBook, otherCollection, http.StatusNotFound)

	// A subsequent invitation for the same issuer and subject uses the account
	// that already owns the external identity.
	additional, _ := createInvite(otherUser.Token, hidden.ID, models.InvitationRoleContributor, time.Now().Add(time.Hour))
	linked, _ := exchange(t, start(t, additional), address, true, testInvitationOIDCClient, http.StatusCreated)
	if linked.Data.User.ID != reader.User.ID || len(linked.Data.LibraryRoles) != 2 ||
		linked.Data.LibraryRoles[hidden.ID] != models.InvitationRoleContributor {
		t.Fatalf("second invitation did not use existing account: user=%d roles=%v", linked.Data.User.ID, linked.Data.LibraryRoles)
	}
	lower, _ := createInvite(otherUser.Token, hidden.ID, models.InvitationRoleReader, time.Now().Add(time.Hour))
	sameUser, _ := exchange(t, start(t, lower), address, true, testInvitationOIDCClient, http.StatusCreated)
	if sameUser.Data.User.ID != reader.User.ID || sameUser.Data.LibraryRoles[hidden.ID] != models.InvitationRoleContributor {
		t.Fatalf("existing contributor grant changed: user=%d roles=%v", sameUser.Data.User.ID, sameUser.Data.LibraryRoles)
	}

	rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships",
		fmt.Sprintf(`{"libraryId":%d,"userId":%d,"role":"revoked"}`, library.ID, reader.User.ID), bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke membership: %d %s", rec.Code, rec.Body)
	}
	assertBookAuthzSearchIDs(t, e, headers, []int64{otherBook})
	checkResources(book, collection, http.StatusNotFound)
	checkResources(otherBook, otherCollection, http.StatusOK)
}

func newInvitationTestProvider(t *testing.T) (string, func(*testing.T, string, string, bool, any) string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "invitation-test-key"
	var lock sync.Mutex
	codes := make(map[string]string)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		issuer := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
				"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kty": "RSA", "kid": keyID,
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}}})
		case "/token":
			//#nosec G120 -- test server uses in-process requests with small form bodies.
			if err := r.ParseForm(); err != nil || r.Form.Get("code_verifier") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			code := r.Form.Get("code")
			lock.Lock()
			token := codes[code]
			delete(codes, code)
			lock.Unlock()
			if token == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id_token": token})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	counter := 0
	return server.URL, func(t *testing.T, nonce, email string, verified bool, audience any) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": server.URL, "sub": "invited-subject", "aud": audience,
			"email": email, "email_verified": verified, "nonce": nonce,
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = keyID
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		lock.Lock()
		defer lock.Unlock()
		counter++
		code := strconv.Itoa(counter)
		codes[code] = signed
		return code
	}
}
