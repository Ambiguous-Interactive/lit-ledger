package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	codeTTL         = time.Minute
	idTokenTTL      = 5 * time.Minute
	maxFormBytes    = 64 << 10
	minVerifierSize = 43
	maxVerifierSize = 128
)

// issuerConfig describes the one client and the one user the issuer serves.
type issuerConfig struct {
	IssuerURL    string
	ClientID     string
	RedirectURIs []string
	Subject      string
	Email        string
	Name         string
}

func (c issuerConfig) validate() error {
	issuer, err := url.Parse(c.IssuerURL)
	if err != nil || (issuer.Scheme != "http" && issuer.Scheme != "https") || issuer.Host == "" ||
		issuer.RawQuery != "" || issuer.Fragment != "" || strings.HasSuffix(c.IssuerURL, "/") {
		return errors.New("issuer must be an http(s) URL without a trailing slash, query, or fragment")
	}
	if c.ClientID == "" || c.Subject == "" || c.Email == "" {
		return errors.New("client ID, subject, and email must not be empty")
	}
	if len(c.RedirectURIs) == 0 {
		return errors.New("at least one redirect URI is required")
	}
	for _, redirectURI := range c.RedirectURIs {
		parsed, err := url.Parse(redirectURI)
		if err != nil || parsed.Scheme == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return fmt.Errorf("redirect URI %q must be absolute, without a query or fragment", redirectURI)
		}
	}
	return nil
}

// authorizationGrant is what an issued code stands for until it is redeemed.
type authorizationGrant struct {
	redirectURI   string
	nonce         string
	codeChallenge string
	expiresAt     time.Time
}

// issuer is an OpenID Connect provider for end-to-end tests. It signs in
// one fixed user after a button press, so it must never face a real network.
type issuer struct {
	cfg    issuerConfig
	key    *rsa.PrivateKey
	keyID  string
	logger *slog.Logger

	mu     sync.Mutex
	grants map[string]authorizationGrant
}

func newIssuer(cfg issuerConfig, logger *slog.Logger) (*issuer, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generating signing key: %w", err)
	}
	keyID, err := randomToken(9)
	if err != nil {
		return nil, err
	}
	return &issuer{
		cfg:    cfg,
		key:    key,
		keyID:  keyID,
		logger: logger,
		grants: map[string]authorizationGrant{},
	}, nil
}

func (s *issuer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("GET /jwks", s.jwks)
	mux.HandleFunc("GET /authorize", s.showConsent)
	mux.HandleFunc("POST /authorize", s.approve)
	mux.HandleFunc("POST /token", s.token)
	return mux
}

func (s *issuer) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                s.cfg.IssuerURL,
		"authorization_endpoint":                s.cfg.IssuerURL + "/authorize",
		"token_endpoint":                        s.cfg.IssuerURL + "/token",
		"jwks_uri":                              s.cfg.IssuerURL + "/jwks",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"openid", "profile", "email"},
	})
}

func (s *issuer) jwks(w http.ResponseWriter, _ *http.Request) {
	publicKey := s.key.PublicKey
	writeJSON(w, http.StatusOK, map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": s.keyID,
			"n":   base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(publicKey.E)).Bytes()),
		}},
	})
}

// authorizationRequest holds the parameters that the consent form carries
// from GET /authorize to POST /authorize.
type authorizationRequest struct {
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
}

func readAuthorizationRequest(values url.Values) authorizationRequest {
	return authorizationRequest{
		ClientID:            values.Get("client_id"),
		RedirectURI:         values.Get("redirect_uri"),
		ResponseType:        values.Get("response_type"),
		Scope:               values.Get("scope"),
		State:               values.Get("state"),
		Nonce:               values.Get("nonce"),
		CodeChallenge:       values.Get("code_challenge"),
		CodeChallengeMethod: values.Get("code_challenge_method"),
	}
}

// check rejects requests a real provider would refuse. The issuer never
// redirects a refused request, so an unregistered redirect URI cannot
// receive anything.
func (s *issuer) check(req authorizationRequest) error {
	switch {
	case req.ClientID != s.cfg.ClientID:
		return errors.New("unknown client_id")
	case !slices.Contains(s.cfg.RedirectURIs, req.RedirectURI):
		return errors.New("redirect_uri is not registered for this client")
	case req.ResponseType != "code":
		return errors.New("response_type must be code")
	case !slices.Contains(strings.Fields(req.Scope), "openid"):
		return errors.New("scope must include openid")
	case req.State == "" || req.Nonce == "":
		return errors.New("state and nonce are required")
	case req.CodeChallengeMethod != "S256" || req.CodeChallenge == "":
		return errors.New("PKCE with code_challenge_method S256 is required")
	}
	return nil
}

