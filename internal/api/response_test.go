package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// TestClampSlice isolates the ListMetadata invariant helper so the
// handler-level clamp in GetRecommendations is proven correct
// independently of whether the engine also clamps. This is the test the
// defence-in-depth layer relies on: if someone removes
// `Engine.clampResults`, this test still guarantees the handler catches
// an over-returning service.
func TestClampSlice(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		in    []int
		limit int
		want  []int
	}{
		{name: "nil input unbounded", in: nil, limit: 0, want: nil},
		{name: "nil input with positive limit", in: nil, limit: 5, want: nil},
		{name: "empty input", in: []int{}, limit: 3, want: []int{}},
		{name: "under limit is pass-through", in: []int{1, 2}, limit: 5, want: []int{1, 2}},
		{name: "at limit is pass-through", in: []int{1, 2, 3}, limit: 3, want: []int{1, 2, 3}},
		{name: "over limit truncates", in: []int{1, 2, 3, 4, 5}, limit: 2, want: []int{1, 2}},
		{name: "zero limit is unbounded", in: []int{1, 2, 3}, limit: 0, want: []int{1, 2, 3}},
		{name: "negative limit is unbounded", in: []int{1, 2, 3}, limit: -1, want: []int{1, 2, 3}},
		{name: "limit one keeps first element", in: []int{9, 8, 7}, limit: 1, want: []int{9}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := clampSlice(tc.in, tc.limit)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("clampSlice(%v, %d) = %v, want %v", tc.in, tc.limit, got, tc.want)
			}
			if tc.limit > 0 && len(got) > tc.limit {
				t.Fatalf("clampSlice violated len<=limit: got len=%d, limit=%d", len(got), tc.limit)
			}
		})
	}
}

// TestClampSlice_DoesNotCopyWhenUnderLimit confirms the hot path's
// no-copy behavior: a slice that already satisfies the bound is returned
// verbatim. Avoiding the copy matters for the /api/recommendations
// hot path which flows this helper per-request on responses that can
// hold hundreds of entries.
func TestClampSlice_DoesNotCopyWhenUnderLimit(t *testing.T) {
	t.Parallel()
	in := []int{1, 2, 3}
	got := clampSlice(in, 10)
	if &got[0] != &in[0] {
		t.Fatalf("clampSlice copied the slice when it already fit: want same backing array")
	}
}

func TestPaginateSlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		items    []int
		limit    int
		offset   int
		wantData []int
		wantMeta ListMetadata
	}{
		{
			name:     "basic pagination",
			items:    []int{1, 2, 3, 4, 5},
			limit:    2,
			offset:   1,
			wantData: []int{2, 3},
			wantMeta: ListMetadata{Total: 5, Limit: 2, Offset: 1},
		},
		{
			name:     "offset beyond total keeps requested metadata",
			items:    []int{1, 2, 3},
			limit:    2,
			offset:   10,
			wantData: []int{},
			wantMeta: ListMetadata{Total: 3, Limit: 2, Offset: 10},
		},
		{
			name:     "limit beyond remaining items",
			items:    []int{1, 2, 3},
			limit:    10,
			offset:   1,
			wantData: []int{2, 3},
			wantMeta: ListMetadata{Total: 3, Limit: 10, Offset: 1},
		},
		{
			name:     "negative values are clamped",
			items:    []int{1, 2, 3},
			limit:    -5,
			offset:   -1,
			wantData: []int{},
			wantMeta: ListMetadata{Total: 3, Limit: 0, Offset: 0},
		},
		{
			name:     "zero limit returns empty page with requested offset",
			items:    []int{1, 2, 3},
			limit:    0,
			offset:   2,
			wantData: []int{},
			wantMeta: ListMetadata{Total: 3, Limit: 0, Offset: 2},
		},
		{
			name:     "empty input",
			items:    []int{},
			limit:    5,
			offset:   0,
			wantData: []int{},
			wantMeta: ListMetadata{Total: 0, Limit: 5, Offset: 0},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotData, gotMeta := paginateSlice(tc.items, tc.limit, tc.offset)
			if !reflect.DeepEqual(gotData, tc.wantData) {
				t.Fatalf("paginateSlice() data = %#v, want %#v", gotData, tc.wantData)
			}
			if gotMeta != tc.wantMeta {
				t.Fatalf("paginateSlice() meta = %#v, want %#v", gotMeta, tc.wantMeta)
			}
		})
	}
}

