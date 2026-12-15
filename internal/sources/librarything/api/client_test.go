package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testAPIKey = "test-api-key-do-not-log"

func newFixtureClient(srv *httptest.Server, opts ...ClientOption) *Client {
	fixtureOptions := []ClientOption{
		WithHTTPClient(srv.Client()),
		WithRestBase(srv.URL),
		WithRssBase(srv.URL),
	}
	return NewClient(testAPIKey, append(fixtureOptions, opts...)...)
}

func TestFixtureClientDuringPeerShutdown(t *testing.T) {
	t.Parallel()
	peer := httptest.NewServer(http.NotFoundHandler())
	defer peer.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	client := newFixtureClient(srv)
	if _, err := client.GetAuthor(t.Context(), "lewis,c_s"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("GetAuthor warmup: got %v, want ErrUnauthorized", err)
	}

	reused := false
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
		// Close the peer after the request starts, before the transport
		// takes an idle connection from its pool.
		GetConn: func(_ string) { peer.Close() },
		GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused },
	})
	if _, err := client.GetAuthor(ctx, "lewis,c_s"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("GetAuthor during peer shutdown: got %v, want ErrUnauthorized", err)
	}
	if !reused {
		t.Error("peer fixture shutdown closed the warm connection")
	}
}

func TestGetAuthor_Happy(t *testing.T) {
	t.Parallel()
	var sawUA, sawKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUA = r.Header.Get("User-Agent")
		sawKey = r.URL.Query().Get("apikey")
		if r.URL.Query().Get("method") != "librarything.ck.getauthor" {
			t.Errorf("unexpected method: %s", r.URL.Query().Get("method"))
		}
		_, _ = fmt.Fprint(w, `{"author":{"name":"Lewis","works":[{"id":"1"}]}}`)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	resp, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err != nil {
		t.Fatalf("GetAuthor: %v", err)
	}
	if resp == nil || resp.Raw == nil {
		t.Fatalf("expected non-nil raw response, got %+v", resp)
	}
	if sawKey != testAPIKey {
		t.Errorf("server saw apikey %q, want %q", sawKey, testAPIKey)
	}
	if !strings.Contains(sawUA, "lit-ledger/") {
		t.Errorf("missing lit-ledger user-agent: %q", sawUA)
	}
}

func TestGetAuthor_EmptyKeyRejected(t *testing.T) {
	t.Parallel()
	c := NewClient(testAPIKey)
	_, err := c.GetAuthor(context.Background(), "")
	if err == nil {
		t.Fatal("expected empty author-key to error")
	}
}

func TestGetAuthor_Unauthorized(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestGetAuthor_RateLimited(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		status := status
		t.Run(fmt.Sprintf("status-%d", status), func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer srv.Close()

			c := newFixtureClient(srv)
			_, err := c.GetAuthor(context.Background(), "lewis,c_s")
			if !errors.Is(err, ErrRateLimited) {
				t.Errorf("expected ErrRateLimited, got %v", err)
			}
		})
	}
}

