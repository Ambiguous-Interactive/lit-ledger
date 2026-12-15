package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/labstack/echo/v5"
)

func TestUnsafeAdminMiddlewareAllowsValidToken(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
	req.RemoteAddr = "198.51.100.7:4321"
	req.Header.Set(adminTokenHeader, "expected-token")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	called := false
	h := unsafeAdminMiddleware(&config.Config{AdminToken: "expected-token"})(func(c *echo.Context) error {
		called = true
		return c.NoContent(http.StatusNoContent)
	})

	if err := h(c); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if !called {
		t.Fatal("next handler was not called")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestUnsafeAdminMiddlewareAllowsValidTokenFromLoopback(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set(adminTokenHeader, "expected-token")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	called := false
	h := unsafeAdminMiddleware(&config.Config{AdminToken: "expected-token"})(func(c *echo.Context) error {
		called = true
		return c.NoContent(http.StatusNoContent)
	})

	if err := h(c); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if !called {
		t.Fatal("next handler was not called")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestUnsafeAdminMiddlewareRejectsInvalidToken(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set(adminTokenHeader, "wrong-token")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	h := unsafeAdminMiddleware(&config.Config{AdminToken: "expected-token"})(func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	if err := h(c); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if got := decodeErrorResponseMessage(t, rec); got != "unauthorized" {
		t.Fatalf("error message = %q, want %q", got, "unauthorized")
	}
}

func TestUnsafeAdminMiddlewareRejectsOversizedTokenHeader(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
	req.RemoteAddr = "127.0.0.1:4321"
	req.Header.Set(adminTokenHeader, strings.Repeat("x", maxAdminTokenHeaderBytes+1))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	h := unsafeAdminMiddleware(&config.Config{AdminToken: "expected-token"})(func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	if err := h(c); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if got := decodeErrorResponseMessage(t, rec); got != "unauthorized" {
		t.Fatalf("error message = %q, want %q", got, "unauthorized")
	}
}

func TestUnsafeAdminMiddlewareAllowsLoopbackAddressWithoutToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		remoteAddr string
	}{
		{name: "ipv4 loopback", remoteAddr: "127.0.0.1:4321"},
		{name: "ipv6 loopback", remoteAddr: "[::1]:4321"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
			req.RemoteAddr = tc.remoteAddr
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			called := false
			h := unsafeAdminMiddleware(&config.Config{})(func(c *echo.Context) error {
				called = true
				return c.NoContent(http.StatusNoContent)
			})

			if err := h(c); err != nil {
				t.Fatalf("handler returned error: %v", err)
			}
			if !called {
				t.Fatal("next handler was not called")
			}
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
			}
		})
	}
}

func TestUnsafeAdminMiddlewareRejectsNonLoopbackAddressWithoutToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		remoteAddr string
	}{
		{name: "public ipv4", remoteAddr: "198.51.100.7:4321"},
		{name: "private ipv4", remoteAddr: "10.0.0.9:4321"},
		{name: "link local ipv4", remoteAddr: "169.254.2.10:4321"},
		{name: "private ipv6", remoteAddr: "[fd12::9]:4321"},
		{name: "link local ipv6", remoteAddr: "[fe80::1]:4321"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
			req.RemoteAddr = tc.remoteAddr
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			h := unsafeAdminMiddleware(&config.Config{})(func(c *echo.Context) error {
				return c.NoContent(http.StatusNoContent)
			})

			if err := h(c); err != nil {
				t.Fatalf("handler returned error: %v", err)
			}
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}
			if got := decodeErrorResponseMessage(t, rec); got != "forbidden" {
				t.Fatalf("error message = %q, want %q", got, "forbidden")
			}
		})
	}
}