func TestParseID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		paramName  string
		paramValue string
		wantID     int64
		wantErrMsg string
	}{
		{name: "valid id", paramName: "id", paramValue: "42", wantID: 42},
		{name: "missing id", paramName: "id", paramValue: "", wantErrMsg: "is required"},
		{name: "zero id", paramName: "id", paramValue: "0", wantErrMsg: "positive integer"},
		{name: "negative id", paramName: "id", paramValue: "-7", wantErrMsg: "positive integer"},
		{name: "non numeric id", paramName: "id", paramValue: "abc", wantErrMsg: "valid integer"},
		{name: "float id", paramName: "id", paramValue: "12.3", wantErrMsg: "valid integer"},
		{name: "overflow id", paramName: "id", paramValue: "9223372036854775808", wantErrMsg: "valid integer"},
		{name: "leading zeros", paramName: "id", paramValue: "0009", wantID: 9},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			c.SetPathValues(echo.PathValues{{Name: tc.paramName, Value: tc.paramValue}})

			gotID, err := parseID(c, tc.paramName)
			if tc.wantErrMsg == "" {
				if err != nil {
					t.Fatalf("parseID() unexpected error: %v", err)
				}
				if gotID != tc.wantID {
					t.Fatalf("parseID() = %d, want %d", gotID, tc.wantID)
				}
				return
			}

			if err == nil {
				t.Fatalf("parseID() expected error containing %q, got nil", tc.wantErrMsg)
			}
			if gotID != 0 {
				t.Fatalf("parseID() on error returned id=%d, want 0", gotID)
			}

			var validationErr *services.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("parseID() error type = %T, want *services.ValidationError", err)
			}
			if validationErr.Field != tc.paramName {
				t.Fatalf("validation field = %q, want %q", validationErr.Field, tc.paramName)
			}
			if !strings.Contains(validationErr.Message, tc.wantErrMsg) {
				t.Fatalf("validation message = %q, want substring %q", validationErr.Message, tc.wantErrMsg)
			}
		})
	}
}

func TestParsePagination(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rawQuery   string
		wantLimit  int
		wantOffset int
	}{
		{name: "defaults", rawQuery: "", wantLimit: DefaultLimit, wantOffset: 0},
		{name: "valid limit and offset", rawQuery: "limit=25&offset=10", wantLimit: 25, wantOffset: 10},
		{name: "limit clamped to max", rawQuery: "limit=5000&offset=1", wantLimit: MaxLimit, wantOffset: 1},
		{name: "zero limit falls back to default", rawQuery: "limit=0&offset=0", wantLimit: DefaultLimit, wantOffset: 0},
		{name: "negative values ignored", rawQuery: "limit=-9&offset=-4", wantLimit: DefaultLimit, wantOffset: 0},
		{name: "non numeric values ignored", rawQuery: "limit=abc&offset=xyz", wantLimit: DefaultLimit, wantOffset: 0},
		{name: "float like values ignored", rawQuery: "limit=10.5&offset=1e3", wantLimit: DefaultLimit, wantOffset: 0},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/?"+tc.rawQuery, nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			gotLimit, gotOffset := parsePagination(c)
			if gotLimit != tc.wantLimit || gotOffset != tc.wantOffset {
				t.Fatalf("parsePagination() = (%d, %d), want (%d, %d)", gotLimit, gotOffset, tc.wantLimit, tc.wantOffset)
			}
		})
	}
}

