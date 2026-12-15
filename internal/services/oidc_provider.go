package services

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/oidcurl"
)

const oidcProviderHTTPTimeout = 10 * time.Second

// HTTPClientOIDCProviderConfig configures an HTTP-backed OIDC provider.
type HTTPClientOIDCProviderConfig struct {
	IssuerURL    string
	ClientID     string
	ClientSecret string
	Scopes       []string
	HTTPClient   *http.Client
	// Logger receives diagnostics for non-fatal provider conditions (e.g. a
	// malformed JWKS key that is skipped). Defaults to a no-op logger.
	Logger *slog.Logger
}

// HTTPClientOIDCProvider performs OIDC discovery, auth URL construction, token
// exchange, and ID-token verification.
type HTTPClientOIDCProvider struct {
	issuerURL    string
	clientID     string
	clientSecret string
	scopes       []string
	httpClient   *http.Client
	logger       *slog.Logger
}

// NewHTTPClientOIDCProvider returns an HTTP-backed OIDC provider.
func NewHTTPClientOIDCProvider(cfg HTTPClientOIDCProviderConfig) (*HTTPClientOIDCProvider, error) {
	issuerURL := oidcurl.NormalizeIssuer(cfg.IssuerURL)
	clientID := strings.TrimSpace(cfg.ClientID)
	if issuerURL == "" {
		return nil, &ValidationError{Field: "issuerUrl", Message: "must not be empty"}
	}
	if clientID == "" {
		return nil, &ValidationError{Field: "clientId", Message: "must not be empty"}
	}
	// Use Setting (allowQuery=false) — operator-supplied issuer URLs must
	// not include a query string. Discovery-document endpoint URLs
	// (authorization_endpoint, token_endpoint, jwks_uri) still go
	// through Endpoint because providers legitimately attach tenant
	// params there.
	if _, err := oidcurl.Setting(issuerURL, false); err != nil {
		// Inline literal returns preserve rule 15 (Message must be string literal).
		var oerr *oidcurl.Error
		_ = errors.As(err, &oerr)
		if oerr == nil {
			return nil, &ValidationError{Field: "issuerUrl", Message: "is invalid", Detail: err.Error()}
		}
		switch oerr.Reason {
		case oidcurl.ReasonEmpty:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must not be empty", Detail: err.Error()}
		case oidcurl.ReasonHasUserinfo:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must not include userinfo", Detail: err.Error()}
		case oidcurl.ReasonHasFragment:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must not include a fragment", Detail: err.Error()}
		case oidcurl.ReasonHasQuery:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must not include a query string", Detail: err.Error()}
		case oidcurl.ReasonInsecureScheme:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must use https unless host is loopback", Detail: err.Error()}
		default:
			return nil, &ValidationError{Field: "issuerUrl", Message: "must be a valid URL", Detail: err.Error()}
		}
	}
	scopes := cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: oidcProviderHTTPTimeout}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = discardLogger()
	}
	return &HTTPClientOIDCProvider{
		issuerURL:    issuerURL,
		clientID:     clientID,
		clientSecret: strings.TrimSpace(cfg.ClientSecret),
		scopes:       scopes,
		httpClient:   httpClient,
		logger:       logger,
	}, nil
}