func TestUnsafeAdminMiddlewareTokenlessIgnoresForwardedFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		cfg            *config.Config
		remoteAddr     string
		xForwardedFor  string
		wantStatus     int
		wantNextCalled bool
	}{
		{
			name:           "trust disabled ignores forwarded header and allows loopback remote",
			cfg:            &config.Config{},
			remoteAddr:     "127.0.0.1:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusNoContent,
			wantNextCalled: true,
		},
		{
			name: "trusted proxy settings do not affect loopback remote allowance",
			cfg: &config.Config{
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			},
			remoteAddr:     "127.0.0.1:4321",
			xForwardedFor:  "198.51.100.1",
			wantStatus:     http.StatusNoContent,
			wantNextCalled: true,
		},
		{
			name: "trusted proxy settings do not allow public remote with forwarded loopback",
			cfg: &config.Config{
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			},
			remoteAddr:     "198.51.100.7:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusForbidden,
			wantNextCalled: false,
		},
		{
			name: "untrusted proxy source ignores forwarded header and allows loopback remote",
			cfg: &config.Config{
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			},
			remoteAddr:     "127.0.0.1:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusNoContent,
			wantNextCalled: true,
		},
		{
			name:           "trust disabled still rejects non-loopback remote even with forwarded loopback",
			cfg:            &config.Config{},
			remoteAddr:     "198.51.100.7:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusForbidden,
			wantNextCalled: false,
		},
		{
			name: "trusted proxy source still rejects non-loopback remote",
			cfg: &config.Config{
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
			},
			remoteAddr:     "198.51.100.7:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusForbidden,
			wantNextCalled: false,
		},
		{
			name: "untrusted proxy source still rejects non-loopback remote",
			cfg: &config.Config{
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			},
			remoteAddr:     "198.51.100.7:4321",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusForbidden,
			wantNextCalled: false,
		},
		{
			name:           "malformed remote addr is rejected even with forwarded loopback",
			cfg:            &config.Config{},
			remoteAddr:     "invalid-remote-address",
			xForwardedFor:  "127.0.0.1",
			wantStatus:     http.StatusForbidden,
			wantNextCalled: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xForwardedFor != "" {
				req.Header.Set("X-Forwarded-For", tc.xForwardedFor)
			}
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			called := false
			h := unsafeAdminMiddleware(tc.cfg)(func(c *echo.Context) error {
				called = true
				return c.NoContent(http.StatusNoContent)
			})

			if err := h(c); err != nil {
				t.Fatalf("handler returned error: %v", err)
			}
			if called != tc.wantNextCalled {
				t.Fatalf("next handler called = %v, want %v", called, tc.wantNextCalled)
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusForbidden {
				if got := decodeErrorResponseMessage(t, rec); got != "forbidden" {
					t.Fatalf("error message = %q, want %q", got, "forbidden")
				}
			}
		})
	}
}

func TestRequestUnsafeAdminClientIPIgnoresUntrustedForwardedFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		remoteAddr        string
		xForwardedFor     string
		trustProxyHeaders bool
		trustedProxyCIDRs []netip.Prefix
		wantIP            string
		wantReason        string
		wantOK            bool
	}{
		{
			name:              "trust disabled falls back to remote addr",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     "198.51.100.9",
			trustProxyHeaders: false,
			wantIP:            "127.0.0.1",
			wantReason:        "remote_addr_ignoring_forwarded_for",
			wantOK:            true,
		},
		{
			name:              "untrusted proxy source falls back to remote addr",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     "198.51.100.9",
			trustProxyHeaders: true,
			trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			wantIP:            "127.0.0.1",
			wantReason:        "remote_addr_ignoring_forwarded_for_untrusted_proxy_source",
			wantOK:            true,
		},
		{
			name:              "trusted proxy still uses forwarded for",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     "198.51.100.9",
			trustProxyHeaders: true,
			trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			wantIP:            "198.51.100.9",
			wantReason:        "x_forwarded_for",
			wantOK:            true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set("X-Forwarded-For", tc.xForwardedFor)

			ip, reason, ok := requestUnsafeAdminClientIP(req, tc.trustProxyHeaders, tc.trustedProxyCIDRs)
			if ok != tc.wantOK {
				t.Fatalf("requestUnsafeAdminClientIP() ok = %v, want %v", ok, tc.wantOK)
			}
			if reason != tc.wantReason {
				t.Fatalf("requestUnsafeAdminClientIP() reason = %q, want %q", reason, tc.wantReason)
			}
			if !ok {
				return
			}
			if ip.String() != tc.wantIP {
				t.Fatalf("requestUnsafeAdminClientIP() ip = %q, want %q", ip.String(), tc.wantIP)
			}
		})
	}
}

