package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOPDSNotModifiedReadsEveryHeaderLine(t *testing.T) {
	t.Parallel()
	const etag = `"2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"`
	modified := time.UnixMilli(1700000000000)
	request := func(headers [][2]string) *http.Request {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/opds", nil)
		for _, header := range headers {
			req.Header.Add(header[0], header[1])
		}
		return req
	}
	for _, tc := range []struct {
		name    string
		headers [][2]string
		want    bool
	}{
		{
			name:    "second If-None-Match line matches",
			headers: [][2]string{{"If-None-Match", `"deadbeef"`}, {"If-None-Match", etag}},
			want:    true,
		},
		{
			name:    "no If-None-Match line matches",
			headers: [][2]string{{"If-None-Match", `"deadbeef"`}, {"If-None-Match", `"beef"`}},
			want:    false,
		},
		{
			name:    "quoted wildcard inside one opaque tag never matches",
			headers: [][2]string{{"If-None-Match", `"a,*,` + etag[1:]}},
			want:    false,
		},
		{
			name:    "backslash does not terminate the first tag of a list",
			headers: [][2]string{{"If-None-Match", "\"a\\\"," + etag}},
			want:    true,
		},
		{
			name:    "If-Modified-Since at the truncated timestamp",
			headers: [][2]string{{"If-Modified-Since", "Tue, 14 Nov 2023 22:13:20 GMT"}},
			want:    true,
		},
		{
			name:    "If-None-Match precedence over a stale If-Modified-Since",
			headers: [][2]string{{"If-Modified-Since", "Tue, 14 Nov 2023 22:13:20 GMT"}, {"If-None-Match", `"deadbeef"`}},
			want:    false,
		},
		{
			name:    "no validators",
			headers: nil,
			want:    false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := opdsNotModified(request(tc.headers), etag, modified); got != tc.want {
				t.Fatalf("opdsNotModified returned %t, want %t", got, tc.want)
			}
		})
	}
}
