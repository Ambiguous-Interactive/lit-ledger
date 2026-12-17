package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// TestRejectOffsetParam pins the semantics of the offset-rejection
// guard: absent and "0" are accepted; anything else (malformed,
// negative, non-zero) surfaces a structured ValidationError on the
// "offset" field so clients see an explicit reason their offset was
// ignored rather than a silently-overwritten meta.offset=0.
//
// The edge-case rows ("+0", "-0", "00", "0x0", overflow) pin the exact
// subset of strconv.Atoi behavior the guard leans on, so a future
// refactor that swaps in a different parser (e.g. strconv.ParseInt with
// base 0, which would accept hex) cannot silently change what shapes
// are accepted or rejected.
func TestRejectOffsetParam(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawQuery   string
		wantField  string
		wantErrSub string
	}{
		{name: "absent param accepted", rawQuery: ""},
		{name: "present empty accepted", rawQuery: "offset="},
		{name: "explicit zero accepted", rawQuery: "offset=0"},
		{name: "plus zero accepted", rawQuery: "offset=%2B0"},
		{name: "minus zero accepted", rawQuery: "offset=-0"},
		{name: "leading-zero zero accepted", rawQuery: "offset=00"},
		{name: "hex zero rejected", rawQuery: "offset=0x0", wantField: "offset", wantErrSub: `got "0x0"`},
		{name: "overflow rejected", rawQuery: "offset=999999999999999999999999", wantField: "offset", wantErrSub: "not supported"},
		{name: "positive non-zero rejected", rawQuery: "offset=10", wantField: "offset", wantErrSub: `got "10"`},
		{name: "negative rejected", rawQuery: "offset=-5", wantField: "offset", wantErrSub: `got "-5"`},
		{name: "malformed rejected", rawQuery: "offset=abc", wantField: "offset", wantErrSub: `got "abc"`},
		{name: "leading whitespace rejected", rawQuery: "offset=%205", wantField: "offset", wantErrSub: "not supported"},
		{name: "float-like rejected", rawQuery: "offset=1.5", wantField: "offset", wantErrSub: "not supported"},
		{name: "scientific rejected", rawQuery: "offset=1e3", wantField: "offset", wantErrSub: "not supported"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := runPaginationGuard(t, tc.rawQuery, rejectOffsetParam)
			assertPaginationReject(t, err, tc.wantField, tc.wantErrSub)
		})
	}
}

// TestRejectLimitParam pins the limit-rejection semantics. Unlike
// offset, limit has no documented default on unpaginated endpoints, so
// even `limit=0` is rejected — a caller who knows the endpoint is
// unpaginated has no reason to send the param at all.
//
// Edge-case rows ("+0", "-0", "00", "0x0", overflow, present-empty)
// exist to pin current semantics so a future refactor cannot silently
// broaden or narrow the accepted set.
func TestRejectLimitParam(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawQuery   string
		wantField  string
		wantErrSub string
	}{
		{name: "absent param accepted", rawQuery: ""},
		{name: "present empty accepted", rawQuery: "limit="},
		{name: "zero rejected", rawQuery: "limit=0", wantField: "limit", wantErrSub: `got "0"`},
		{name: "plus zero rejected", rawQuery: "limit=%2B0", wantField: "limit", wantErrSub: "not supported"},
		{name: "minus zero rejected", rawQuery: "limit=-0", wantField: "limit", wantErrSub: `got "-0"`},
		{name: "leading-zero rejected", rawQuery: "limit=00", wantField: "limit", wantErrSub: `got "00"`},
		{name: "hex zero rejected", rawQuery: "limit=0x0", wantField: "limit", wantErrSub: `got "0x0"`},
		{name: "overflow rejected", rawQuery: "limit=999999999999999999999999", wantField: "limit", wantErrSub: "not supported"},
		{name: "positive rejected", rawQuery: "limit=10", wantField: "limit", wantErrSub: `got "10"`},
		{name: "negative rejected", rawQuery: "limit=-5", wantField: "limit", wantErrSub: `got "-5"`},
		{name: "malformed rejected", rawQuery: "limit=abc", wantField: "limit", wantErrSub: `got "abc"`},
		{name: "float-like rejected", rawQuery: "limit=1.5", wantField: "limit", wantErrSub: "not supported"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := runPaginationGuard(t, tc.rawQuery, rejectLimitParam)
			assertPaginationReject(t, err, tc.wantField, tc.wantErrSub)
		})
	}
}

// TestRejectPaginationParams verifies the composed guard reports the
// offset violation before the limit violation (first non-nil wins) so
// callers see one violation at a time in a deterministic order.
func TestRejectPaginationParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawQuery   string
		wantField  string
		wantErrSub string
	}{
		{name: "both absent", rawQuery: ""},
		{name: "both present empty", rawQuery: "offset=&limit="},
		{name: "both zero-like (offset accepted, limit rejected)", rawQuery: "offset=0&limit=0", wantField: "limit", wantErrSub: `got "0"`},
		{name: "offset wins over limit when both present", rawQuery: "offset=5&limit=5", wantField: "offset", wantErrSub: `got "5"`},
		{name: "only offset present", rawQuery: "offset=5", wantField: "offset", wantErrSub: `got "5"`},
		{name: "only limit present", rawQuery: "limit=5", wantField: "limit", wantErrSub: `got "5"`},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := runPaginationGuard(t, tc.rawQuery, rejectPaginationParams)
			assertPaginationReject(t, err, tc.wantField, tc.wantErrSub)
		})
	}
}

