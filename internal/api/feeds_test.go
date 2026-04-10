package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestRequestBaseURLUsesForwardedHostFirstValue(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public.example, proxy.local")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://public.example"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLFallsBackWhenForwardedHostFirstValueIsEmpty(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "   , proxy.local")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://internal.local"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLUsesForwardedProto(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://public.example"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLIgnoresForwardedHeadersByDefault(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURL(c)
	want := "http://internal.local"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLWithTrustRejectsInvalidForwardedHost(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "bad host value")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://internal.local"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLWithTrustRejectsForwardedHostSpoofDelimiters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		forwardedHost string
	}{
		{name: "userinfo delimiter", forwardedHost: "evil.example@victim.example"},
		{name: "query delimiter", forwardedHost: "victim.example?spoof=true"},
		{name: "fragment delimiter", forwardedHost: "victim.example#spoof"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
			req.Header.Set("X-Forwarded-Host", tc.forwardedHost)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			got := requestBaseURLWithTrust(c, true)
			want := "https://internal.local"
			if got != want {
				t.Fatalf("requestBaseURL() = %q, want %q", got, want)
			}
		})
	}
}

func TestRequestBaseURLWithTrustRejectsPercentEncodedForwardedHost(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public%2eexample")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://internal.local"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLWithTrustIgnoresOversizedForwardedHost(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "https://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", strings.Repeat("a", maxForwardedHeaderBytes+1))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://internal.local"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLWithTrustIgnoresOversizedForwardedProto(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public.example")
	req.Header.Set("X-Forwarded-Proto", strings.Repeat("x", maxForwardedHeaderBytes+1))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "http://public.example"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestRequestBaseURLWithTrustAcceptsBoundarySizedForwardedHeaders(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "http://internal.local/api/feeds/recent.xml", nil)
	req.Header.Set("X-Forwarded-Host", "public.example,"+strings.Repeat("x", maxForwardedHeaderBytes-len("public.example,")))
	req.Header.Set("X-Forwarded-Proto", "https,"+strings.Repeat("x", maxForwardedHeaderBytes-len("https,")))
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	got := requestBaseURLWithTrust(c, true)
	want := "https://public.example"
	if got != want {
		t.Fatalf("requestBaseURL() = %q, want %q", got, want)
	}
}

func TestIsValidForwardedHostRejectsInvalidHostnamesAndPorts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		host string
	}{
		{name: "percent encoded dot", host: "public%2eexample"},
		{name: "newline injection", host: "public.example\nspoofed"},
		{name: "null byte injection", host: "public.example\x00spoofed"},
		{name: "trailing dot", host: "public.example."},
		{name: "invalid label char", host: "pub_lic.example"},
		{name: "starts with hyphen", host: "-public.example"},
		{name: "ends with hyphen", host: "public-.example"},
		{name: "zero port", host: "public.example:0"},
		{name: "port too large", host: "public.example:65536"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if isValidForwardedHost(tc.host) {
				t.Fatalf("isValidForwardedHost(%q) = true, want false", tc.host)
			}
		})
	}
}

func TestIsValidForwardedHostAcceptsIPv6Literal(t *testing.T) {
	t.Parallel()

	if !isValidForwardedHost("[::1]:8443") {
		t.Fatal("isValidForwardedHost([::1]:8443) = false, want true")
	}
}

func TestIsValidForwardedHostAcceptsDNSNameAndPort(t *testing.T) {
	t.Parallel()

	if !isValidForwardedHost("localhost") {
		t.Fatal("isValidForwardedHost(localhost) = false, want true")
	}

	if !isValidForwardedHost("public.example:443") {
		t.Fatal("isValidForwardedHost(public.example:443) = false, want true")
	}
}
