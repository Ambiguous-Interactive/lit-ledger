package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/labstack/echo/v5"
)

const adminTokenHeader = "X-Admin-Token"

// unsafeAdminMiddleware protects high-impact testing endpoints.
//
// If ADMIN_TOKEN is configured, every request must include the same value in
// X-Admin-Token. If no token is configured, only loopback callers are
// allowed to reduce exposure when these endpoints are enabled.
func unsafeAdminMiddleware(cfg *config.Config) echo.MiddlewareFunc {
	expectedToken := strings.TrimSpace(cfg.AdminToken)
	var expectedTokenDigest [sha256.Size]byte
	if expectedToken != "" {
		expectedTokenDigest = sha256.Sum256([]byte(expectedToken))
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if expectedToken != "" {
				rawProvided := c.Request().Header.Get(adminTokenHeader)
				if len(rawProvided) > maxAdminTokenHeaderBytes {
					c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
						"blocked unsafe admin endpoint request due to oversized %q header length=%d limit=%d",
						adminTokenHeader,
						len(rawProvided),
						maxAdminTokenHeaderBytes,
					))
					return c.JSON(http.StatusUnauthorized, ErrorResponse{
						Error: ErrorDetail{
							Code:    http.StatusUnauthorized,
							Message: "unauthorized",
						},
					})
				}

				provided := strings.TrimSpace(rawProvided)
				if !secureStringMatchesDigest(provided, expectedTokenDigest) {
					c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("blocked unsafe admin endpoint request due to missing or invalid %q", adminTokenHeader))
					return c.JSON(http.StatusUnauthorized, ErrorResponse{
						Error: ErrorDetail{
							Code:    http.StatusUnauthorized,
							Message: "unauthorized",
						},
					})
				}
				return next(c)
			}

			// Tokenless mode must remain a strict loopback-only boundary based on
			// the direct remote peer; forwarded headers are ignored by design.
			clientIP, resolutionReason, ok := requestUnsafeAdminClientIP(c.Request(), false, cfg.TrustedProxyCIDRs)
			if ok && isLoopbackAddr(clientIP) {
				return next(c)
			}
			if !ok {
				c.Logger().DebugContext(c.Request().Context(), fmt.Sprintf(
					"unsafe admin tokenless caller IP resolution failed: reason=%q remote_addr=%q",
					resolutionReason,
					strings.TrimSpace(c.Request().RemoteAddr),
				))
			}

			remoteIdentifier := requestRemoteIdentifier(c.Request())
			if ok {
				remoteIdentifier = clientIP.String()
			}
			if remoteIdentifier == "" {
				remoteIdentifier = strings.TrimSpace(c.Request().RemoteAddr)
			}
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("blocked unsafe admin endpoint request from non-loopback caller %q without %q", remoteIdentifier, adminTokenHeader))
			return c.JSON(http.StatusForbidden, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusForbidden,
					Message: "forbidden",
				},
			})
		}
	}
}

func secureStringsEqual(a, b string) bool {
	aDigest := sha256.Sum256([]byte(a))
	bDigest := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(aDigest[:], bDigest[:]) == 1
}

func secureStringMatchesDigest(value string, expectedDigest [sha256.Size]byte) bool {
	valueDigest := sha256.Sum256([]byte(value))
	return subtle.ConstantTimeCompare(valueDigest[:], expectedDigest[:]) == 1
}