// TestRejectPaginationParams_DetailCarriesOperatorHint confirms that a
// rejection carries a non-empty Detail string. Detail is logged
// server-side (not serialized) and the operator-visible hint lets an
// on-call debug the endpoint quickly when a client is hammering it
// with offset/limit on an unpaginated URL.
func TestRejectPaginationParams_DetailCarriesOperatorHint(t *testing.T) {
	t.Parallel()

	err := runPaginationGuard(t, "offset=5", rejectOffsetParam)
	if err == nil {
		t.Fatal("rejectOffsetParam returned nil, want error")
	}
	var valErr *services.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("error type = %T, want *services.ValidationError", err)
	}
	if valErr.Detail == "" {
		t.Fatalf("Detail is empty, want an operator-visible hint")
	}
	if !strings.Contains(strings.ToLower(valErr.Detail), "paginat") {
		t.Fatalf("Detail = %q, want a mention of pagination semantics", valErr.Detail)
	}
}

// TestRejectPaginationKey_DetailIsKeySpecific pins that the operator-
// visible Detail on a pagination rejection is tailored to the rejected
// key. The previous combined string ("drop the offset/limit param or
// use 0") was misleading for limit: "use 0" is valid advice only for
// offset, since rejectPaginationKey always rejects any present limit
// value including "0".
func TestRejectPaginationKey_DetailIsKeySpecific(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		rawQuery       string
		guard          func(*echo.Context) error
		wantField      string
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:           "offset detail mentions offset and use 0",
			rawQuery:       "offset=5",
			guard:          rejectOffsetParam,
			wantField:      "offset",
			mustContain:    []string{"offset", "use 0"},
			mustNotContain: []string{"limit"},
		},
		{
			name:           "limit detail mentions limit and not supported",
			rawQuery:       "limit=5",
			guard:          rejectLimitParam,
			wantField:      "limit",
			mustContain:    []string{"limit", "not supported"},
			mustNotContain: []string{"use 0"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := runPaginationGuard(t, tc.rawQuery, tc.guard)
			if err == nil {
				t.Fatalf("guard returned nil, want error")
			}
			var valErr *services.ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("error type = %T, want *services.ValidationError", err)
			}
			if valErr.Field != tc.wantField {
				t.Fatalf("Field = %q, want %q", valErr.Field, tc.wantField)
			}
			if valErr.Detail == "" {
				t.Fatalf("Detail is empty, want an operator-visible hint")
			}
			for _, sub := range tc.mustContain {
				if !strings.Contains(valErr.Detail, sub) {
					t.Fatalf("Detail = %q, want substring %q", valErr.Detail, sub)
				}
			}
			for _, sub := range tc.mustNotContain {
				if strings.Contains(valErr.Detail, sub) {
					t.Fatalf("Detail = %q, must NOT contain substring %q", valErr.Detail, sub)
				}
			}
		})
	}
}

// runPaginationGuard runs the given guard against a fresh *echo.Context
// whose request carries the provided raw query. It returns the guard's
// error (possibly nil).
func runPaginationGuard(t *testing.T, rawQuery string, guard func(*echo.Context) error) error {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/?"+rawQuery, nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	return guard(c)
}

// assertPaginationReject centralizes the "expect a ValidationError on
// field X whose Message contains substring Y" shape so every table
// above stays focused on input/expectations.
func assertPaginationReject(t *testing.T, err error, wantField, wantErrSub string) {
	t.Helper()
	if wantField == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("expected ValidationError on field %q, got nil", wantField)
	}
	var valErr *services.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("error type = %T, want *services.ValidationError", err)
	}
	if valErr.Field != wantField {
		t.Fatalf("Field = %q, want %q", valErr.Field, wantField)
	}
	if wantErrSub != "" && !strings.Contains(valErr.Message, wantErrSub) {
		t.Fatalf("Message = %q, want substring %q", valErr.Message, wantErrSub)
	}
}

// TestUnpagedListMetadata confirms the canonical constructor returns
// the exact shape the contract requires: Total == Limit == count,
// Offset == 0. Locks the semantics in isolation so a future refactor
// touching the helper cannot silently change what the wire envelope
// claims. A negative count is clamped to 0 so the ListMetadata
// invariant (len(Data) <= Meta.Limit when Meta.Limit > 0) cannot be
// violated by a miscounted caller.
func TestUnpagedListMetadata(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   int
		want ListMetadata
	}{
		{in: 0, want: ListMetadata{Total: 0, Limit: 0, Offset: 0}},
		{in: 1, want: ListMetadata{Total: 1, Limit: 1, Offset: 0}},
		{in: 5, want: ListMetadata{Total: 5, Limit: 5, Offset: 0}},
		{in: 1000, want: ListMetadata{Total: 1000, Limit: 1000, Offset: 0}},
		// Negative counts must clamp to zero: {Limit: -1} would lie about
		// the server's upper bound on len(Data).
		{in: -1, want: ListMetadata{Total: 0, Limit: 0, Offset: 0}},
		{in: -99, want: ListMetadata{Total: 0, Limit: 0, Offset: 0}},
	}

	for _, tc := range cases {
		tc := tc
		t.Run("count_"+strconv.Itoa(tc.in), func(t *testing.T) {
			t.Parallel()
			got := unpagedListMetadata(tc.in)
			if got != tc.want {
				t.Fatalf("unpagedListMetadata(%d) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}