func TestRequestUnsafeAdminClientIPOversizedForwardedForHeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		remoteAddr        string
		xForwardedFor     string
		trustProxyHeaders bool
		trustedProxyCIDRs []netip.Prefix
		wantIP            string
		wantReason        string
		wantOK            bool
	}{
		{
			name:              "trusted proxy rejects oversized forwarded header",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     strings.Repeat("x", maxForwardedHeaderBytes+1),
			trustProxyHeaders: true,
			trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			wantReason:        "forwarded_for_header_too_large",
			wantOK:            false,
		},
		{
			name:              "trusted proxy accepts forwarded header at size boundary",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     "198.51.100.77," + strings.Repeat("x", maxForwardedHeaderBytes-len("198.51.100.77,")),
			trustProxyHeaders: true,
			trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			wantIP:            "198.51.100.77",
			wantReason:        "x_forwarded_for",
			wantOK:            true,
		},
		{
			name:              "trust disabled ignores oversized forwarded header",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     strings.Repeat("x", maxForwardedHeaderBytes+1),
			trustProxyHeaders: false,
			wantIP:            "127.0.0.1",
			wantReason:        "remote_addr_ignoring_oversized_forwarded_for",
			wantOK:            true,
		},
		{
			name:              "untrusted proxy source ignores oversized forwarded header",
			remoteAddr:        "127.0.0.1:4321",
			xForwardedFor:     strings.Repeat("x", maxForwardedHeaderBytes+1),
			trustProxyHeaders: true,
			trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			wantIP:            "127.0.0.1",
			wantReason:        "remote_addr_ignoring_oversized_forwarded_for",
			wantOK:            true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set("X-Forwarded-For", tc.xForwardedFor)

			ip, reason, ok := requestUnsafeAdminClientIP(req, tc.trustProxyHeaders, tc.trustedProxyCIDRs)
			if ok != tc.wantOK {
				t.Fatalf("requestUnsafeAdminClientIP() ok = %v, want %v", ok, tc.wantOK)
			}
			if reason != tc.wantReason {
				t.Fatalf("requestUnsafeAdminClientIP() reason = %q, want %q", reason, tc.wantReason)
			}
			if !ok {
				return
			}
			if ip.String() != tc.wantIP {
				t.Fatalf("requestUnsafeAdminClientIP() ip = %q, want %q", ip.String(), tc.wantIP)
			}
		})
	}
}

func TestUnsafeAdminMiddlewareTreatsWhitespaceTokenAsEmpty(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/push/test", nil)
	req.RemoteAddr = "198.51.100.7:4321"
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	h := unsafeAdminMiddleware(&config.Config{AdminToken: "   "})(func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	if err := h(c); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if got := decodeErrorResponseMessage(t, rec); got != "forbidden" {
		t.Fatalf("error message = %q, want %q", got, "forbidden")
	}
}

func TestRequestRemoteIP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		remoteAddr string
		want       string
		wantOK     bool
	}{
		{name: "ipv4 with port", remoteAddr: "127.0.0.1:1234", want: "127.0.0.1", wantOK: true},
		{name: "ipv6 with port", remoteAddr: "[::1]:1234", want: "::1", wantOK: true},
		{name: "ipv6 bracket without port", remoteAddr: "[::1]", want: "::1", wantOK: true},
		{name: "bare ip", remoteAddr: "10.0.0.8", want: "10.0.0.8", wantOK: true},
		{name: "malformed", remoteAddr: "not-an-ip", wantOK: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr

			got, ok := requestRemoteIP(req)
			if ok != tc.wantOK {
				t.Fatalf("requestRemoteIP() ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if got.String() != tc.want {
				t.Fatalf("requestRemoteIP() = %q, want %q", got.String(), tc.want)
			}
		})
	}
}

