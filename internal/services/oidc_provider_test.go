package services

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestHTTPClientOIDCProviderLoopbackFlow(t *testing.T) {
	t.Parallel()

	const kid = "test-key"
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var issuer string
	var signedIDToken string
	var userInfoTokens map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			writeJSON(t, w, map[string]string{
				"issuer":                 issuer,
				"authorization_endpoint": issuer + "/auth",
				"token_endpoint":         issuer + "/token",
				"jwks_uri":               issuer + "/jwks",
				"userinfo_endpoint":      issuer + "/userinfo",
			})
		case "/token":
			if r.Method != http.MethodPost {
				t.Fatalf("token method = %s, want POST", r.Method)
			}
			//#nosec G120 -- test fixture: fake OIDC token endpoint reads a small, test-controlled form body, not an attacker-supplied request
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			if got := r.Form.Get("code_verifier"); got != "verifier" {
				t.Fatalf("code_verifier = %q, want verifier", got)
			}
			if code := r.Form.Get("code"); userInfoTokens[code] != "" {
				writeJSON(t, w, map[string]string{
					"id_token": userInfoTokens[code], "access_token": code, "token_type": "Bearer",
				})
				return
			}
			writeJSON(t, w, map[string]string{"id_token": signedIDToken})
		case "/jwks":
			writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{jwkFromRSA(kid, &signingKey.PublicKey)}})
		case "/userinfo":
			subject := "subject-1"
			switch r.Header.Get("Authorization") {
			case "Bearer matched":
			case "Bearer wrong-subject":
				subject = "different-subject"
			default:
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(t, w, map[string]any{"sub": subject, "email": "reader@example.test", "email_verified": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	issuer = server.URL

	signedIDToken = signOIDCTestToken(t, signingKey, kid, jwt.MapClaims{
		"iss":   issuer,
		"aud":   "lit-ledger",
		"sub":   "subject-1",
		"nonce": "nonce-1",
		"email": "User@Example.Test",
		"name":  "OIDC User",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	claimsWithoutEmail := jwt.MapClaims{
		"iss": issuer, "aud": "lit-ledger", "sub": "subject-1",
		"nonce": "nonce-1", "exp": time.Now().Add(time.Hour).Unix(),
	}
	signedWithoutEmail := signOIDCTestToken(t, signingKey, kid, claimsWithoutEmail)
	userInfoTokens = map[string]string{
		"matched": signedWithoutEmail, "wrong-subject": signedWithoutEmail,
	}

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: issuer,
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}

	authURL, err := provider.AuthCodeURL(context.Background(), "state-1", "nonce-1", "challenge-1", "http://127.0.0.1/callback")
	if err != nil {
		t.Fatalf("AuthCodeURL returned error: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("Parse authURL: %v", err)
	}
	if parsed.Path != "/auth" || parsed.Query().Get("state") != "state-1" || parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization URL = %s, missing expected OIDC parameters", authURL)
	}

	identity, err := provider.Exchange(context.Background(), OIDCExchangeInput{
		Code:         "provider-code",
		CodeVerifier: "verifier",
		RedirectURI:  "http://127.0.0.1/callback",
	})
	if err != nil {
		t.Fatalf("Exchange returned error: %v", err)
	}
	if identity.Issuer != issuer || identity.Subject != "subject-1" || identity.Nonce != "nonce-1" || identity.Email != "User@Example.Test" {
		t.Fatalf("identity = %+v, want verified token claims", identity)
	}

	for _, tc := range []struct {
		code    string
		wantErr error
	}{
		{code: "matched"},
		{code: "wrong-subject", wantErr: ErrUnauthenticated},
	} {
		t.Run(tc.code, func(t *testing.T) {
			identity, err := provider.Exchange(context.Background(), OIDCExchangeInput{
				Code: tc.code, CodeVerifier: "verifier", RedirectURI: "http://127.0.0.1/callback", Invitation: true,
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("invitation exchange = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && (!identity.EmailVerified || identity.Email != "reader@example.test") {
				t.Fatal("invitation exchange lost verified UserInfo email")
			}
		})
	}
}

// TestHTTPClientOIDCProviderNormalizesWhitespaceInDiscoveredEndpoints proves
// that a discovery document whose authorization_endpoint, token_endpoint, and
// jwks_uri are each wrapped in leading+trailing whitespace is normalized to
// the validated form before use. Before the validate-then-use fix, the raw
// (space-padded) token/jwks fields reached http.NewRequestWithContext and the
// request construction failed. The issuer is kept clean so only the endpoint
// normalization is under test.
func TestHTTPClientOIDCProviderNormalizesWhitespaceInDiscoveredEndpoints(t *testing.T) {
	t.Parallel()

	const kid = "test-key"
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var issuer string
	var signedIDToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			// Only the three endpoints carry surrounding whitespace; the
			// issuer stays clean so the issuer comparison is unaffected.
			writeJSON(t, w, map[string]string{
				"issuer":                 issuer,
				"authorization_endpoint": "  " + issuer + "/authorize" + "  ",
				"token_endpoint":         "  " + issuer + "/token" + "  ",
				"jwks_uri":               "  " + issuer + "/jwks" + "  ",
			})
		case "/token":
			//#nosec G120 -- test fixture: fake OIDC token endpoint reads a small, test-controlled form body, not an attacker-supplied request
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			writeJSON(t, w, map[string]string{"id_token": signedIDToken})
		case "/jwks":
			writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{jwkFromRSA(kid, &signingKey.PublicKey)}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	issuer = server.URL

	signedIDToken = signOIDCTestToken(t, signingKey, kid, jwt.MapClaims{
		"iss":   issuer,
		"aud":   "lit-ledger",
		"sub":   "subject-1",
		"nonce": "nonce-1",
		"email": "user@example.test",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: issuer,
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}

	// (a) AuthCodeURL succeeds and its result parses cleanly with no leading
	// space leaking from the whitespace-padded authorization_endpoint.
	authURL, err := provider.AuthCodeURL(context.Background(), "state-1", "nonce-1", "challenge-1", "http://127.0.0.1/callback")
	if err != nil {
		t.Fatalf("AuthCodeURL returned error: %v", err)
	}
	if strings.Contains(authURL, " ") {
		t.Fatalf("authorization URL = %q, want no embedded whitespace", authURL)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("Parse authURL %q: %v", authURL, err)
	}
	wantBase, err := url.Parse(issuer)
	if err != nil {
		t.Fatalf("Parse issuer: %v", err)
	}
	if parsed.Scheme != wantBase.Scheme || parsed.Host != wantBase.Host || parsed.Path != "/authorize" {
		t.Fatalf("authorization URL = %q, want scheme %q host %q path %q",
			authURL, wantBase.Scheme, wantBase.Host, "/authorize")
	}
	if parsed.Query().Get("state") != "state-1" {
		t.Fatalf("authorization URL state = %q, want state-1", parsed.Query().Get("state"))
	}

	// (b) Exchange completes the full flow: token endpoint POST + JWKS fetch
	// succeed despite the whitespace-padded discovered endpoints. Before the
	// fix, http.NewRequestWithContext on a space-padded token endpoint errored.
	identity, err := provider.Exchange(context.Background(), OIDCExchangeInput{
		Code:         "provider-code",
		CodeVerifier: "verifier",
		RedirectURI:  "http://127.0.0.1/callback",
	})
	if err != nil {
		t.Fatalf("Exchange returned error: %v, want success despite whitespace-padded endpoints", err)
	}
	if identity.Subject != "subject-1" || identity.Nonce != "nonce-1" || identity.Email != "user@example.test" {
		t.Fatalf("identity = %+v, want verified token claims", identity)
	}
}

func TestHTTPClientOIDCProviderRejectsInsecureDiscoveredEndpoint(t *testing.T) {
	t.Parallel()

	var issuer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]string{
			"issuer":                 issuer,
			"authorization_endpoint": issuer + "/auth",
			"token_endpoint":         "http://issuer.example.test/token",
			"jwks_uri":               issuer + "/jwks",
		})
	}))
	t.Cleanup(server.Close)
	issuer = server.URL

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: issuer,
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}
	_, err = provider.AuthCodeURL(context.Background(), "state", "nonce", "challenge", "http://127.0.0.1/callback")
	if err == nil || !strings.Contains(err.Error(), "oidc token endpoint must use https") {
		t.Fatalf("AuthCodeURL error = %v, want insecure token endpoint rejection", err)
	}
}

