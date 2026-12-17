package models_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestUnixTime_Scan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   any
		wantMs  int64
		wantErr bool
	}{
		{
			name:   "int64 value",
			input:  int64(1000),
			wantMs: 1000,
		},
		{
			name:   "nil value yields zero time",
			input:  nil,
			wantMs: 0,
		},
		{
			name:    "unsupported type string",
			input:   "not a number",
			wantErr: true,
		},
		{
			name:    "unsupported type float64",
			input:   float64(1000),
			wantErr: true,
		},
		{
			name:    "unsupported type bool",
			input:   true,
			wantErr: true,
		},
		{
			name:   "zero int64",
			input:  int64(0),
			wantMs: 0,
		},
		{
			name:   "negative int64",
			input:  int64(-1000),
			wantMs: -1000,
		},
		{
			name:   "known timestamp 2023-11-14T22:13:20Z",
			input:  int64(1700000000000),
			wantMs: 1700000000000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var ut models.UnixTime
			err := ut.Scan(tt.input)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.input == nil {
				if !ut.Time.IsZero() {
					t.Errorf("expected zero time for nil input, got %v", ut.Time)
				}
				return
			}

			gotMs := ut.Time.UnixMilli()
			if gotMs != tt.wantMs {
				t.Errorf("got %d ms, want %d ms", gotMs, tt.wantMs)
			}
		})
	}
}

func TestUnixTime_Scan_KnownTimestamp(t *testing.T) {
	t.Parallel()

	var ut models.UnixTime
	err := ut.Scan(int64(1700000000000))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantTime := time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)
	if !ut.Time.Equal(wantTime) {
		t.Errorf("got %v, want %v", ut.Time, wantTime)
	}
}

func TestUnixTime_Value(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		time    time.Time
		wantNil bool
		wantMs  int64
	}{
		{
			name:   "non-zero time",
			time:   time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC),
			wantMs: 1700000000000,
		},
		{
			name:    "zero time yields nil",
			time:    time.Time{},
			wantNil: true,
		},
		{
			name:   "epoch time",
			time:   time.Unix(0, 0).UTC(),
			wantMs: 0,
		},
		{
			name:   "negative time before epoch",
			time:   time.Date(1969, 12, 31, 23, 59, 59, 0, time.UTC),
			wantMs: -1000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ut := models.UnixTime{Time: tt.time}
			val, err := ut.Value()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.wantNil {
				if val != nil {
					t.Errorf("expected nil, got %v", val)
				}
				return
			}

			got, ok := val.(int64)
			if !ok {
				t.Fatalf("expected int64, got %T", val)
			}
			if got != tt.wantMs {
				t.Errorf("got %d, want %d", got, tt.wantMs)
			}
		})
	}
}

func TestUnixTime_Value_RoundTrip(t *testing.T) {
	t.Parallel()

	original := models.UnixTime{Time: time.Date(2024, 6, 15, 10, 30, 0, 0, time.UTC)}

	val, err := original.Value()
	if err != nil {
		t.Fatalf("Value() error: %v", err)
	}

	msVal, ok := val.(int64)
	if !ok {
		t.Fatalf("expected int64, got %T", val)
	}

	var restored models.UnixTime
	if err := restored.Scan(msVal); err != nil {
		t.Fatalf("Scan() error: %v", err)
	}

	if !original.Time.Equal(restored.Time) {
		t.Errorf("round-trip failed: original=%v, restored=%v", original.Time, restored.Time)
	}
}

