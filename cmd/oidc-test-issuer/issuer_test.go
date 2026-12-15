package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

const (
	testClientID       = "lit-ledger-e2e"
	testWebRedirect    = "http://localhost:8080/auth/callback"
	testNativeRedirect = "litledger:///auth/callback"
)

var hiddenFieldPattern = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

type testIssuer struct {
	issuer *issuer
	url    string
	client *http.Client
}

func startTestIssuer(t *testing.T) testIssuer {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	issuerURL := "http://" + server.Listener.Addr().String()
	iss, err := newIssuer(issuerConfig{
		IssuerURL:    issuerURL,
		ClientID:     testClientID,
		RedirectURIs: []string{testWebRedirect, testNativeRedirect},
		Subject:      "e2e-reader",
		Email:        "reader@example.test",
		Name:         "E2E Reader",
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("newIssuer: %v", err)
	}
	server.Config.Handler = iss.handler()
	server.Start()
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return testIssuer{issuer: iss, url: issuerURL, client: client}
}

func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func testVerifier(seed string) string {
	return seed + strings.Repeat("-verifier", 6)
}

func validAuthorization(redirectURI, challenge string) url.Values {
	return url.Values{
		"client_id":             {testClientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"scope":                 {"openid profile email"},
		"state":                 {"state-1"},
		"nonce":                 {"nonce-1"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
}

// signIn loads the consent page from authURL, submits its form as a browser
// would, and returns the redirect the issuer sends back.
func (ti testIssuer) signIn(t *testing.T, authURL string) *url.URL {
	t.Helper()
	resp, err := ti.client.Get(authURL)
	if err != nil {
		t.Fatalf("GET consent page: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET consent page status = %d, body %s", resp.StatusCode, body)
	}
	page := string(body)
	for _, want := range []string{`id="sign-in"`, "reader@example.test", `action="/authorize"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("consent page lacks %q:\n%s", want, page)
		}
	}
	form := url.Values{}
	for _, match := range hiddenFieldPattern.FindAllStringSubmatch(page, -1) {
		form.Set(match[1], html.UnescapeString(match[2]))
	}
	resp, err = ti.client.PostForm(ti.url+"/authorize", form)
	if err != nil {
		t.Fatalf("POST consent form: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("POST consent form status = %d, want 302", resp.StatusCode)
	}
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parsing redirect: %v", err)
	}
	return location
}

func (ti testIssuer) authorize(t *testing.T, redirectURI, challenge string) string {
	t.Helper()
	location := ti.signIn(t, ti.url+"/authorize?"+validAuthorization(redirectURI, challenge).Encode())
	return location.Query().Get("code")
}

func (ti testIssuer) redeem(t *testing.T, form url.Values) (int, map[string]any) {
	t.Helper()
	resp, err := ti.client.PostForm(ti.url+"/token", form)
	if err != nil {
		t.Fatalf("POST token: %v", err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decoding token response: %v", err)
	}
	return resp.StatusCode, body
}

func tokenForm(code, redirectURI, verifier string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {testClientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
}

// The server's own OIDC client must complete a sign-in through the issuer
// for both the web callback and the app's private-use scheme.
func TestIssuerSignsInThroughTheServerProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		redirectURI string
		wantScheme  string
		wantHost    string
	}{
		{name: "web callback", redirectURI: testWebRedirect, wantScheme: "http", wantHost: "localhost:8080"},
		{name: "native callback", redirectURI: testNativeRedirect, wantScheme: "litledger", wantHost: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ti := startTestIssuer(t)
			provider, err := services.NewHTTPClientOIDCProvider(services.HTTPClientOIDCProviderConfig{
				IssuerURL: ti.url,
				ClientID:  testClientID,
			})
			if err != nil {
				t.Fatalf("NewHTTPClientOIDCProvider: %v", err)
			}
			ctx := context.Background()
			verifier := testVerifier("provider")
			authURL, err := provider.AuthCodeURL(ctx, "state-1", "nonce-1", s256(verifier), tc.redirectURI)
			if err != nil {
				t.Fatalf("AuthCodeURL: %v", err)
			}

			callback := ti.signIn(t, authURL)
			if callback.Scheme != tc.wantScheme || callback.Host != tc.wantHost || callback.Path != "/auth/callback" {
				t.Fatalf("redirect = %s, want %s with path /auth/callback", callback, tc.redirectURI)
			}
			if got := callback.Query().Get("state"); got != "state-1" {
				t.Fatalf("redirect state = %q, want state-1", got)
			}

			identity, err := provider.Exchange(ctx, services.OIDCExchangeInput{
				Code:         callback.Query().Get("code"),
				CodeVerifier: verifier,
				RedirectURI:  tc.redirectURI,
				Invitation:   true,
			})
			if err != nil {
				t.Fatalf("Exchange: %v", err)
			}
			want := services.OIDCProviderIdentity{
				Issuer:        ti.url,
				Subject:       "e2e-reader",
				Email:         "reader@example.test",
				EmailVerified: true,
				DisplayName:   "E2E Reader",
				Nonce:         "nonce-1",
			}
			if identity != want {
				t.Fatalf("identity = %+v, want %+v", identity, want)
			}
		})
	}
}

func TestIssuerRejectsBadTokenRequests(t *testing.T) {
	t.Parallel()
	verifier := testVerifier("token")
	for _, tc := range []struct {
		name      string
		challenge string
		form      func(code string) url.Values
		before    func(t *testing.T, ti testIssuer, code string)
		status    int
		errorCode string
	}{
		{
			name:      "wrong verifier",
			form:      func(code string) url.Values { return tokenForm(code, testWebRedirect, testVerifier("other")) },
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
		{
			name:      "verifier shorter than RFC 7636 allows",
			challenge: s256(strings.Repeat("v", 42)),
			form:      func(code string) url.Values { return tokenForm(code, testWebRedirect, strings.Repeat("v", 42)) },
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
		{
			name:      "redirect URI differs from the authorization request",
			form:      func(code string) url.Values { return tokenForm(code, testNativeRedirect, verifier) },
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
		{
			name: "unknown client",
			form: func(code string) url.Values {
				form := tokenForm(code, testWebRedirect, verifier)
				form.Set("client_id", "someone-else")
				return form
			},
			status:    http.StatusUnauthorized,
			errorCode: "invalid_client",
		},
		{
			name: "unsupported grant type",
			form: func(code string) url.Values {
				form := tokenForm(code, testWebRedirect, verifier)
				form.Set("grant_type", "refresh_token")
				return form
			},
			status:    http.StatusBadRequest,
			errorCode: "unsupported_grant_type",
		},
		{
			name: "code already redeemed",
			form: func(code string) url.Values { return tokenForm(code, testWebRedirect, verifier) },
			before: func(t *testing.T, ti testIssuer, code string) {
				if status, body := ti.redeem(t, tokenForm(code, testWebRedirect, verifier)); status != http.StatusOK {
					t.Fatalf("first redemption status = %d, body %v", status, body)
				}
			},
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
		{
			name: "code spent by a failed attempt",
			form: func(code string) url.Values { return tokenForm(code, testWebRedirect, verifier) },
			before: func(t *testing.T, ti testIssuer, code string) {
				if status, _ := ti.redeem(t, tokenForm(code, testWebRedirect, testVerifier("other"))); status != http.StatusBadRequest {
					t.Fatalf("failed attempt status = %d, want 400", status)
				}
			},
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
		{
			name: "code expired",
			form: func(code string) url.Values { return tokenForm(code, testWebRedirect, verifier) },
			before: func(_ *testing.T, ti testIssuer, code string) {
				ti.issuer.mu.Lock()
				defer ti.issuer.mu.Unlock()
				grant := ti.issuer.grants[code]
				grant.expiresAt = time.Now().Add(-time.Second)
				ti.issuer.grants[code] = grant
			},
			status:    http.StatusBadRequest,
			errorCode: "invalid_grant",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ti := startTestIssuer(t)
			challenge := tc.challenge
			if challenge == "" {
				challenge = s256(verifier)
			}
			code := ti.authorize(t, testWebRedirect, challenge)
			if code == "" {
				t.Fatal("authorization returned no code")
			}
			if tc.before != nil {
				tc.before(t, ti, code)
			}
			status, body := ti.redeem(t, tc.form(code))
			if status != tc.status || body["error"] != tc.errorCode {
				t.Fatalf("token response = %d %v, want %d %s", status, body, tc.status, tc.errorCode)
			}
			if _, issued := body["id_token"]; issued {
				t.Fatalf("token response issued an id_token: %v", body)
			}
		})
	}
}

// A refused authorization request must never redirect: an unregistered
// redirect URI would otherwise receive a code or an error.
func TestIssuerRefusesBadAuthorizationRequests(t *testing.T) {
	t.Parallel()
	ti := startTestIssuer(t)
	for _, tc := range []struct {
		name   string
		mutate func(url.Values)
	}{
		{name: "unknown client", mutate: func(v url.Values) { v.Set("client_id", "someone-else") }},
		{name: "unregistered redirect", mutate: func(v url.Values) { v.Set("redirect_uri", "https://attacker.example/cb") }},
		{name: "redirect with an extra path", mutate: func(v url.Values) { v.Set("redirect_uri", testNativeRedirect+"/x") }},
		{name: "implicit flow", mutate: func(v url.Values) { v.Set("response_type", "token") }},
		{name: "no openid scope", mutate: func(v url.Values) { v.Set("scope", "profile email") }},
		{name: "no state", mutate: func(v url.Values) { v.Del("state") }},
		{name: "no nonce", mutate: func(v url.Values) { v.Del("nonce") }},
		{name: "plain PKCE", mutate: func(v url.Values) { v.Set("code_challenge_method", "plain") }},
		{name: "no code challenge", mutate: func(v url.Values) { v.Del("code_challenge") }},
	} {
		values := validAuthorization(testWebRedirect, s256(testVerifier("authorize")))
		tc.mutate(values)
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(tc.name+" "+method, func(t *testing.T) {
				var resp *http.Response
				var err error
				if method == http.MethodGet {
					resp, err = ti.client.Get(ti.url + "/authorize?" + values.Encode())
				} else {
					resp, err = ti.client.PostForm(ti.url+"/authorize", values)
				}
				if err != nil {
					t.Fatalf("%s /authorize: %v", method, err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
					t.Fatalf("%s /authorize = %d with Location %q, want 400 and no redirect",
						method, resp.StatusCode, resp.Header.Get("Location"))
				}
			})
		}
	}
}

func TestIssuerEscapesConsentFields(t *testing.T) {
	t.Parallel()
	ti := startTestIssuer(t)
	values := validAuthorization(testWebRedirect, s256(testVerifier("escape")))
	values.Set("state", `"><script>alert(1)</script>`)
	location := ti.signIn(t, ti.url+"/authorize?"+values.Encode())
	if got := location.Query().Get("state"); got != values.Get("state") {
		t.Fatalf("state round trip = %q, want %q", got, values.Get("state"))
	}
}

func TestParseOptions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "defaults"},
		{name: "container listener", args: []string{"-listen", "0.0.0.0:9000", "-issuer", "http://localhost:9000"}},
		{name: "issuer with trailing slash", args: []string{"-issuer", "http://localhost:9000/"}, wantErr: "trailing slash"},
		{name: "issuer without scheme", args: []string{"-issuer", "localhost:9000"}, wantErr: "http(s) URL"},
		{name: "redirect with query", args: []string{"-redirect-uris", "litledger:///auth/callback?x=1"}, wantErr: "without a query"},
		{name: "relative redirect", args: []string{"-redirect-uris", "/auth/callback"}, wantErr: "must be absolute"},
		{name: "no redirects", args: []string{"-redirect-uris", " , "}, wantErr: "at least one redirect URI"},
		{name: "empty email", args: []string{"-email", ""}, wantErr: "must not be empty"},
		{name: "stray argument", args: []string{"serve"}, wantErr: "unexpected arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, err := parseOptions(tc.args, io.Discard)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("parseOptions: %v", err)
				}
				if len(opts.cfg.RedirectURIs) != 2 {
					t.Fatalf("redirect URIs = %v, want the web and native callbacks", opts.cfg.RedirectURIs)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("parseOptions error = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestCheckHealth(t *testing.T) {
	t.Parallel()
	ti := startTestIssuer(t)
	if err := checkHealth(ti.url); err != nil {
		t.Fatalf("checkHealth on a live issuer: %v", err)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	if err := checkHealth(closedURL); err == nil {
		t.Fatal("checkHealth on a closed listener returned nil")
	}
	if err := checkHealth(ti.url + "/missing"); err == nil || !strings.Contains(err.Error(), "status 404") {
		t.Fatalf("checkHealth on a wrong path = %v, want a status 404 error", err)
	}
}