func TestHTTPClientOIDCProviderRejectsDiscoveredEndpointFragmentsAndUserinfo(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		tokenEndpoint string
		want          string
	}{
		{
			name:          "fragment",
			tokenEndpoint: "https://issuer.example.test/token#frag",
			want:          "oidc token endpoint must not include a fragment",
		},
		{
			name:          "userinfo",
			tokenEndpoint: "https://user:pass@issuer.example.test/token",
			want:          "oidc token endpoint must not include userinfo",
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var issuer string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeJSON(t, w, map[string]string{
					"issuer":                 issuer,
					"authorization_endpoint": issuer + "/auth",
					"token_endpoint":         tc.tokenEndpoint,
					"jwks_uri":               issuer + "/jwks",
				})
			}))
			t.Cleanup(server.Close)
			issuer = server.URL

			provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
				IssuerURL: issuer,
				ClientID:  "lit-ledger",
			})
			if err != nil {
				t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
			}
			_, err = provider.AuthCodeURL(context.Background(), "state", "nonce", "challenge", "http://127.0.0.1/callback")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("AuthCodeURL error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestHTTPClientOIDCProviderRejectsInvalidIDTokens(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		mutate    func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey)
		signToken func(t *testing.T, kid string, claims jwt.MapClaims) string
		want      string
	}{
		{
			name: "wrong issuer",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				claims["iss"] = issuer + "/other"
			},
			want: "oidc id_token issuer mismatch",
		},
		{
			// Locks the empty-iss safety invariant documented in
			// verifyIDToken: a missing iss claim flows through
			// claims["iss"].(string) as "" and must be rejected, never
			// silently accepted.
			name: "missing issuer",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				delete(claims, "iss")
			},
			want: "oidc id_token issuer mismatch",
		},
		{
			// Same invariant for an explicit empty-string iss.
			name: "empty issuer",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				claims["iss"] = ""
			},
			want: "oidc id_token issuer mismatch",
		},
		{
			// Same invariant for a non-string iss: the type assertion
			// claims["iss"].(string) fails closed to "" and is rejected.
			name: "non-string issuer",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				claims["iss"] = 123
			},
			want: "oidc id_token issuer mismatch",
		},
		{
			name: "wrong audience",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				claims["aud"] = "other-client"
			},
			want: "verifying oidc id_token",
		},
		{
			name: "expired token",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				claims["exp"] = time.Now().Add(-2 * time.Hour).Unix()
			},
			want: "verifying oidc id_token",
		},
		{
			name: "unknown kid",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				*kid = "missing-key"
			},
			want: "oidc jwks key",
		},
		{
			name: "bad signature",
			mutate: func(t *testing.T, issuer string, claims jwt.MapClaims, kid *string, signingKey **rsa.PrivateKey) {
				other, err := rsa.GenerateKey(rand.Reader, 2048)
				if err != nil {
					t.Fatalf("GenerateKey(other): %v", err)
				}
				*signingKey = other
			},
			want: "verifying oidc id_token",
		},
		{
			name: "disallowed alg",
			signToken: func(t *testing.T, kid string, claims jwt.MapClaims) string {
				t.Helper()
				token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
				token.Header["kid"] = kid
				signed, err := token.SignedString([]byte("secret"))
				if err != nil {
					t.Fatalf("SignedString(HS256): %v", err)
				}
				return signed
			},
			want: "verifying oidc id_token",
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const jwksKid = "test-key"
			signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatalf("GenerateKey: %v", err)
			}
			tokenSigningKey := signingKey
			var issuer string
			kid := jwksKid
			claims := jwt.MapClaims{
				"iss":   "",
				"aud":   "lit-ledger",
				"sub":   "subject-1",
				"nonce": "nonce-1",
				"exp":   time.Now().Add(time.Hour).Unix(),
			}
			var signedIDToken string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					writeJSON(t, w, map[string]string{
						"issuer":                 issuer,
						"authorization_endpoint": issuer + "/auth",
						"token_endpoint":         issuer + "/token",
						"jwks_uri":               issuer + "/jwks",
					})
				case "/token":
					writeJSON(t, w, map[string]string{"id_token": signedIDToken})
				case "/jwks":
					writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{jwkFromRSA(jwksKid, &signingKey.PublicKey)}})
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			issuer = server.URL
			claims["iss"] = issuer
			if tc.mutate != nil {
				tc.mutate(t, issuer, claims, &kid, &tokenSigningKey)
			}
			if tc.signToken != nil {
				signedIDToken = tc.signToken(t, kid, claims)
			} else {
				signedIDToken = signOIDCTestToken(t, tokenSigningKey, kid, claims)
			}

			provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
				IssuerURL: issuer,
				ClientID:  "lit-ledger",
			})
			if err != nil {
				t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
			}
			_, err = provider.Exchange(context.Background(), OIDCExchangeInput{
				Code:         "provider-code",
				CodeVerifier: "verifier",
				RedirectURI:  "http://127.0.0.1/callback",
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Exchange error = %v, want fragment %q", err, tc.want)
			}
		})
	}
}

