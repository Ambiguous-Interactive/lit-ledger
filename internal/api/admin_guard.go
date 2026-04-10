package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/config"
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
		return func(c echo.Context) error {
			if expectedToken != "" {
				rawProvided := c.Request().Header.Get(adminTokenHeader)
				if len(rawProvided) > maxAdminTokenHeaderBytes {
					c.Logger().Warnf(
						"blocked unsafe admin endpoint request due to oversized %s header length=%d limit=%d",
						adminTokenHeader,
						len(rawProvided),
						maxAdminTokenHeaderBytes,
					)
					return c.JSON(http.StatusUnauthorized, ErrorResponse{
						Error: ErrorDetail{
							Code:    http.StatusUnauthorized,
							Message: "unauthorized",
						},
					})
				}

				provided := strings.TrimSpace(rawProvided)
				if !secureStringMatchesDigest(provided, expectedTokenDigest) {
					c.Logger().Warnf("blocked unsafe admin endpoint request due to missing or invalid %s", adminTokenHeader)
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
			if ok && clientIP.IsLoopback() {
				return next(c)
			}
			if !ok {
				c.Logger().Debugf(
					"unsafe admin tokenless caller IP resolution failed: reason=%s remote_addr=%q",
					resolutionReason,
					strings.TrimSpace(c.Request().RemoteAddr),
				)
			}

			remoteIdentifier := requestRemoteIdentifier(c.Request())
			if ok {
				remoteIdentifier = clientIP.String()
			}
			if remoteIdentifier == "" {
				remoteIdentifier = strings.TrimSpace(c.Request().RemoteAddr)
			}
			c.Logger().Warnf("blocked unsafe admin endpoint request from non-loopback caller %q without %s", remoteIdentifier, adminTokenHeader)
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

func requestRateLimitIdentifier(r *http.Request, trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) string {
	if clientIP, _, ok := requestUnsafeAdminClientIP(r, trustProxyHeaders, trustedProxyCIDRs); ok {
		return clientIP.String()
	}

	if identifier := requestRemoteIdentifier(r); identifier != "" {
		return identifier
	}
	if r == nil {
		return ""
	}

	return strings.TrimSpace(r.RemoteAddr)
}
