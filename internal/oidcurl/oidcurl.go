// Package oidcurl centralizes OIDC URL validation and host classification so
// the operator-supplied issuer/redirect URLs handled by internal/config and
// the discovery-document URLs handled by internal/services share one set of
// rules, error reasons, and loopback semantics.
package oidcurl

import (
	"net/netip"
	"net/url"
	"strings"
)

// IsLoopbackHost reports whether host classifies as loopback.
// "localhost" (case-insensitive, trimmed) matches; IP literals are parsed
// with netip and Unmap().IsLoopback() is checked so 127.0.0.0/8, ::1, and
// IPv4-mapped IPv6 loopback (::ffff:127.0.0.1) all return true.
// Callers must pass the unbracketed host form (e.g. url.URL.Hostname());
// bracketed IPv6 literals such as "[::1]" are rejected.
func IsLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

// Reason enumerates why a URL failed OIDC validation.
type Reason int

const (
	// ReasonUnknown is the zero value and indicates an unset reason.
	ReasonUnknown Reason = iota
	// ReasonEmpty indicates the URL was empty after trimming whitespace.
	ReasonEmpty
	// ReasonParse indicates url.Parse returned an error.
	ReasonParse
	// ReasonMissingScheme indicates the parsed URL had no scheme.
	ReasonMissingScheme
	// ReasonMissingHost indicates the parsed URL had no host.
	ReasonMissingHost
	// ReasonHasUserinfo indicates the URL included a userinfo component.
	ReasonHasUserinfo
	// ReasonHasFragment indicates the URL included a fragment component.
	ReasonHasFragment
	// ReasonHasQuery indicates the URL included a query string in a context
	// that disallows queries (Setting with allowQuery=false).
	ReasonHasQuery
	// ReasonInsecureScheme indicates the URL used a scheme other than https
	// and was not an http URL whose host classified as loopback.
	ReasonInsecureScheme
)

// Error is the typed validation error returned by Endpoint and Setting.
// The Reason field is the machine-readable classification; the Error()
// text is a stable phrase that downstream substring assertions match on.
type Error struct {
	Reason Reason
	Cause  error
}

// Error returns the stable validation phrase for the recorded Reason.
// The exact wording is part of the package contract because multiple
// callers (services-layer ValidationError.Detail, config-layer error
// wrapping) substring-match it.
func (e *Error) Error() string {
	switch e.Reason {
	case ReasonEmpty:
		return "must not be empty"
	case ReasonParse:
		if e.Cause != nil {
			return "must be a valid URL: " + e.Cause.Error()
		}
		return "must be a valid URL"
	case ReasonMissingScheme, ReasonMissingHost:
		return "must be a valid URL"
	case ReasonHasUserinfo:
		return "must not include userinfo"
	case ReasonHasFragment:
		return "must not include a fragment"
	case ReasonHasQuery:
		return "must not include a query string"
	case ReasonInsecureScheme:
		return "must use https unless host is loopback"
	default:
		return "is invalid"
	}
}

// Unwrap returns the underlying cause (set for ReasonParse) so errors.Is
// / errors.As reach the wrapped url.Error.
func (e *Error) Unwrap() error {
	return e.Cause
}

// Endpoint validates a URL referenced from an OIDC discovery document
// (authorization_endpoint, token_endpoint, jwks_uri) or used as an issuer URL.
// Rules: parseable; non-empty scheme + host; no userinfo; no fragment;
// scheme==https OR (scheme==http AND IsLoopbackHost(host)). Query strings
// are allowed because provider endpoints frequently carry tenant params.
func Endpoint(rawURL string) (*url.URL, error) {
	return validate(rawURL, true)
}

// Setting validates an operator-supplied OIDC URL (issuer or redirect).
// Same rules as Endpoint but with an extra allowQuery flag — when false,
// the URL must not include a query string (issuer URLs).
func Setting(rawURL string, allowQuery bool) (*url.URL, error) {
	return validate(rawURL, allowQuery)
}

func validate(rawURL string, allowQuery bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, &Error{Reason: ReasonEmpty}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, &Error{Reason: ReasonParse, Cause: err}
	}
	if u.Scheme == "" {
		return nil, &Error{Reason: ReasonMissingScheme}
	}
	if u.Host == "" {
		return nil, &Error{Reason: ReasonMissingHost}
	}
	if u.User != nil {
		return nil, &Error{Reason: ReasonHasUserinfo}
	}
	if u.Fragment != "" {
		return nil, &Error{Reason: ReasonHasFragment}
	}
	if !allowQuery && u.RawQuery != "" {
		return nil, &Error{Reason: ReasonHasQuery}
	}
	switch u.Scheme {
	case "https":
		return u, nil
	case "http":
		if IsLoopbackHost(u.Hostname()) {
			return u, nil
		}
	}
	return nil, &Error{Reason: ReasonInsecureScheme}
}

// NormalizeIssuer trims surrounding whitespace and at most one trailing
// slash. Used symmetrically on the operator-supplied issuer URL and on
// the discovery document's "iss" value before equality comparison.
// This is a documented deviation from OIDC Discovery 1.0 §4.3 strict
// equality that tolerates a single trailing slash on either side.
func NormalizeIssuer(rawIssuer string) string {
	trimmed := strings.TrimSpace(rawIssuer)
	if strings.HasSuffix(trimmed, "/") {
		return trimmed[:len(trimmed)-1]
	}
	return trimmed
}
