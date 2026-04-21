package models

import (
	"reflect"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }
func i64Ptr(i int64) *int64   { return &i }
func statusPtr(s ScheduleStatus) *ScheduleStatus {
	return &s
}

func TestScheduleKindValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		kind ScheduleKind
		want bool
	}{
		{name: "sync valid", kind: ScheduleKindSync, want: true},
		{name: "backup valid", kind: ScheduleKindBackup, want: true},
		{name: "empty invalid", kind: ScheduleKind(""), want: false},
		{name: "unknown invalid", kind: ScheduleKind("analyze"), want: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.kind.Valid(); got != tc.want {
				t.Errorf("Valid() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCalibreScheduleValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sched   *CalibreSchedule
		wantErr string
	}{
		{
			name:  "interval only ok",
			sched: &CalibreSchedule{Kind: ScheduleKindSync, IntervalSeconds: i64Ptr(60)},
		},
		{
			name:  "cron only ok",
			sched: &CalibreSchedule{Kind: ScheduleKindBackup, Cron: strPtr("*/5 * * * *")},
		},
		{
			name:    "both set rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKindSync, Cron: strPtr("* * * * *"), IntervalSeconds: i64Ptr(60)},
			wantErr: "exactly one of cron",
		},
		{
			name:    "neither set rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKindSync},
			wantErr: "exactly one of cron",
		},
		{
			name:    "empty cron rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKindSync, Cron: strPtr("")},
			wantErr: "cron must be non-empty",
		},
		{
			name:    "interval under floor rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKindSync, IntervalSeconds: i64Ptr(30)},
			wantErr: "below 60s floor",
		},
		{
			name:    "unknown kind rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKind("oops"), IntervalSeconds: i64Ptr(60)},
			wantErr: "kind",
		},
		{
			name:    "unknown status rejected",
			sched:   &CalibreSchedule{Kind: ScheduleKindSync, IntervalSeconds: i64Ptr(60), LastStatus: statusPtr(ScheduleStatus("weird"))},
			wantErr: "lastStatus",
		},
		{
			name:  "running status accepted",
			sched: &CalibreSchedule{Kind: ScheduleKindSync, IntervalSeconds: i64Ptr(60), LastStatus: statusPtr(ScheduleStatusRunning)},
		},
		{
			name:    "nil receiver rejected",
			sched:   nil,
			wantErr: "nil receiver",
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.sched.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Validate() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestUnmarshalLibraryIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    []int64
		wantErr bool
	}{
		{name: "empty string", input: "", want: nil},
		{name: "empty array", input: "[]", want: []int64{}},
		{name: "single id", input: "[42]", want: []int64{42}},
		{name: "multiple ids", input: "[1,2,3]", want: []int64{1, 2, 3}},
		{name: "malformed", input: "not-json", wantErr: true},
		// R2-5: literal JSON null behaves as absent (parity with "").
		{name: "literal null", input: "null", want: nil},
		// R2-5: non-array JSON is rejected -- the view emits
		// json_group_array(...) only. A bare number or object is never a
		// legal value for library_ids and must surface as an error.
		{name: "bare number", input: "42", wantErr: true},
		{name: "json object", input: `{"a":1}`, wantErr: true},
		// R2-5: duplicates in the input are passed through verbatim. The
		// helper's doc comment states it does not dedupe (input is from SQL
		// DISTINCT so duplicates are impossible upstream). This test pins
		// the behavior so any future "silently dedupe" change breaks it.
		{name: "duplicates preserved", input: "[1,1,2]", want: []int64{1, 1, 2}},
		// R2-5: int64 overflow must fail at the JSON layer rather than
		// silently wrap. 99999999999999999999 > math.MaxInt64.
		{name: "numeric overflow", input: "[99999999999999999999]", wantErr: true},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := UnmarshalLibraryIDs(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("UnmarshalLibraryIDs(%q) = nil error, want error", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalLibraryIDs(%q) = %v", tc.input, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("UnmarshalLibraryIDs(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}