// AuthCodeURL returns the provider authorization URL for an auth-code + PKCE
// flow.
func (p *HTTPClientOIDCProvider) AuthCodeURL(ctx context.Context, state, nonce, codeChallenge, redirectURI string) (string, error) {
	discovery, err := p.discovery(ctx)
	if err != nil {
		return "", err
	}
	// discovery() already normalized + validated this endpoint; re-validate
	// here as defense-in-depth and use the returned *url.URL directly for
	// query attachment.
	authURL, err := validateOIDCDiscoveryURL(discovery.AuthorizationEndpoint, "oidc authorization endpoint")
	if err != nil {
		return "", err
	}
	query := authURL.Query()
	query.Set("response_type", "code")
	query.Set("client_id", p.clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("scope", strings.Join(p.scopes, " "))
	query.Set("state", state)
	query.Set("nonce", nonce)
	query.Set("code_challenge", codeChallenge)
	query.Set("code_challenge_method", "S256")
	authURL.RawQuery = query.Encode()
	return authURL.String(), nil
}

// Exchange exchanges an authorization code and verifies the returned ID token.
func (p *HTTPClientOIDCProvider) Exchange(ctx context.Context, input OIDCExchangeInput) (OIDCProviderIdentity, error) {
	discovery, err := p.discovery(ctx)
	if err != nil {
		return OIDCProviderIdentity{}, err
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", input.Code)
	form.Set("redirect_uri", input.RedirectURI)
	form.Set("code_verifier", input.CodeVerifier)
	if p.clientSecret == "" {
		form.Set("client_id", p.clientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, discovery.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return OIDCProviderIdentity{}, fmt.Errorf("creating oidc token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if p.clientSecret != "" {
		req.SetBasicAuth(p.clientID, p.clientSecret)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return OIDCProviderIdentity{}, fmt.Errorf("posting oidc token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return OIDCProviderIdentity{}, fmt.Errorf("oidc token endpoint returned status %d", resp.StatusCode)
	}
	var token oidcTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&token); err != nil {
		return OIDCProviderIdentity{}, fmt.Errorf("decoding oidc token response: %w", err)
	}
	if strings.TrimSpace(token.IDToken) == "" {
		return OIDCProviderIdentity{}, fmt.Errorf("oidc token response missing id_token")
	}
	return p.verifyIDToken(ctx, discovery, token, input.Invitation)
}

func (p *HTTPClientOIDCProvider) discovery(ctx context.Context) (oidcDiscoveryDocument, error) {
	discoveryURL := p.issuerURL + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return oidcDiscoveryDocument{}, fmt.Errorf("creating oidc discovery request: %w", err)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return oidcDiscoveryDocument{}, fmt.Errorf("fetching oidc discovery: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return oidcDiscoveryDocument{}, fmt.Errorf("oidc discovery returned status %d", resp.StatusCode)
	}
	var doc oidcDiscoveryDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return oidcDiscoveryDocument{}, fmt.Errorf("decoding oidc discovery: %w", err)
	}
	if oidcurl.NormalizeIssuer(doc.Issuer) != p.issuerURL {
		return oidcDiscoveryDocument{}, fmt.Errorf("oidc discovery issuer mismatch")
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return oidcDiscoveryDocument{}, fmt.Errorf("oidc discovery document missing required endpoints")
	}
	authz, err := validateOIDCDiscoveryURL(doc.AuthorizationEndpoint, "oidc authorization endpoint")
	if err != nil {
		return oidcDiscoveryDocument{}, err
	}
	tokenEndpoint, err := validateOIDCDiscoveryURL(doc.TokenEndpoint, "oidc token endpoint")
	if err != nil {
		return oidcDiscoveryDocument{}, err
	}
	jwksURI, err := validateOIDCDiscoveryURL(doc.JWKSURI, "oidc jwks uri")
	if err != nil {
		return oidcDiscoveryDocument{}, err
	}
	// Store the validator's normalized form so "validated == used": oidcurl
	// trims (and otherwise normalizes) the URL, so reassigning here keeps
	// leading/trailing whitespace (or any other normalization) in the
	// provider's discovery document from diverging at url.Parse /
	// http.NewRequestWithContext time. Using .String() is safe because these
	// are endpoints WE call (not OAuth redirect_uri exact-match values), and
	// http.NewRequestWithContext parses them anyway.
	doc.AuthorizationEndpoint = authz.String()
	doc.TokenEndpoint = tokenEndpoint.String()
	doc.JWKSURI = jwksURI.String()
	return doc, nil
}

func (p *HTTPClientOIDCProvider) verifyIDToken(ctx context.Context, discovery oidcDiscoveryDocument, token oidcTokenResponse, invitation bool) (OIDCProviderIdentity, error) {
	keys, err := p.fetchJWKS(ctx, discovery.JWKSURI)
	if err != nil {
		return OIDCProviderIdentity{}, err
	}
	claims := jwt.MapClaims{}
	// Deliberately omit jwt.WithIssuer: the upstream parser's issuer check
	// is byte-exact, but we tolerate a single trailing slash on either side
	// (rule 39's documented Discovery 1.0 §4.3 deviation, mirrored in
	// p.discovery). Performing the iss comparison ourselves via
	// oidcurl.NormalizeIssuer keeps discovery and token verification on
	// the same policy; otherwise a provider whose discovery doc round-trips
	// would mint id_tokens the verifier rejects with no operator remedy.
	// Empty-iss safety invariant: a missing, nil, or non-string iss claim
	// flows through claims["iss"].(string) as "", oidcurl.NormalizeIssuer("")
	// returns "", and p.issuerURL is non-empty (constructor guard above), so
	// the != comparison below always rejects — never widen this chain.
	parser := jwt.NewParser(
		jwt.WithAudience(p.clientID),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(time.Minute),
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512"}),
	)
	_, err = parser.ParseWithClaims(token.IDToken, claims, func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		key, ok := keys[kid]
		if !ok {
			return nil, fmt.Errorf("oidc jwks key %q not found", kid)
		}
		return key, nil
	})
	if err != nil {
		return OIDCProviderIdentity{}, fmt.Errorf("verifying oidc id_token: %w: %w", ErrUnauthenticated, err)
	}
	issClaim, _ := claims["iss"].(string)
	if oidcurl.NormalizeIssuer(issClaim) != p.issuerURL {
		return OIDCProviderIdentity{}, fmt.Errorf("oidc id_token issuer mismatch: %w", ErrUnauthenticated)
	}
	if invitation {
		audience, err := claims.GetAudience()
		authorizedParty, hasAuthorizedParty := claims["azp"]
		if err != nil || len(audience) != 1 || audience[0] != p.clientID ||
			(hasAuthorizedParty && authorizedParty != p.clientID) {
			return OIDCProviderIdentity{}, fmt.Errorf("oidc invitation requires the configured client audience: %w", ErrUnauthenticated)
		}
	}
	subject, _ := claims["sub"].(string)
	nonce, _ := claims["nonce"].(string)
	email, _ := claims["email"].(string)
	emailVerification, hasEmailVerification := claims["email_verified"]
	emailVerified, _ := emailVerification.(bool)
	name, _ := claims["name"].(string)
	if name == "" {
		name, _ = claims["preferred_username"].(string)
	}
	identity := OIDCProviderIdentity{
		Issuer:        p.issuerURL,
		Subject:       subject,
		Email:         email,
		EmailVerified: emailVerified,
		DisplayName:   name,
		Nonce:         nonce,
	}
	if invitation && (!hasEmailVerification || (emailVerified && email == "")) &&
		discovery.UserInfoEndpoint != "" && strings.EqualFold(token.TokenType, "bearer") && token.AccessToken != "" {
		if err := p.loadInvitationUserInfo(ctx, discovery.UserInfoEndpoint, token.AccessToken, &identity); err != nil {
			return OIDCProviderIdentity{}, err
		}
	}
	return identity, nil
}

func (p *HTTPClientOIDCProvider) loadInvitationUserInfo(ctx context.Context, endpoint, accessToken string, identity *OIDCProviderIdentity) error {
	parsed, err := validateOIDCDiscoveryURL(endpoint, "oidc userinfo endpoint")
	if err != nil {
		return err
	}
	if parsed.Scheme != "https" {
		issuer, err := url.Parse(p.issuerURL)
		if err != nil || issuer.Scheme != parsed.Scheme || issuer.Host != parsed.Host {
			return errors.New("oidc userinfo endpoint must use https or share the loopback issuer origin")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return fmt.Errorf("creating oidc userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	// Keep the provider access token on the discovered endpoint.
	client := *p.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetching oidc userinfo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("oidc userinfo returned status %d", resp.StatusCode)
	}
	var claims struct {
		Subject       string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&claims); err != nil {
		return fmt.Errorf("decoding oidc userinfo: %w", err)
	}
	if claims.Subject == "" || claims.Subject != identity.Subject ||
		(identity.Email != "" && !strings.EqualFold(identity.Email, claims.Email)) {
		return fmt.Errorf("oidc userinfo does not match id_token claims: %w", ErrUnauthenticated)
	}
	identity.Email = claims.Email
	identity.EmailVerified = claims.EmailVerified
	return nil
}

func (p *HTTPClientOIDCProvider) fetchJWKS(ctx context.Context, jwksURI string) (map[string]*rsa.PublicKey, error) {
	// Use the validator's normalized URL so fetchJWKS keeps the
	// "validated == used" guarantee even if a future caller passes a raw
	// jwksURI rather than a pre-normalized one.
	parsed, err := validateOIDCDiscoveryURL(jwksURI, "oidc jwks uri")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("creating oidc jwks request: %w", err)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching oidc jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("oidc jwks returned status %d", resp.StatusCode)
	}
	var jwks oidcJWKS
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return nil, fmt.Errorf("decoding oidc jwks: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, key := range jwks.Keys {
		if key.Kty != "RSA" {
			continue
		}
		publicKey, err := rsaPublicKeyFromJWK(key)
		if err != nil {
			// A single malformed RSA key must not abort every login: skip
			// it and keep any other usable keys. Only zero usable RSA keys
			// is terminal (handled below).
			p.logger.Warn("oidc_provider: discarding malformed jwks key", slog.String("kid", key.Kid), slog.Any("err", err))
			continue
		}
		keys[key.Kid] = publicKey
	}
	if len(keys) == 0 {
		return nil, errors.New("oidc jwks contained no RSA keys")
	}
	return keys, nil
}

// minRSAKeyModulusBits is the minimum accepted RSA modulus size for OIDC
// id_token signing keys. 2048 is the modern minimum for RS256/384/512 and every
// conformant OIDC provider satisfies it, so a smaller modulus signals a
// degenerate or cryptographically weak key that must be rejected.
const minRSAKeyModulusBits = 2048

func rsaPublicKeyFromJWK(key oidcJWK) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(key.N)
	if err != nil {
		return nil, fmt.Errorf("decoding oidc jwk modulus: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(key.E)
	if err != nil {
		return nil, fmt.Errorf("decoding oidc jwk exponent: %w", err)
	}
	// Decode the exponent through big.Int to avoid the silent truncation a
	// direct .Int64()->int conversion suffers for exponents encoded in more
	// than 8 bytes. An RSA public exponent must be an odd integer >= 3; the
	// MaxInt32 cap keeps the int(v) conversion portable on 32-bit builds and
	// is far above any real-world exponent (e.g. 65537).
	e := new(big.Int).SetBytes(eBytes)
	if !e.IsInt64() {
		return nil, fmt.Errorf("oidc jwk exponent is too large")
	}
	v := e.Int64()
	if v < 3 || v > math.MaxInt32 {
		return nil, fmt.Errorf("oidc jwk exponent is out of range")
	}
	if v%2 == 0 {
		return nil, fmt.Errorf("oidc jwk exponent must be odd")
	}
	// Validate the modulus symmetrically with the exponent: a zero/empty
	// modulus is degenerate, and a sub-2048-bit modulus is cryptographically
	// weak. fetchJWKS logs+skips a rejected key and only fails login if zero
	// usable keys remain, so a single weak key cannot poison the set.
	n := new(big.Int).SetBytes(nBytes)
	if n.Sign() <= 0 {
		return nil, fmt.Errorf("oidc jwk modulus is zero or empty")
	}
	if n.BitLen() < minRSAKeyModulusBits {
		return nil, fmt.Errorf("oidc jwk modulus is too small")
	}
	return &rsa.PublicKey{
		N: n,
		E: int(v),
	}, nil
}

// validateOIDCDiscoveryURL validates a discovery-document endpoint via
// oidcurl.Endpoint and returns the NORMALIZED *url.URL so callers use the
// validated representation rather than the raw field. oidcurl.Endpoint
// strings.TrimSpace-es internally; returning its parsed URL closes the
// validate-trim/use-raw gap (a caller that validated a trimmed copy but
// then re-used the raw, possibly whitespace-padded, field at url.Parse /
// http.NewRequestWithContext time). The error is wrapped with the
// caller-facing "<name>" prefix so existing substring assertions in
// oidc_provider_test.go (e.g. "oidc token endpoint must use https") keep
// holding; the typed Error.Error() text is byte-stable so the resulting
// composite message is also stable.
func validateOIDCDiscoveryURL(rawURL, name string) (*url.URL, error) {
	parsed, err := oidcurl.Endpoint(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%s %s", name, err.Error())
	}
	return parsed, nil
}

type oidcDiscoveryDocument struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	UserInfoEndpoint      string `json:"userinfo_endpoint"`
}

type oidcTokenResponse struct {
	IDToken     string `json:"id_token"`
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

type oidcJWKS struct {
	Keys []oidcJWK `json:"keys"`
}

type oidcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}