var consentPage = template.Must(template.New("consent").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Test issuer sign-in</title>
<style>
body { font-family: system-ui, sans-serif; margin: 0; padding: 2rem 1.25rem; background: #f6f4ef; color: #1f1d1a; }
main { max-width: 26rem; margin: 0 auto; }
p { line-height: 1.5; }
button { width: 100%; min-height: 3rem; font-size: 1.125rem; border: 0; border-radius: 0.5rem; background: #1f4d3a; color: #fff; }
</style>
</head>
<body>
<main>
<h1>Test issuer</h1>
<p>This issuer exists for automated tests. Continue as <strong>{{.Name}}</strong> ({{.Email}}).</p>
<form method="post" action="/authorize">
{{range $name, $value := .Fields}}<input type="hidden" name="{{$name}}" value="{{$value}}">
{{end}}<button type="submit" id="sign-in">Sign in</button>
</form>
</main>
</body>
</html>
`))

func (s *issuer) showConsent(w http.ResponseWriter, r *http.Request) {
	req := readAuthorizationRequest(r.URL.Query())
	if err := s.check(req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	err := consentPage.Execute(w, map[string]any{
		"Name":  s.cfg.Name,
		"Email": s.cfg.Email,
		"Fields": map[string]string{
			"client_id":             req.ClientID,
			"redirect_uri":          req.RedirectURI,
			"response_type":         req.ResponseType,
			"scope":                 req.Scope,
			"state":                 req.State,
			"nonce":                 req.Nonce,
			"code_challenge":        req.CodeChallenge,
			"code_challenge_method": req.CodeChallengeMethod,
		},
	})
	if err != nil {
		s.logger.Error("rendering consent page", "error", err)
	}
}

func (s *issuer) approve(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "the form could not be read")
		return
	}
	req := readAuthorizationRequest(r.PostForm)
	if err := s.check(req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	code, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not issue a code")
		return
	}
	s.mu.Lock()
	s.grants[code] = authorizationGrant{
		redirectURI:   req.RedirectURI,
		nonce:         req.Nonce,
		codeChallenge: req.CodeChallenge,
		expiresAt:     time.Now().Add(codeTTL),
	}
	s.mu.Unlock()
	// Registered redirect URIs carry no query, so appending one is exact
	// for both https callbacks and private-use schemes.
	location := req.RedirectURI + "?" + url.Values{"code": {code}, "state": {req.State}}.Encode()
	s.logger.Info("issued authorization code", "redirect_uri", req.RedirectURI)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, location, http.StatusFound)
}

func (s *issuer) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "the form could not be read")
		return
	}
	form := r.PostForm
	if form.Get("grant_type") != "authorization_code" {
		writeError(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code")
		return
	}
	clientID := form.Get("client_id")
	if user, _, ok := r.BasicAuth(); ok {
		clientID = user
	}
	if clientID != s.cfg.ClientID {
		writeError(w, http.StatusUnauthorized, "invalid_client", "unknown client_id")
		return
	}
	// A code is spent by its first redemption attempt, as RFC 6749
	// section 4.1.2 requires, so a failed attempt cannot be retried.
	code := form.Get("code")
	s.mu.Lock()
	grant, found := s.grants[code]
	delete(s.grants, code)
	s.mu.Unlock()
	if !found || !time.Now().Before(grant.expiresAt) {
		writeError(w, http.StatusBadRequest, "invalid_grant", "the code is unknown, used, or expired")
		return
	}
	if form.Get("redirect_uri") != grant.redirectURI {
		writeError(w, http.StatusBadRequest, "invalid_grant", "redirect_uri does not match the authorization request")
		return
	}
	if !pkceMatches(form.Get("code_verifier"), grant.codeChallenge) {
		writeError(w, http.StatusBadRequest, "invalid_grant", "code_verifier does not match the code challenge")
		return
	}
	idToken, err := s.signIDToken(grant.nonce)
	if err != nil {
		s.logger.Error("signing id_token", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not sign the id_token")
		return
	}
	accessToken, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not issue an access token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   int(idTokenTTL.Seconds()),
		"id_token":     idToken,
	})
}

func (s *issuer) signIDToken(nonce string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":            s.cfg.IssuerURL,
		"sub":            s.cfg.Subject,
		"aud":            s.cfg.ClientID,
		"iat":            now.Unix(),
		"exp":            now.Add(idTokenTTL).Unix(),
		"nonce":          nonce,
		"email":          s.cfg.Email,
		"email_verified": true,
		"name":           s.cfg.Name,
	})
	token.Header["kid"] = s.keyID
	return token.SignedString(s.key)
}

// pkceMatches checks an RFC 7636 S256 code verifier against its challenge.
func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < minVerifierSize || len(verifier) > maxVerifierSize {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) == 1
}

func randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("reading random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}
