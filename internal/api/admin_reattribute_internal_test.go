package api

import (
	"strings"
	"testing"
	"time"
)

// TestParseReattributeDateEnd_PromotesBareDateToEndOfDay asserts the
// end-of-day UTC semantic documented on the admin endpoint: a bare
// YYYY-MM-DD toDate must include the whole day, not just midnight.
func TestParseReattributeDateEnd_PromotesBareDateToEndOfDay(t *testing.T) {
	t.Parallel()

	got, err := parseReattributeDateEnd("2026-01-01")
	if err != nil {
		t.Fatalf("parseReattributeDateEnd: %v", err)
	}
	// Must be >= 2026-01-01T23:59:59Z (end-of-day UTC semantic).
	threshold := time.Date(2026, 1, 1, 23, 59, 59, 0, time.UTC)
	if got.Before(threshold) {
		t.Errorf("parseReattributeDateEnd(\"2026-01-01\") = %s, want >= %s",
			got.Format(time.RFC3339Nano), threshold.Format(time.RFC3339Nano))
	}
	// Must still be within 2026-01-01 UTC (not rolled over to Jan 2).
	nextDay := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if !got.Before(nextDay) {
		t.Errorf("parseReattributeDateEnd(\"2026-01-01\") = %s, want < %s",
			got.Format(time.RFC3339Nano), nextDay.Format(time.RFC3339Nano))
	}
}

// TestParseReattributeDateEnd_RFC3339IsReturnedAsIs asserts RFC3339 input is
// NOT promoted to end-of-day; explicit instants are honored.
func TestParseReattributeDateEnd_RFC3339IsReturnedAsIs(t *testing.T) {
	t.Parallel()

	got, err := parseReattributeDateEnd("2026-01-01T12:34:56Z")
	if err != nil {
		t.Fatalf("parseReattributeDateEnd: %v", err)
	}
	want := time.Date(2026, 1, 1, 12, 34, 56, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("parseReattributeDateEnd RFC3339 = %s, want %s",
			got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
	}
}

// TestParseReattributeDate_BareDateIsMidnight asserts the `fromDate` side of
// the range still treats a bare YYYY-MM-DD as midnight UTC.
func TestParseReattributeDate_BareDateIsMidnight(t *testing.T) {
	t.Parallel()

	got, err := parseReattributeDate("2026-01-01")
	if err != nil {
		t.Fatalf("parseReattributeDate: %v", err)
	}
	want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("parseReattributeDate bare = %s, want %s",
			got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
	}
}

// TestParseReattributeDate covers the full matrix of accepted and rejected
// date inputs for the reattribute endpoint. Prior to the zone-less fix,
// the parser rejected `"2026-01-01T12:34:56"` even though the doc comment
// claimed RFC3339 was accepted "with or without timezone". The contract
// now matches the doc: RFC3339 with tz, zone-less RFC3339 (interpreted as
// UTC), and bare YYYY-MM-DD are all accepted.
func TestParseReattributeDate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		raw       string
		want      time.Time
		wantBare  bool
		wantError bool
		wantSub   string
	}{
		{
			name: "rfc3339 zulu",
			raw:  "2026-01-02T12:34:56Z",
			want: time.Date(2026, 1, 2, 12, 34, 56, 0, time.UTC),
		},
		{
			name: "rfc3339 positive offset",
			raw:  "2026-01-02T12:34:56+02:00",
			want: time.Date(2026, 1, 2, 10, 34, 56, 0, time.UTC),
		},
		{
			name: "rfc3339 negative offset",
			raw:  "2026-01-02T12:34:56-05:00",
			want: time.Date(2026, 1, 2, 17, 34, 56, 0, time.UTC),
		},
		{
			name: "rfc3339 without timezone interpreted as utc",
			raw:  "2026-01-02T12:34:56",
			want: time.Date(2026, 1, 2, 12, 34, 56, 0, time.UTC),
		},
		{
			name:     "bare date at midnight utc",
			raw:      "2026-01-02",
			want:     time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			wantBare: true,
		},
		{
			name:      "empty input rejected",
			raw:       "",
			wantError: true,
			wantSub:   "must not be empty",
		},
		{
			name:      "gibberish rejected",
			raw:       "not a date at all",
			wantError: true,
			wantSub:   "RFC3339",
		},
		{
			name:      "partial time rejected",
			raw:       "2026-01-02T12:34",
			wantError: true,
			wantSub:   "RFC3339",
		},
		{
			// Fractional seconds + Z: accepted and emerge in UTC.
			name: "rfc3339 zulu with fractional seconds",
			raw:  "2026-01-02T12:34:56.789Z",
			want: time.Date(2026, 1, 2, 12, 34, 56, 789_000_000, time.UTC),
		},
		{
			// Fractional seconds + explicit +00:00: same instant as Z.
			// The position-based heuristic that used to live in
			// hasRFC3339Offset was broken for this case — the
			// fractional component shifted the offset '+' past
			// position 8 and the helper mis-classified the input
			// as zone-less, which then caused the Location check to
			// fire erroneously. The new helper decides by parsing.
			name: "rfc3339 positive zero offset with fractional seconds",
			raw:  "2026-01-02T12:34:56.789+00:00",
			want: time.Date(2026, 1, 2, 12, 34, 56, 789_000_000, time.UTC),
		},
		{
			// Fractional seconds + negative offset: same regression
			// shape as above; the `-` for the offset sat at rest[12],
			// not rest[8]. The parser-based helper handles it.
			name: "rfc3339 negative offset with fractional seconds",
			raw:  "2026-01-02T12:34:56.789-05:00",
			want: time.Date(2026, 1, 2, 17, 34, 56, 789_000_000, time.UTC),
		},
		{
			name:      "dangling T rejected",
			raw:       "2026-01-01T",
			wantError: true,
			wantSub:   "RFC3339",
		},
		{
			name:      "both Z and offset rejected",
			raw:       "2026-01-01T12:34:56Z+05:00",
			wantError: true,
			wantSub:   "RFC3339",
		},
		{
			name: "rfc3339 zone-less with nanosecond fractional seconds",
			raw:  "2026-01-01T12:34:56.999999999",
			want: time.Date(2026, 1, 1, 12, 34, 56, 999_999_999, time.UTC),
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, bare, err := parseReattributeDateWithFlag(tc.raw)
			if tc.wantError {
				if err == nil {
					t.Fatalf("parseReattributeDateWithFlag(%q) returned nil err; want error", tc.raw)
				}
				if tc.wantSub != "" && !strings.Contains(err.Error(), tc.wantSub) {
					t.Fatalf("parseReattributeDateWithFlag(%q) err = %q, want substring %q",
						tc.raw, err.Error(), tc.wantSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseReattributeDateWithFlag(%q) returned err: %v", tc.raw, err)
			}
			if !got.Equal(tc.want) {
				t.Errorf("parseReattributeDateWithFlag(%q) time = %s, want %s",
					tc.raw, got.Format(time.RFC3339Nano), tc.want.Format(time.RFC3339Nano))
			}
			if bare != tc.wantBare {
				t.Errorf("parseReattributeDateWithFlag(%q) bare = %v, want %v", tc.raw, bare, tc.wantBare)
			}
			// Zone-less RFC3339 input and bare dates must emerge in UTC
			// explicitly. Offset-bearing RFC3339 inputs keep the
			// offset-specific zone because that is what time.Parse
			// returns; callers that compare against UTC-anchored
			// timestamps should normalize via got.UTC().
			hasOffset := hasRFC3339Offset(tc.raw)
			if !tc.wantBare && !hasOffset && got.Location() != time.UTC {
				t.Errorf("parseReattributeDateWithFlag(%q) Location = %v, want UTC", tc.raw, got.Location())
			}
		})
	}
}

