package oidcurl

import (
	"errors"
	"testing"
)

func TestIsLoopbackHost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		host string
		want bool
	}{
		{name: "localhost lowercase", host: "localhost", want: true},
		{name: "localhost uppercase", host: "LOCALHOST", want: true},
		{name: "localhost mixed", host: "LocalHost", want: true},
		{name: "localhost padded", host: "  localhost  ", want: true},
		{name: "ipv4 loopback", host: "127.0.0.1", want: true},
		{name: "ipv4 loopback edge", host: "127.255.255.254", want: true},
		{name: "ipv6 loopback", host: "::1", want: true},
		{name: "ipv4-mapped ipv6 loopback", host: "::ffff:127.0.0.1", want: true},
		{name: "ipv4 any", host: "0.0.0.0", want: false},
		{name: "ipv4 link-local metadata", host: "169.254.169.254", want: false},
		{name: "fqdn", host: "example.com", want: false},
		{name: "empty", host: "", want: false},
		{name: "garbage", host: "not-an-ip", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsLoopbackHost(tc.host); got != tc.want {
				t.Fatalf("IsLoopbackHost(%q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

func TestEndpoint_TableDriven(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawURL     string
		wantErr    bool
		wantReason Reason
		wantMsg    string
	}{
		{name: "empty", rawURL: "", wantErr: true, wantReason: ReasonEmpty, wantMsg: "must not be empty"},
		{name: "whitespace only", rawURL: "   ", wantErr: true, wantReason: ReasonEmpty, wantMsg: "must not be empty"},
		{name: "parse error", rawURL: "://bad", wantErr: true, wantReason: ReasonParse, wantMsg: "must be a valid URL"},
		{name: "missing scheme", rawURL: "issuer.example.test", wantErr: true, wantReason: ReasonMissingScheme, wantMsg: "must be a valid URL"},
		{name: "missing host", rawURL: "https://", wantErr: true, wantReason: ReasonMissingHost, wantMsg: "must be a valid URL"},
		{name: "userinfo", rawURL: "https://user:pass@issuer.example.test", wantErr: true, wantReason: ReasonHasUserinfo, wantMsg: "must not include userinfo"},
		{name: "fragment", rawURL: "https://issuer.example.test/cb#frag", wantErr: true, wantReason: ReasonHasFragment, wantMsg: "must not include a fragment"},
		{name: "insecure non-loopback", rawURL: "http://issuer.example.test", wantErr: true, wantReason: ReasonInsecureScheme, wantMsg: "must use https unless host is loopback"},
		{name: "ftp scheme", rawURL: "ftp://issuer.example.test", wantErr: true, wantReason: ReasonInsecureScheme, wantMsg: "must use https unless host is loopback"},
		{name: "valid https", rawURL: "https://issuer.example.test", wantErr: false},
		{name: "valid https trailing slash", rawURL: "https://issuer.example.test/", wantErr: false},
		{name: "valid http loopback ipv4", rawURL: "http://127.0.0.1:5556", wantErr: false},
		{name: "valid http loopback localhost", rawURL: "http://localhost:8080/auth/callback", wantErr: false},
		{name: "valid http loopback ipv6", rawURL: "http://[::1]:5556", wantErr: false},
		{name: "valid https with tenant query allowed", rawURL: "https://issuer.example.test/oauth/authorize?tenant=alpha", wantErr: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Endpoint(tc.rawURL)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Endpoint(%q) error = nil, want %v", tc.rawURL, tc.wantReason)
				}
				var oerr *Error
				if !errors.As(err, &oerr) {
					t.Fatalf("Endpoint(%q) error = %v, want *oidcurl.Error", tc.rawURL, err)
				}
				if oerr.Reason != tc.wantReason {
					t.Fatalf("Endpoint(%q) Reason = %v, want %v", tc.rawURL, oerr.Reason, tc.wantReason)
				}
				if got != nil {
					t.Fatalf("Endpoint(%q) returned non-nil URL on error", tc.rawURL)
				}
				if tc.wantMsg != "" {
					msg := err.Error()
					if msg != tc.wantMsg && !startsWith(msg, tc.wantMsg) {
						t.Fatalf("Endpoint(%q) Error() = %q, want exact or prefix %q", tc.rawURL, msg, tc.wantMsg)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Endpoint(%q) returned unexpected error: %v", tc.rawURL, err)
			}
			if got == nil {
				t.Fatalf("Endpoint(%q) returned nil URL with nil error", tc.rawURL)
			}
		})
	}
}

func TestSetting_TableDriven(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawURL     string
		allowQuery bool
		wantErr    bool
		wantReason Reason
	}{
		{name: "issuer rejects query", rawURL: "https://issuer.example.test?tenant=a", allowQuery: false, wantErr: true, wantReason: ReasonHasQuery},
		{name: "issuer with no query allowQuery=false", rawURL: "https://issuer.example.test", allowQuery: false, wantErr: false},
		{name: "redirect allows query", rawURL: "https://app.example.test/auth/callback?code=stub", allowQuery: true, wantErr: false},
		{name: "redirect no query allowQuery=true", rawURL: "https://app.example.test/auth/callback", allowQuery: true, wantErr: false},
		{name: "userinfo still rejected with allowQuery=true", rawURL: "https://user:pw@app.example.test/cb", allowQuery: true, wantErr: true, wantReason: ReasonHasUserinfo},
		{name: "fragment still rejected with allowQuery=true", rawURL: "https://app.example.test/cb#frag", allowQuery: true, wantErr: true, wantReason: ReasonHasFragment},
		{name: "empty", rawURL: "", allowQuery: true, wantErr: true, wantReason: ReasonEmpty},
		{name: "insecure non-loopback", rawURL: "http://issuer.example.test", allowQuery: false, wantErr: true, wantReason: ReasonInsecureScheme},
		{name: "loopback http allowed", rawURL: "http://127.0.0.1:5556", allowQuery: false, wantErr: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Setting(tc.rawURL, tc.allowQuery)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Setting(%q, %v) error = nil, want %v", tc.rawURL, tc.allowQuery, tc.wantReason)
				}
				var oerr *Error
				if !errors.As(err, &oerr) {
					t.Fatalf("Setting(%q, %v) error = %v, want *oidcurl.Error", tc.rawURL, tc.allowQuery, err)
				}
				if oerr.Reason != tc.wantReason {
					t.Fatalf("Setting(%q, %v) Reason = %v, want %v", tc.rawURL, tc.allowQuery, oerr.Reason, tc.wantReason)
				}
				return
			}
			if err != nil {
				t.Fatalf("Setting(%q, %v) returned unexpected error: %v", tc.rawURL, tc.allowQuery, err)
			}
		})
	}
}