func TestUnixTime_MarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		time time.Time
		want string
	}{
		{
			name: "non-zero time ISO 8601",
			time: time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC),
			want: `"2023-11-14T22:13:20Z"`,
		},
		{
			name: "zero time yields null",
			time: time.Time{},
			want: `null`,
		},
		{
			name: "time with positive offset",
			time: time.Date(2024, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+5", 5*60*60)),
			want: `"2024-01-01T00:00:00+05:00"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ut := models.UnixTime{Time: tt.time}
			got, err := ut.MarshalJSON()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", string(got), tt.want)
			}
		})
	}
}

func TestUnixTime_MarshalJSON_ValidJSON(t *testing.T) {
	t.Parallel()

	ut := models.UnixTime{Time: time.Date(2023, 6, 15, 12, 0, 0, 0, time.UTC)}
	data, err := ut.MarshalJSON()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !json.Valid(data) {
		t.Errorf("MarshalJSON produced invalid JSON: %s", data)
	}
}

func TestUnixTime_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr bool
		check   func(t *testing.T, ut models.UnixTime)
	}{
		{
			name:  "valid ISO 8601 string",
			input: `"2023-11-14T22:13:20Z"`,
			check: func(t *testing.T, ut models.UnixTime) {
				t.Helper()
				want := time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)
				if !ut.Time.Equal(want) {
					t.Errorf("got %v, want %v", ut.Time, want)
				}
			},
		},
		{
			name:  "JSON null yields zero time",
			input: `null`,
			check: func(t *testing.T, ut models.UnixTime) {
				t.Helper()
				if !ut.Time.IsZero() {
					t.Errorf("expected zero time, got %v", ut.Time)
				}
			},
		},
		{
			name:    "invalid time format",
			input:   `"not-a-date"`,
			wantErr: true,
		},
		{
			name:    "invalid JSON",
			input:   `{bad json`,
			wantErr: true,
		},
		{
			name:    "number instead of string",
			input:   `12345`,
			wantErr: true,
		},
		{
			name:    "boolean instead of string",
			input:   `true`,
			wantErr: true,
		},
		{
			name:  "ISO 8601 with timezone offset",
			input: `"2024-01-01T00:00:00+05:00"`,
			check: func(t *testing.T, ut models.UnixTime) {
				t.Helper()
				want := time.Date(2023, 12, 31, 19, 0, 0, 0, time.UTC)
				if !ut.Time.Equal(want) {
					t.Errorf("got %v, want %v", ut.Time, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var ut models.UnixTime
			err := ut.UnmarshalJSON([]byte(tt.input))

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.check != nil {
				tt.check(t, ut)
			}
		})
	}
}

func TestNow(t *testing.T) {
	t.Parallel()

	before := time.Now().UTC()
	got := models.Now()
	after := time.Now().UTC()

	if got.Time.IsZero() {
		t.Fatal("Now() returned zero time")
	}

	if got.Time.Before(before) {
		t.Errorf("Now() returned time %v before reference %v", got.Time, before)
	}
	if got.Time.After(after) {
		t.Errorf("Now() returned time %v after reference %v", got.Time, after)
	}
	if got.Time.Location() != time.UTC {
		t.Errorf("Now() returned time in %v, want UTC", got.Time.Location())
	}
}

func TestNow_CloseToTimeNow(t *testing.T) {
	t.Parallel()

	got := models.Now()
	now := time.Now()

	diff := math.Abs(float64(now.Sub(got.Time)))
	if diff > float64(time.Second) {
		t.Errorf("Now() differs from time.Now() by %v, want within 1s", time.Duration(diff))
	}
}

func TestUnixTime_RoundTrip_JSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		time time.Time
	}{
		{
			name: "specific date",
			time: time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC),
		},
		{
			name: "epoch",
			time: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "far future",
			time: time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			original := models.UnixTime{Time: tt.time}

			data, err := json.Marshal(original)
			if err != nil {
				t.Fatalf("Marshal error: %v", err)
			}

			var restored models.UnixTime
			if err := json.Unmarshal(data, &restored); err != nil {
				t.Fatalf("Unmarshal error: %v", err)
			}

			if !original.Time.Equal(restored.Time) {
				t.Errorf("JSON round-trip failed: original=%v, restored=%v", original.Time, restored.Time)
			}
		})
	}
}

func TestUnixTime_RoundTrip_JSON_ZeroTime(t *testing.T) {
	t.Parallel()

	original := models.UnixTime{}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}

	if string(data) != "null" {
		t.Errorf("zero time should marshal to null, got %s", data)
	}

	var restored models.UnixTime
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}

	if !restored.Time.IsZero() {
		t.Errorf("expected zero time after round-trip, got %v", restored.Time)
	}
}

func TestUnixTime_RoundTrip_ValueScan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		time time.Time
	}{
		{
			name: "specific date",
			time: time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC),
		},
		{
			name: "epoch",
			time: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "millisecond precision",
			time: time.Date(2024, 3, 15, 8, 30, 45, 123000000, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			original := models.UnixTime{Time: tt.time}

			val, err := original.Value()
			if err != nil {
				t.Fatalf("Value() error: %v", err)
			}

			var restored models.UnixTime
			if err := restored.Scan(val); err != nil {
				t.Fatalf("Scan() error: %v", err)
			}

			origMs := original.Time.UnixMilli()
			restoredMs := restored.Time.UnixMilli()
			if origMs != restoredMs {
				t.Errorf("Value/Scan round-trip failed: original=%d ms, restored=%d ms",
					origMs, restoredMs)
			}
		})
	}
}

func TestUnixTime_RoundTrip_ValueScan_ZeroTime(t *testing.T) {
	t.Parallel()

	original := models.UnixTime{}

	val, err := original.Value()
	if err != nil {
		t.Fatalf("Value() error: %v", err)
	}

	if val != nil {
		t.Fatalf("expected nil for zero time, got %v", val)
	}

	var restored models.UnixTime
	if err := restored.Scan(val); err != nil {
		t.Fatalf("Scan() error: %v", err)
	}

	if !restored.Time.IsZero() {
		t.Errorf("expected zero time after round-trip, got %v", restored.Time)
	}
}

func TestUnixTime_Scan_SetsUTC(t *testing.T) {
	t.Parallel()

	var ut models.UnixTime
	if err := ut.Scan(int64(1700000000000)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if ut.Time.Location() != time.UTC {
		t.Errorf("expected UTC location, got %v", ut.Time.Location())
	}
}

func TestUnixTime_MarshalJSON_InStruct(t *testing.T) {
	t.Parallel()

	type wrapper struct {
		Created models.UnixTime `json:"created"`
	}

	w := wrapper{
		Created: models.UnixTime{Time: time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)},
	}

	data, err := json.Marshal(w)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}

	want := `{"created":"2023-11-14T22:13:20Z"}`
	if string(data) != want {
		t.Errorf("got %s, want %s", string(data), want)
	}
}

func TestUnixTime_UnmarshalJSON_InStruct(t *testing.T) {
	t.Parallel()

	type wrapper struct {
		Created models.UnixTime `json:"created"`
	}

	input := `{"created":"2023-11-14T22:13:20Z"}`
	var w wrapper
	if err := json.Unmarshal([]byte(input), &w); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}

	want := time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)
	if !w.Created.Time.Equal(want) {
		t.Errorf("got %v, want %v", w.Created.Time, want)
	}
}