func TestGetAuthor_InvalidJSON(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err == nil {
		t.Fatal("expected JSON decode error")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestGetAuthor_500(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestGetAuthor_ContextCancel(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.GetAuthor(ctx, "lewis,c_s")
	if err == nil {
		t.Fatal("expected context-cancel error")
	}
}

const sampleRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:lt="http://www.librarything.com/rss/ns/">
  <channel>
    <title>username's library</title>
    <item>
      <title>Foundation</title>
      <link>https://www.librarything.com/work/1</link>
      <author>Asimov, Isaac</author>
      <isbn>9780553293357</isbn>
      <pubDate>Sat, 01 Jan 2022 00:00:00 GMT</pubDate>
      <description>The Foundation trilogy.</description>
    </item>
    <item>
      <title>Café Noir — ÿ</title>
      <author>Renée Étienne</author>
      <isbn></isbn>
    </item>
  </channel>
</rss>`

func TestFetchUserRSS_Happy(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rss/books/") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("apikey") != "" {
			t.Errorf("RSS call should not carry apikey query arg: %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(sampleRSS))
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	items, err := c.FetchUserRSS(context.Background(), "username")
	if err != nil {
		t.Fatalf("FetchUserRSS: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Title != "Foundation" {
		t.Errorf("item[0].Title = %q", items[0].Title)
	}
	if items[0].ISBN != "9780553293357" {
		t.Errorf("item[0].ISBN = %q", items[0].ISBN)
	}
	if items[0].Author != "Asimov, Isaac" {
		t.Errorf("item[0].Author = %q", items[0].Author)
	}
	if !strings.Contains(items[1].Title, "Café Noir") {
		t.Errorf("unicode title not preserved: %q", items[1].Title)
	}
	if items[1].ISBN != "" {
		t.Errorf("expected empty ISBN for item[1], got %q", items[1].ISBN)
	}
}

func TestFetchUserRSS_EmptyUsername(t *testing.T) {
	t.Parallel()
	c := NewClient(testAPIKey)
	_, err := c.FetchUserRSS(context.Background(), "")
	if err == nil {
		t.Fatal("expected empty username to error")
	}
}

func TestFetchUserRSS_NotFound(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.FetchUserRSS(context.Background(), "nobody")
	if err == nil {
		t.Fatal("expected 404 error")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestFetchUserRSS_RateLimited(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.FetchUserRSS(context.Background(), "user")
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestFetchUserRSS_MalformedXML(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<rss><channel><item>no-close"))
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.FetchUserRSS(context.Background(), "user")
	if err == nil {
		t.Fatal("expected parse error")
	}
}

func TestUserAgentContainsVersion(t *testing.T) {
	t.Parallel()
	var sawUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUA = r.Header.Get("User-Agent")
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	if _, err := c.GetAuthor(context.Background(), "x,y"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sawUA, Version) {
		t.Errorf("user-agent missing Version %q: %q", Version, sawUA)
	}
	if !strings.Contains(sawUA, "github.com/Ambiguous-Interactive/lit-ledger") {
		t.Errorf("user-agent missing repo url: %q", sawUA)
	}
}

// failingTransport is a RoundTripper that always returns a hand-crafted
// *url.Error whose URL embeds a fake apikey query arg. It is used to
// verify sanitizeTransportError strips the URL before surfacing to callers.
type failingTransport struct {
	cause error
}

func (ft *failingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, &url.Error{
		Op:  "Get",
		URL: req.URL.String(),
		Err: ft.cause,
	}
}

func TestGetAuthor_TransportErrorDoesNotLeakAPIKey(t *testing.T) {
	t.Parallel()
	// The hand-crafted *url.Error's URL field embeds the apikey query arg
	// — the same shape http.Client.Do produces for a connection-level
	// failure. If sanitizeTransportError did not strip the URL, the apikey
	// would surface on err.Error().
	cause := errors.New("simulated-dial-error")
	hc := &http.Client{Transport: &failingTransport{cause: cause}}
	c := NewClient(testAPIKey, WithHTTPClient(hc))
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err == nil {
		t.Fatal("expected transport failure")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
	if !strings.Contains(err.Error(), "Get") {
		t.Errorf("expected Op to survive: %v", err)
	}
	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(err, cause) = false; want underlying cause preserved. err=%v", err)
	}
}

func TestGetAuthor_TransportErrorPreservesContextCanceled(t *testing.T) {
	t.Parallel()
	// A real dial that fails because the context is already cancelled is
	// the production shape we care most about: the scheduler cancels
	// long-running ticks, and that cancellation must survive as
	// context.Canceled through the sanitization wrapper.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.GetAuthor(ctx, "lewis,c_s")
	if err == nil {
		t.Fatal("expected error from cancelled context")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled through wrapping; got %v", err)
	}
}

func TestFetchUserRSS_TransportErrorDoesNotLeakAPIKey(t *testing.T) {
	t.Parallel()
	// Even though RSS does not include the apikey in its URL, we still
	// exercise the same sanitizer path so any future endpoint migration
	// that does carry credentials in the URL continues to be safe.
	cause := errors.New("simulated-tls-failure")
	hc := &http.Client{Transport: &failingTransport{cause: cause}}
	c := NewClient(testAPIKey, WithHTTPClient(hc))
	_, err := c.FetchUserRSS(context.Background(), "u")
	if err == nil {
		t.Fatal("expected transport failure")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(err, cause) = false; want underlying cause preserved. err=%v", err)
	}
}

func TestFetchUserRSS_NoAPIKeyInURLOrHeaders(t *testing.T) {
	t.Parallel()
	// Belt-and-braces: the RSS fetch MUST NOT leak the apikey via URL
	// query args or HTTP headers. Asserted independently here so a future
	// accidental regression (e.g., adding an Authorization header at the
	// client level) is caught even if it happens to work functionally.
	var sawQuery string
	var sawAuth, sawLTKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawQuery = strings.ToLower(r.URL.RawQuery)
		sawAuth = r.Header.Get("Authorization")
		sawLTKey = r.Header.Get("X-LibraryThing-Key")
		_, _ = w.Write([]byte(sampleRSS))
	}))
	defer srv.Close()
	c := newFixtureClient(srv)
	if _, err := c.FetchUserRSS(context.Background(), "u"); err != nil {
		t.Fatalf("FetchUserRSS: %v", err)
	}
	if strings.Contains(sawQuery, "apikey") {
		t.Errorf("apikey appeared in RSS query: %q", sawQuery)
	}
	if sawAuth != "" {
		t.Errorf("unexpected Authorization header on RSS call: %q", sawAuth)
	}
	if sawLTKey != "" {
		t.Errorf("unexpected X-LibraryThing-Key header on RSS call: %q", sawLTKey)
	}
}

func TestDoJSON_UnexpectedContentType(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>maintenance</html>"))
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err == nil {
		t.Fatal("expected content-type error")
	}
	if !strings.Contains(err.Error(), "unexpected content-type") {
		t.Errorf("expected sanitized error, got: %v", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestDoJSON_BodyTooLarge(t *testing.T) {
	t.Parallel()
	// Serve ~11 MiB of valid-looking JSON so the read limit trips before
	// json.Unmarshal ever sees the body. The explicit "exceeded limit"
	// error is more actionable than a downstream "unexpected EOF" from
	// the decoder.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		chunk := strings.Repeat("a", 1024)
		// 11 MiB > 10 MiB limit
		for i := 0; i < 11*1024; i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.GetAuthor(context.Background(), "lewis,c_s")
	if err == nil {
		t.Fatal("expected body-size error")
	}
	if !strings.Contains(err.Error(), "exceeded") {
		t.Errorf("expected 'exceeded' in error: %v", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error leaked api key: %v", err)
	}
}

func TestDoRSS_BodyTooLarge(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1024)
		for i := 0; i < 11*1024; i++ {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	_, err := c.FetchUserRSS(context.Background(), "u")
	if err == nil {
		t.Fatal("expected body-size error")
	}
	if !strings.Contains(err.Error(), "exceeded") {
		t.Errorf("expected 'exceeded' in error: %v", err)
	}
}

// TestTLS_Smoke verifies the client works against an httptest TLS server
// (n6). The purpose is a compile-time/runtime smoke on the TLS path, not
// a full certificate-verification exercise.
func TestTLS_Smoke(t *testing.T) {
	t.Parallel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()

	c := newFixtureClient(srv)
	if _, err := c.GetAuthor(context.Background(), "lewis,c_s"); err != nil {
		t.Fatalf("TLS GetAuthor: %v", err)
	}
}

func TestWithUserAgent_Override(t *testing.T) {
	t.Parallel()
	var sawUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUA = r.Header.Get("User-Agent")
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()

	c := newFixtureClient(srv, WithUserAgent("custom/1.0"))
	if _, err := c.GetAuthor(context.Background(), "x,y"); err != nil {
		t.Fatal(err)
	}
	if sawUA != "custom/1.0" {
		t.Errorf("user-agent = %q, want custom/1.0", sawUA)
	}
}