func TestNormalizeIssuer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "whitespace only", in: "   ", want: ""},
		{name: "no slash", in: "https://issuer.example.test", want: "https://issuer.example.test"},
		{name: "single trailing slash", in: "https://issuer.example.test/", want: "https://issuer.example.test"},
		{name: "double trailing slash strips one", in: "https://issuer.example.test//", want: "https://issuer.example.test/"},
		{name: "trims surrounding whitespace", in: "  https://issuer.example.test/  ", want: "https://issuer.example.test"},
		{name: "trims whitespace no slash", in: "  https://issuer.example.test  ", want: "https://issuer.example.test"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := NormalizeIssuer(tc.in); got != tc.want {
				t.Fatalf("NormalizeIssuer(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestError_UnwrapAndReason(t *testing.T) {
	t.Parallel()

	cause := errors.New("parse boom")
	wrapped := &Error{Reason: ReasonParse, Cause: cause}

	var target *Error
	if !errors.As(wrapped, &target) {
		t.Fatalf("errors.As(*Error) failed for %v", wrapped)
	}
	if target.Reason != ReasonParse {
		t.Fatalf("Reason = %v, want %v", target.Reason, ReasonParse)
	}
	if !errors.Is(wrapped, cause) {
		t.Fatalf("errors.Is should unwrap to cause %v", cause)
	}
	if got := wrapped.Error(); got != "must be a valid URL: parse boom" {
		t.Fatalf("Error() = %q, want stable parse phrase", got)
	}

	// Unknown Reason falls through to a sensible default.
	unknown := &Error{Reason: ReasonUnknown}
	if got := unknown.Error(); got != "is invalid" {
		t.Fatalf("Error() unknown = %q, want %q", got, "is invalid")
	}
}

func startsWith(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	return s[:len(prefix)] == prefix
}
