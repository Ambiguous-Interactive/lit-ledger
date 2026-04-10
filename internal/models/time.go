package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// UnixTime wraps time.Time for storage as Unix milliseconds in SQLite.
type UnixTime struct {
	Time time.Time
}

// Now returns the current time as a UnixTime.
func Now() UnixTime {
	return UnixTime{Time: time.Now().UTC()}
}

// FromUnixMilli creates a UnixTime from milliseconds since the Unix epoch.
func FromUnixMilli(ms int64) UnixTime {
	return UnixTime{Time: time.UnixMilli(ms).UTC()}
}

// Scan implements sql.Scanner, converting int64 Unix milliseconds to time.Time.
func (u *UnixTime) Scan(v any) error {
	if v == nil {
		u.Time = time.Time{}
		return nil
	}
	switch val := v.(type) {
	case int64:
		u.Time = time.UnixMilli(val).UTC()
		return nil
	default:
		return fmt.Errorf("models: cannot scan %T into UnixTime", v)
	}
}

// Value implements driver.Valuer, converting to int64 Unix milliseconds.
func (u UnixTime) Value() (driver.Value, error) {
	if u.Time.IsZero() {
		return nil, nil
	}
	return u.Time.UnixMilli(), nil
}

// MarshalJSON encodes UnixTime as an ISO 8601 string.
func (u UnixTime) MarshalJSON() ([]byte, error) {
	if u.Time.IsZero() {
		return json.Marshal(nil)
	}
	return json.Marshal(u.Time.Format(time.RFC3339))
}

// UnmarshalJSON decodes an ISO 8601 string into UnixTime.
func (u *UnixTime) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("models: cannot unmarshal UnixTime: %w", err)
	}
	if s == nil {
		u.Time = time.Time{}
		return nil
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return fmt.Errorf("models: invalid time format: %w", err)
	}
	u.Time = t
	return nil
}