func TestHTTPClientOIDCProviderAuthCodeURLUsesContext(t *testing.T) {
	t.Parallel()

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: "http://127.0.0.1:1",
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = provider.AuthCodeURL(ctx, "state", "nonce", "challenge", "http://127.0.0.1/callback")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("AuthCodeURL canceled error = %v, want context.Canceled", err)
	}
}

func TestNewHTTPClientOIDCProviderRejectsInsecureIssuer(t *testing.T) {
	t.Parallel()

	_, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: "http://issuer.example.test",
		ClientID:  "lit-ledger",
	})
	if err == nil || !strings.Contains(err.Error(), "must use https unless host is loopback") {
		t.Fatalf("NewHTTPClientOIDCProvider error = %v, want insecure issuer rejection", err)
	}
}

func TestNewHTTPClientOIDCProvider_ValidationError_MessageIsLiteral(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		issuer       string
		wantMsg      string
		wantDetailIn string
	}{
		{
			name:         "userinfo",
			issuer:       "https://user:pass@issuer.test",
			wantMsg:      "must not include userinfo",
			wantDetailIn: "must not include userinfo",
		},
		{
			name:         "fragment",
			issuer:       "https://issuer.test#frag",
			wantMsg:      "must not include a fragment",
			wantDetailIn: "must not include a fragment",
		},
		{
			name:         "insecure",
			issuer:       "http://example.test",
			wantMsg:      "must use https unless host is loopback",
			wantDetailIn: "must use https unless host is loopback",
		},
		{
			name:         "unparseable",
			issuer:       "://bad",
			wantMsg:      "must be a valid URL",
			wantDetailIn: "must be a valid URL",
		},
		{
			name:         "missing scheme",
			issuer:       "issuer.test",
			wantMsg:      "must be a valid URL",
			wantDetailIn: "must be a valid URL",
		},
		{
			name:         "missing host",
			issuer:       "https://",
			wantMsg:      "must be a valid URL",
			wantDetailIn: "must be a valid URL",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
				IssuerURL: tc.issuer,
				ClientID:  "lit-ledger",
			})
			if err == nil {
				t.Fatalf("NewHTTPClientOIDCProvider(%q) returned nil error", tc.issuer)
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("error = %v, want *ValidationError", err)
			}
			if verr.Field != "issuerUrl" {
				t.Fatalf("Field = %q, want %q", verr.Field, "issuerUrl")
			}
			if verr.Message != tc.wantMsg {
				t.Fatalf("Message = %q, want literal %q", verr.Message, tc.wantMsg)
			}
			if verr.Detail == "" {
				t.Fatalf("Detail must carry operator diagnostics, was empty")
			}
			if !strings.Contains(verr.Detail, tc.wantDetailIn) {
				t.Fatalf("Detail = %q, want fragment %q", verr.Detail, tc.wantDetailIn)
			}
		})
	}
}