func requestRemoteIP(r *http.Request) (netip.Addr, bool) {
	if r == nil {
		return netip.Addr{}, false
	}

	host := requestRemoteIdentifier(r)

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isLoopbackAddr(addr netip.Addr) bool {
	return addr.Unmap().IsLoopback()
}

func requestRemoteIdentifier(r *http.Request) string {
	if r == nil {
		return ""
	}

	host := strings.TrimSpace(r.RemoteAddr)
	if host == "" {
		return ""
	}

	if splitHost, _, err := net.SplitHostPort(host); err == nil {
		return strings.Trim(splitHost, "[]")
	}

	trimmed := strings.Trim(host, "[]")

	// Best-effort normalization for malformed IPv4 host:port strings that fail
	// SplitHostPort (for example missing brackets or parser edge cases).
	if strings.Count(trimmed, ":") == 1 && strings.Contains(trimmed, ".") {
		candidateHost, candidatePort, ok := strings.Cut(trimmed, ":")
		if ok {
			if port, err := strconv.Atoi(candidatePort); err == nil && port > 0 && port <= 65535 {
				return candidateHost
			}
		}
	}

	return trimmed
}

func requestUnsafeAdminClientIP(r *http.Request, trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) (netip.Addr, string, bool) {
	remoteIP, ok := requestRemoteIP(r)
	if !ok {
		return netip.Addr{}, "invalid_remote_addr", false
	}

	rawForwardedFor := r.Header.Get("X-Forwarded-For")
	if len(rawForwardedFor) > maxForwardedHeaderBytes {
		if trustProxyHeaders && isTrustedProxySource(remoteIP, trustedProxyCIDRs) {
			return netip.Addr{}, "forwarded_for_header_too_large", false
		}
		return remoteIP, "remote_addr_ignoring_oversized_forwarded_for", true
	}

	forwardedFor := firstHeaderValue(rawForwardedFor)
	if forwardedFor == "" {
		return remoteIP, "remote_addr", true
	}

	if !trustProxyHeaders {
		return remoteIP, "remote_addr_ignoring_forwarded_for", true
	}
	if !isTrustedProxySource(remoteIP, trustedProxyCIDRs) {
		return remoteIP, "remote_addr_ignoring_forwarded_for_untrusted_proxy_source", true
	}

	forwardedIP, err := netip.ParseAddr(forwardedFor)
	if err != nil {
		return netip.Addr{}, "invalid_forwarded_for_ip", false
	}

	return forwardedIP.Unmap(), "x_forwarded_for", true
}

func isTrustedProxySource(remoteIP netip.Addr, trustedProxyCIDRs []netip.Prefix) bool {
	if !remoteIP.IsValid() {
		return false
	}

	for _, cidr := range trustedProxyCIDRs {
		if cidr.Contains(remoteIP) {
			return true
		}
	}

	return false
}

// rateLimitBucketKey returns a canonical bucket identifier for the
// given client address, designed so equivalent network locations share a
// single rate-limit bucket. Returning the raw IP string (or a port-split
// form) lets a caller alternate between equivalent representations of
// the same host to multiply the allowed attempt rate; this helper
// collapses those families.
//
// Branches:
//
//   - Invalid addr → "" so callers can short-circuit to a less specific
//     fallback (e.g. raw RemoteAddr) without bucketing on a zero value.
//   - addr.Unmap is applied up front so an IPv4-mapped IPv6 literal
//     (`::ffff:127.0.0.1`) collapses onto its plain IPv4 form and
//     shares the bucket of the equivalent IPv4 caller.
//   - addr.IsLoopback → the literal "loopback". 127.0.0.0/8 and ::1
//     name the same host (and post-Unmap include ::ffff:127.0.0.0/8),
//     so an attacker with local access alternating between 127.0.0.1
//     and [::1] (or any 127/8 alias) must NOT get independent buckets
//     during a cooldown.
//   - addr.Is4 → the exact IPv4 string. IPv4 allocations are typically
//     single-host so per-address bucketing matches the real attack
//     surface; collapsing further would penalise innocent neighbors
//     behind CGNAT.
//   - IPv6 (default) → the /64 prefix in canonical form. Standard
//     end-user IPv6 customer allocations are at least a /64 — without
//     prefix bucketing, an attacker holding a single /64 can cycle
//     through 2^64 distinct addresses to bypass a per-IP cooldown.
//     IPv6 zone IDs (`fe80::1%eth0`) are stripped by
//     `netip.PrefixFrom(addr, 64).Masked().String()`, so `fe80::1%eth0`
//     and `fe80::1%eth1` collapse to the same `fe80::/64` bucket. This
//     is the safer choice (more aggressive grouping) but worth knowing
//     for operators reading 429 log lines.
func rateLimitBucketKey(addr netip.Addr) string {
	if !addr.IsValid() {
		return ""
	}
	addr = addr.Unmap()
	if isLoopbackAddr(addr) {
		return "loopback"
	}
	if addr.Is4() {
		return addr.String()
	}
	// netip.PrefixFrom never errors here: addr is post-Unmap IPv6 (the
	// Is4 branch above caught IPv4, and IsValid was checked at entry),
	// so PrefixFrom + Masked is a total function on this branch and the
	// dead error path from the old addr.Prefix(64) form is gone.
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// rateLimitFallbackPrefix tags non-canonical fallback bucket keys so they
// can never look like a parseable IP address. requestRateLimitIdentifier
// emits this prefix when requestUnsafeAdminClientIP cannot resolve a
// usable IP (unparseable RemoteAddr, oversized forwarded-for from a
// trusted proxy) and we have to fall back to the raw remote identifier.
// Without the prefix two malformed RemoteAddr variants would re-bucket
// independently and mirror the original loopback-alternation bypass.
// Operators grepping 429 log lines will see `identifier="unparsed:…"`.
const rateLimitFallbackPrefix = "unparsed:"

// requestRateLimitIdentifier returns the canonical limiter bucket key
// for the request. The happy path resolves an IP via
// requestUnsafeAdminClientIP and routes it through rateLimitBucketKey so
// equivalent representations share one bucket.
//
// When IP resolution fails (unparseable RemoteAddr, oversized
// forwarded-for from a trusted proxy) the helper falls back to the raw
// remote identifier — but prepends rateLimitFallbackPrefix ("unparsed:")
// so the fallback can never look like a parseable IP. Without the
// prefix, two malformed RemoteAddr variants would re-bucket
// independently and mirror the original loopback-alternation bypass.
// Empty input stays empty so the limiter no-ops (rather than bucketing
// every empty-RemoteAddr caller into one shared bucket).
//
// Operators reading 429 log lines should expect three identifier shapes:
//   - canonical: "loopback", "203.0.113.42", "2001:db8::/64"
//   - fallback: "unparsed:<raw>" (resolution failed; same caller is
//     stably bucketed but no longer mirrors any real IP shape)
//   - empty: "" (request was nil / RemoteAddr was empty; limiter no-ops)
func requestRateLimitIdentifier(r *http.Request, trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) string {
	if clientIP, _, ok := requestUnsafeAdminClientIP(r, trustProxyHeaders, trustedProxyCIDRs); ok {
		if key := rateLimitBucketKey(clientIP); key != "" {
			return key
		}
	}
	if r == nil {
		return ""
	}
	if raw := strings.TrimSpace(requestRemoteIdentifier(r)); raw != "" {
		return rateLimitFallbackPrefix + raw
	}
	if raw := strings.TrimSpace(r.RemoteAddr); raw != "" {
		return rateLimitFallbackPrefix + raw
	}
	return ""
}