// hasRFC3339Offset reports whether raw carries an explicit RFC3339
// timezone offset (Z, +hh:mm, or -hh:mm). Used by TestParseReattributeDate
// to decide whether to assert UTC Location on the parsed time.
//
// The implementation delegates to time.Parse(time.RFC3339, raw):
// RFC3339 REQUIRES a timezone designator — a zone-less input like
// "2026-01-02T12:34:56" fails the parse, so a successful parse is
// equivalent to "raw has an offset". This replaces an earlier
// position-based heuristic that examined raw[8] for a '-' byte, which
// was broken when fractional seconds (".sss") shifted the offset byte
// past position 8.
func hasRFC3339Offset(raw string) bool {
	_, err := time.Parse(time.RFC3339, raw)
	return err == nil
}

// TestParseReattributeDateEnd_ZoneLessRFC3339 asserts the `to` side does
// not promote a zone-less RFC3339 instant to end-of-day — only bare dates
// get that treatment.
func TestParseReattributeDateEnd_ZoneLessRFC3339(t *testing.T) {
	t.Parallel()

	got, err := parseReattributeDateEnd("2026-01-02T12:34:56")
	if err != nil {
		t.Fatalf("parseReattributeDateEnd: %v", err)
	}
	want := time.Date(2026, 1, 2, 12, 34, 56, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("parseReattributeDateEnd(zone-less) = %s, want %s (UTC, not end-of-day)",
			got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
	}
}