// TestHTTPClientOIDCProviderIssuerSlashTolerantOnVerify exercises the
// full end-to-end Exchange path (discovery + token + JWKS + ID-token
// verification) across every combination of trailing-slash presence on
// the operator-configured issuer URL, the discovery document's "issuer"
// field, AND the id_token's "iss" claim. Verifies that the
// trailing-slash deviation from OIDC Discovery 1.0 §4.3 holds
// symmetrically across BOTH the discovery comparison and the JWT
// verifier — previously the verifier did byte-exact issuer matching via
// jwt.WithIssuer(...) and rejected any token whose iss claim added a
// trailing slash that the operator URL lacked (or vice versa). Replaces
// the prior TestHTTPClientOIDCProviderIssuerTrailingSlashRoundTrip,
// which only reached AuthCodeURL and so missed the verifier mismatch.
func TestHTTPClientOIDCProviderIssuerSlashTolerantOnVerify(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                 string
		configIssuerSlash    bool
		discoveryIssuerSlash bool
		tokenIssuerSlash     bool
	}{
		{name: "no slash anywhere"},
		{name: "config slash only", configIssuerSlash: true},
		{name: "discovery slash only", discoveryIssuerSlash: true},
		{name: "token slash only", tokenIssuerSlash: true},
		{name: "config+token slash, discovery bare", configIssuerSlash: true, tokenIssuerSlash: true},
		{name: "discovery+token slash, config bare", discoveryIssuerSlash: true, tokenIssuerSlash: true},
		{name: "config+discovery slash, token bare", configIssuerSlash: true, discoveryIssuerSlash: true},
		{name: "all three slash", configIssuerSlash: true, discoveryIssuerSlash: true, tokenIssuerSlash: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const kid = "test-key"
			signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				t.Fatalf("GenerateKey: %v", err)
			}

			var baseIssuer string
			var discoveryIssuer string
			var signedIDToken string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					writeJSON(t, w, map[string]string{
						"issuer":                 discoveryIssuer,
						"authorization_endpoint": baseIssuer + "/auth",
						"token_endpoint":         baseIssuer + "/token",
						"jwks_uri":               baseIssuer + "/jwks",
					})
				case "/token":
					writeJSON(t, w, map[string]string{"id_token": signedIDToken})
				case "/jwks":
					writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{jwkFromRSA(kid, &signingKey.PublicKey)}})
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			baseIssuer = server.URL

			configIssuer := baseIssuer
			if tc.configIssuerSlash {
				configIssuer = baseIssuer + "/"
			}
			discoveryIssuer = baseIssuer
			if tc.discoveryIssuerSlash {
				discoveryIssuer = baseIssuer + "/"
			}
			tokenIssuer := baseIssuer
			if tc.tokenIssuerSlash {
				tokenIssuer = baseIssuer + "/"
			}

			signedIDToken = signOIDCTestToken(t, signingKey, kid, jwt.MapClaims{
				"iss":   tokenIssuer,
				"aud":   "lit-ledger",
				"sub":   "subject-1",
				"nonce": "nonce-1",
				"email": "user@example.test",
				"name":  "OIDC User",
				"exp":   time.Now().Add(time.Hour).Unix(),
			})

			provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
				IssuerURL: configIssuer,
				ClientID:  "lit-ledger",
			})
			if err != nil {
				t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
			}
			identity, err := provider.Exchange(context.Background(), OIDCExchangeInput{
				Code:         "provider-code",
				CodeVerifier: "verifier",
				RedirectURI:  "http://127.0.0.1/callback",
			})
			if err != nil {
				t.Fatalf("Exchange (config slash=%v, discovery slash=%v, token slash=%v) returned error: %v",
					tc.configIssuerSlash, tc.discoveryIssuerSlash, tc.tokenIssuerSlash, err)
			}
			if identity.Subject != "subject-1" || identity.Nonce != "nonce-1" || identity.Email != "user@example.test" {
				t.Fatalf("identity = %+v, want verified token claims", identity)
			}
		})
	}
}