func TestRequestRemoteIdentifier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		remoteAddr string
		want       string
	}{
		{name: "ipv4 host port", remoteAddr: "198.51.100.7:40001", want: "198.51.100.7"},
		{name: "ipv6 host port", remoteAddr: "[::1]:4444", want: "::1"},
		{name: "ipv6 bracket no port", remoteAddr: "[::1]", want: "::1"},
		{name: "bare ipv4", remoteAddr: "10.0.0.9", want: "10.0.0.9"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			if got := requestRemoteIdentifier(req); got != tc.want {
				t.Fatalf("requestRemoteIdentifier() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRequestRateLimitIdentifier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		remoteAddr        string
		xForwardedFor     string
		trustProxyHeaders bool
		trustedProxyCIDRs []netip.Prefix
		want              string
	}{
		{name: "ipv4 host port", remoteAddr: "198.51.100.7:40001", want: "198.51.100.7"},
		{name: "ipv6 loopback collapses to loopback bucket", remoteAddr: "[::1]:4444", want: "loopback"},
		{name: "ipv4 loopback collapses to loopback bucket", remoteAddr: "127.0.0.1:80", want: "loopback"},
		{name: "ipv4 loopback any 127/8 collapses to loopback bucket", remoteAddr: "127.0.0.5:80", want: "loopback"},
		{name: "ipv4 mapped ipv6 loopback collapses to loopback bucket", remoteAddr: "[::ffff:127.0.0.1]:80", want: "loopback"},
		{name: "ipv6 public buckets to /64", remoteAddr: "[2001:db8::1]:80", want: "2001:db8::/64"},
		{name: "ipv6 public same /64 with different host bits", remoteAddr: "[2001:db8:0:0:1:2:3:4]:80", want: "2001:db8::/64"},
		{name: "ipv6 public different /64 buckets separately", remoteAddr: "[2001:db8:1::1]:80", want: "2001:db8:1::/64"},
		{name: "trusted proxy forwarded caller", remoteAddr: "127.0.0.1:4444", xForwardedFor: "10.0.0.2", trustProxyHeaders: true, trustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, want: "10.0.0.2"},
		{name: "unparseable identifier fallback prefixed", remoteAddr: "unknown-remote", want: "unparsed:unknown-remote"},
		{name: "empty fallback stays empty", remoteAddr: "", want: ""},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xForwardedFor != "" {
				req.Header.Set("X-Forwarded-For", tc.xForwardedFor)
			}
			if got := requestRateLimitIdentifier(req, tc.trustProxyHeaders, tc.trustedProxyCIDRs); got != tc.want {
				t.Fatalf("requestRateLimitIdentifier() = %q, want %q", got, tc.want)
			}
		})
	}

	if got := requestRateLimitIdentifier(nil, false, nil); got != "" {
		t.Fatalf("requestRateLimitIdentifier(nil) = %q, want empty string", got)
	}
}

func TestRateLimitBucketKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		addr netip.Addr
		want string
	}{
		{name: "invalid addr returns empty", addr: netip.Addr{}, want: ""},
		{name: "ipv4 loopback collapses to loopback", addr: netip.MustParseAddr("127.0.0.1"), want: "loopback"},
		{name: "ipv4 loopback any 127/8 collapses to loopback", addr: netip.MustParseAddr("127.99.42.17"), want: "loopback"},
		// 127.255.255.255 is the high end of 127/8 — still loopback per
		// netip.Addr.IsLoopback. Locks the upper boundary so a future
		// regression does not narrow the loopback test to /24 or /16.
		{name: "ipv4 loopback high end of 127/8 collapses to loopback", addr: netip.MustParseAddr("127.255.255.255"), want: "loopback"},
		// 0.0.0.0 is the "unspecified" address, NOT loopback. Locks the
		// boundary against a future regression that confuses 0/8 with
		// 127/8 or with "wildcard" listening.
		{name: "ipv4 unspecified is not loopback", addr: netip.MustParseAddr("0.0.0.0"), want: "0.0.0.0"},
		{name: "ipv6 loopback collapses to loopback", addr: netip.MustParseAddr("::1"), want: "loopback"},
		{name: "ipv4 mapped ipv6 loopback collapses to loopback", addr: netip.MustParseAddr("::ffff:127.0.0.1"), want: "loopback"},
		{name: "public ipv4 returns exact address", addr: netip.MustParseAddr("198.51.100.7"), want: "198.51.100.7"},
		{name: "ipv4 mapped ipv6 public returns exact ipv4", addr: netip.MustParseAddr("::ffff:198.51.100.7"), want: "198.51.100.7"},
		{name: "ipv6 public buckets to /64", addr: netip.MustParseAddr("2001:db8::1"), want: "2001:db8::/64"},
		{name: "ipv6 public same /64 different host bits", addr: netip.MustParseAddr("2001:db8:0:0:1:2:3:4"), want: "2001:db8::/64"},
		{name: "ipv6 public different /64 buckets separately", addr: netip.MustParseAddr("2001:db8:1::1"), want: "2001:db8:1::/64"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := rateLimitBucketKey(tc.addr); got != tc.want {
				t.Fatalf("rateLimitBucketKey(%v) = %q, want %q", tc.addr, got, tc.want)
			}
		})
	}
}

func TestSecureStringsEqual(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{name: "equal strings", a: "expected-token", b: "expected-token", want: true},
		{name: "different strings", a: "expected-token", b: "wrong-token", want: false},
		{name: "different lengths", a: "short", b: "much-longer", want: false},
		{name: "both empty", a: "", b: "", want: true},
		{name: "one empty", a: "", b: "non-empty", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := secureStringsEqual(tc.a, tc.b); got != tc.want {
				t.Fatalf("secureStringsEqual(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func decodeErrorResponseMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var errResp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}

	return errResp.Error.Message
}