func TestParseWindowedPagination(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		rawQuery      string
		windowSize    int
		wantLimit     int
		wantOffset    int
		wantFetch     int
		wantErr       bool
		wantField     string
		wantMsgSubstr string
		wantMsgNotSub string
	}{
		{
			name:       "defaults within window",
			rawQuery:   "",
			windowSize: MaxLimit,
			wantLimit:  DefaultLimit,
			wantOffset: 0,
			wantFetch:  DefaultLimit,
		},
		{
			name:       "offset at upper boundary",
			rawQuery:   "limit=100&offset=900",
			windowSize: MaxLimit,
			wantLimit:  100,
			wantOffset: 900,
			wantFetch:  1000,
		},
		{
			name:       "fetch limit equals limit plus offset",
			rawQuery:   "limit=250&offset=333",
			windowSize: MaxLimit,
			wantLimit:  250,
			wantOffset: 333,
			wantFetch:  583,
		},
		{
			name:       "max limit with zero offset",
			rawQuery:   "limit=1000&offset=0",
			windowSize: MaxLimit,
			wantLimit:  MaxLimit,
			wantOffset: 0,
			wantFetch:  MaxLimit,
		},
		{
			name:       "single item at highest allowed offset",
			rawQuery:   "limit=1&offset=999",
			windowSize: MaxLimit,
			wantLimit:  1,
			wantOffset: 999,
			wantFetch:  MaxLimit,
		},
		{
			name:       "limit equals window size",
			rawQuery:   "limit=10&offset=0",
			windowSize: 10,
			wantLimit:  10,
			wantOffset: 0,
			wantFetch:  10,
		},
		{
			name:       "offset equals max offset",
			rawQuery:   "limit=5&offset=5",
			windowSize: 10,
			wantLimit:  5,
			wantOffset: 5,
			wantFetch:  10,
		},
		{
			name:          "offset beyond boundary returns validation error",
			rawQuery:      "limit=100&offset=901",
			windowSize:    MaxLimit,
			wantErr:       true,
			wantField:     "offset",
			wantMsgSubstr: "must be <= 900",
		},
		{
			name:          "window smaller than limit returns limit validation error",
			rawQuery:      "limit=20&offset=0",
			windowSize:    10,
			wantErr:       true,
			wantField:     "limit",
			wantMsgSubstr: "must be <= 10",
			wantMsgNotSub: "window capped at",
		},
		{
			name:          "small window still enforces offset bound",
			rawQuery:      "limit=5&offset=6",
			windowSize:    10,
			wantErr:       true,
			wantField:     "offset",
			wantMsgSubstr: "must be <= 5",
		},
		{
			name:          "limit clamping still validates window size",
			rawQuery:      "limit=5000&offset=0",
			windowSize:    MaxLimit - 1,
			wantErr:       true,
			wantField:     "limit",
			wantMsgSubstr: "must be <= 999",
		},
		{
			name:          "invalid non-positive window size returns configuration error",
			rawQuery:      "limit=10&offset=0",
			windowSize:    0,
			wantErr:       true,
			wantMsgSubstr: "invalid pagination window size 0",
		},
		{
			name:          "negative window size returns configuration error",
			rawQuery:      "limit=10&offset=0",
			windowSize:    -1,
			wantErr:       true,
			wantMsgSubstr: "invalid pagination window size -1",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/?"+tc.rawQuery, nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			gotLimit, gotOffset, gotFetch, err := parseWindowedPagination(c, tc.windowSize, "response_test")
			if tc.wantErr {
				if err == nil {
					t.Fatal("parseWindowedPagination() error = nil, want error")
				}

				message := err.Error()
				if tc.wantField != "" {
					var validationErr *services.ValidationError
					if !errors.As(err, &validationErr) {
						t.Fatalf("parseWindowedPagination() error type = %T, want *services.ValidationError", err)
					}
					if validationErr.Field != tc.wantField {
						t.Fatalf("validation field = %q, want %q", validationErr.Field, tc.wantField)
					}
					message = validationErr.Message
				}

				if !strings.Contains(message, tc.wantMsgSubstr) {
					t.Fatalf("error message = %q, want substring %q", message, tc.wantMsgSubstr)
				}
				if tc.wantMsgNotSub != "" && strings.Contains(message, tc.wantMsgNotSub) {
					t.Fatalf("error message = %q, should not contain %q", message, tc.wantMsgNotSub)
				}
				return
			}

			if err != nil {
				t.Fatalf("parseWindowedPagination() unexpected error: %v", err)
			}
			if gotLimit != tc.wantLimit || gotOffset != tc.wantOffset || gotFetch != tc.wantFetch {
				t.Fatalf(
					"parseWindowedPagination() = (%d, %d, %d), want (%d, %d, %d)",
					gotLimit,
					gotOffset,
					gotFetch,
					tc.wantLimit,
					tc.wantOffset,
					tc.wantFetch,
				)
			}
		})
	}
}