// TestHTTPClientOIDCProviderToleratesMalformedJWKSKey proves fetchJWKS skips a
// single malformed RSA key (here, an undecodable modulus) and still verifies
// the token with the remaining usable key, rather than failing every login
// when one key in a rotation set is broken.
func TestHTTPClientOIDCProviderToleratesMalformedJWKSKey(t *testing.T) {
	t.Parallel()

	const kid = "good-key"
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	// Listed first so the malformed key is encountered before the usable one:
	// the pre-hardening code returned on this key and never reached the good one.
	malformed := oidcJWK{Kty: "RSA", Kid: "broken", N: "not base64!!", E: "AQAB"}

	var issuer string
	var signedIDToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			writeJSON(t, w, map[string]string{
				"issuer":                 issuer,
				"authorization_endpoint": issuer + "/auth",
				"token_endpoint":         issuer + "/token",
				"jwks_uri":               issuer + "/jwks",
			})
		case "/token":
			writeJSON(t, w, map[string]string{"id_token": signedIDToken})
		case "/jwks":
			writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{malformed, jwkFromRSA(kid, &signingKey.PublicKey)}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	issuer = server.URL

	signedIDToken = signOIDCTestToken(t, signingKey, kid, jwt.MapClaims{
		"iss":   issuer,
		"aud":   "lit-ledger",
		"sub":   "subject-1",
		"nonce": "nonce-1",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: issuer,
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}
	identity, err := provider.Exchange(context.Background(), OIDCExchangeInput{
		Code:         "provider-code",
		CodeVerifier: "verifier",
		RedirectURI:  "http://127.0.0.1/callback",
	})
	if err != nil {
		t.Fatalf("Exchange returned error: %v, want success despite one malformed JWKS key", err)
	}
	if identity.Subject != "subject-1" || identity.Nonce != "nonce-1" {
		t.Fatalf("identity = %+v, want verified token claims", identity)
	}
}

// TestHTTPClientOIDCProviderRejectsJWKSWithNoUsableKeys proves that when every
// RSA key in the JWKS is malformed (so none survives parsing), verification
// fails closed with the terminal "no RSA keys" error rather than skipping
// straight to a silent success.
func TestHTTPClientOIDCProviderRejectsJWKSWithNoUsableKeys(t *testing.T) {
	t.Parallel()

	const kid = "good-key"
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var issuer string
	var signedIDToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			writeJSON(t, w, map[string]string{
				"issuer":                 issuer,
				"authorization_endpoint": issuer + "/auth",
				"token_endpoint":         issuer + "/token",
				"jwks_uri":               issuer + "/jwks",
			})
		case "/token":
			writeJSON(t, w, map[string]string{"id_token": signedIDToken})
		case "/jwks":
			writeJSON(t, w, oidcJWKS{Keys: []oidcJWK{
				{Kty: "RSA", Kid: "broken-undecodable", N: "not base64!!", E: "AQAB"},
				{Kty: "RSA", Kid: "broken-weak", N: encodeModulusBits(1024), E: "AQAB"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	issuer = server.URL

	signedIDToken = signOIDCTestToken(t, signingKey, kid, jwt.MapClaims{
		"iss":   issuer,
		"aud":   "lit-ledger",
		"sub":   "subject-1",
		"nonce": "nonce-1",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})

	provider, err := NewHTTPClientOIDCProvider(HTTPClientOIDCProviderConfig{
		IssuerURL: issuer,
		ClientID:  "lit-ledger",
	})
	if err != nil {
		t.Fatalf("NewHTTPClientOIDCProvider returned error: %v", err)
	}
	if _, err := provider.Exchange(context.Background(), OIDCExchangeInput{
		Code:         "provider-code",
		CodeVerifier: "verifier",
		RedirectURI:  "http://127.0.0.1/callback",
	}); err == nil || !strings.Contains(err.Error(), "no RSA keys") {
		t.Fatalf("Exchange error = %v, want 'no RSA keys' (all JWKS keys malformed)", err)
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("Encode response: %v", err)
	}
}

func signOIDCTestToken(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("SignedString: %v", err)
	}
	return signed
}

func jwkFromRSA(kid string, key *rsa.PublicKey) oidcJWK {
	return oidcJWK{
		Kty: "RSA",
		Kid: kid,
		N:   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
}

// encodeModulusBits builds a base64url modulus string with exactly the given
// bit length (high bit set) so the BitLen()-based modulus-size check can be
// exercised deterministically without generating a real key.
func encodeModulusBits(bits int) string {
	if bits <= 0 {
		return ""
	}
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	return base64.RawURLEncoding.EncodeToString(n.Bytes())
}

// TestRSAPublicKeyFromJWK exercises rsaPublicKeyFromJWK happy path and every
// hardening rejection branch (exponent and modulus). AQAB == 65537 and a
// 2048-bit modulus must be accepted; weak/degenerate inputs must be rejected.
func TestRSAPublicKeyFromJWK(t *testing.T) {
	// AQAB is the standard base64url encoding of exponent 65537.
	const aqab = "AQAB"
	good2048N := encodeModulusBits(minRSAKeyModulusBits)

	tests := []struct {
		name    string
		jwk     oidcJWK
		wantErr string // empty => expect success
	}{
		{
			name: "happy path AQAB 65537 with 2048-bit modulus",
			jwk:  oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: aqab},
		},
		{
			name:    "modulus is not valid base64url",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: "not base64!!", E: aqab},
			wantErr: "decoding oidc jwk modulus",
		},
		{
			name:    "exponent is not valid base64url",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: "not base64!!"},
			wantErr: "decoding oidc jwk exponent",
		},
		{
			name: "exponent too large for int64",
			// 9 bytes => > math.MaxInt64, trips the IsInt64 guard.
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: base64.RawURLEncoding.EncodeToString(new(big.Int).Lsh(big.NewInt(1), 64).Bytes())},
			wantErr: "exponent is too large",
		},
		{
			name:    "exponent below 3",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: base64.RawURLEncoding.EncodeToString(big.NewInt(1).Bytes())},
			wantErr: "exponent is out of range",
		},
		{
			name: "exponent above MaxInt32",
			// MaxInt32+1 is in int64 range (passes IsInt64) but out of [3,MaxInt32].
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(math.MaxInt32) + 1).Bytes())},
			wantErr: "exponent is out of range",
		},
		{
			name:    "exponent even",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: good2048N, E: base64.RawURLEncoding.EncodeToString(big.NewInt(4).Bytes())},
			wantErr: "exponent must be odd",
		},
		{
			name:    "modulus zero",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: base64.RawURLEncoding.EncodeToString(big.NewInt(0).Bytes()), E: aqab},
			wantErr: "modulus is zero or empty",
		},
		{
			name:    "modulus below 2048 bits",
			jwk:     oidcJWK{Kty: "RSA", Kid: "k", N: encodeModulusBits(minRSAKeyModulusBits - 1), E: aqab},
			wantErr: "modulus is too small",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pub, err := rsaPublicKeyFromJWK(tc.jwk)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("rsaPublicKeyFromJWK() error = %v, want nil", err)
				}
				if pub == nil {
					t.Fatal("rsaPublicKeyFromJWK() returned nil key on success")
				}
				if pub.E != 65537 {
					t.Fatalf("public exponent = %d, want 65537", pub.E)
				}
				if pub.N.BitLen() < minRSAKeyModulusBits {
					t.Fatalf("public modulus bitlen = %d, want >= %d", pub.N.BitLen(), minRSAKeyModulusBits)
				}
				return
			}
			if err == nil {
				t.Fatalf("rsaPublicKeyFromJWK() error = nil, want substring %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("rsaPublicKeyFromJWK() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestRSAPublicKeyFromRealWeakKey confirms a genuinely-generated sub-2048-bit
// RSA key is rejected by the modulus floor, mirroring the property a real
// (misconfigured) provider could expose.
func TestRSAPublicKeyFromRealWeakKey(t *testing.T) {
	//#nosec G403 -- test fixture: a deliberately sub-2048-bit key is the input under test for the modulus-too-small rejection path
	weak, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if _, err := rsaPublicKeyFromJWK(jwkFromRSA("weak", &weak.PublicKey)); err == nil || !strings.Contains(err.Error(), "modulus is too small") {
		t.Fatalf("rsaPublicKeyFromJWK(weak) error = %v, want modulus is too small", err)
	}
}
