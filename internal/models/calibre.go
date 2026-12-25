package models

import (
	"encoding/json"
	"fmt"
)

// CalibreLibrary represents a configured Calibre library connection.
type CalibreLibrary struct {
	ID                    int64                  `json:"id"`
	OwnerLibraryID        int64                  `json:"ownerLibraryId"`
	Name                  string                 `json:"name"`
	LibraryPath           string                 `json:"libraryPath"`
	IsActive              bool                   `json:"isActive"`
	LastSyncAt            *UnixTime              `json:"lastSyncAt,omitempty"`
	CreatedAt             UnixTime               `json:"createdAt"`
	UpdatedAt             UnixTime               `json:"updatedAt"`
	CurrentTitleConflicts []CalibreTitleConflict `json:"currentTitleConflicts,omitempty"`
	CurrentFieldConflicts []CalibreFieldConflict `json:"currentFieldConflicts,omitempty"`
}

// CalibreSyncLog records the result of a sync operation.
type CalibreSyncLog struct {
	ID             int64                  `json:"id"`
	LibraryID      int64                  `json:"libraryId"`
	Status         string                 `json:"status"` // "running", "completed", "failed"
	BooksAdded     int                    `json:"booksAdded"`
	BooksUpdated   int                    `json:"booksUpdated"`
	BooksSkipped   int                    `json:"booksSkipped"`
	ErrorMessage   string                 `json:"errorMessage,omitempty"`
	StartedAt      UnixTime               `json:"startedAt"`
	CompletedAt    *UnixTime              `json:"completedAt,omitempty"`
	TitleConflicts []CalibreTitleConflict `json:"titleConflicts,omitempty"`
	FieldConflicts []CalibreFieldConflict `json:"fieldConflicts,omitempty"`
}

// CalibreTitleConflict records the two titles observed for a mapping during a sync.
type CalibreTitleConflict struct {
	CalibreBookID         int64  `json:"calibreBookId"`
	BookID                int64  `json:"bookId"`
	SourceTitle           string `json:"sourceTitle"`
	CatalogTitle          string `json:"catalogTitle"`
	SourceIdentityChanged bool   `json:"sourceIdentityChanged,omitempty"`
}

// Calibre field keys, the shared spelling between the mapping baseline's JSON
// and the sync log's conflict records.
const (
	CalibreFieldAuthors        = "authors"
	CalibreFieldRating         = "rating"
	CalibreFieldLanguage       = "language"
	CalibreFieldPublisher      = "publisher"
	CalibreFieldSeries         = "series"
	CalibreFieldSeriesPosition = "seriesPosition"
	CalibreFieldDescription    = "description"
	CalibreFieldTags           = "tags"
)

// CalibreFieldConflict records one metadata field where the Calibre source
// and the curated catalog disagree after a mapped-book refresh. SourceValue
// and CatalogValue carry the two sides as display strings, so the librarian
// can reconcile the field from the sync surface alone.
type CalibreFieldConflict struct {
	CalibreBookID int64  `json:"calibreBookId"`
	BookID        int64  `json:"bookId"`
	Field         string `json:"field"`
	SourceValue   string `json:"sourceValue"`
	CatalogValue  string `json:"catalogValue"`
}

// CalibreBookMapping tracks the correspondence between Calibre book IDs and our book IDs.
type CalibreBookMapping struct {
	ID                   int64    `json:"id"`
	LibraryID            int64    `json:"libraryId"`
	CalibreBookID        int64    `json:"calibreBookId"`
	BookID               int64    `json:"bookId"`
	LastSyncAt           UnixTime `json:"lastSyncAt"`
	SourceTitleBaseline  *string  `json:"-"`
	SourceFieldsBaseline *string  `json:"-"`
	SourceBookUUID       string   `json:"-"`
}

// CalibreBookPresence is an append-only record that a given Calibre book was
// observed in a library during a specific sync run. See migration
// 014_calibre_presence.sql for the underlying table. FileHash is a pointer
// because the column is nullable (not every format has been hashed yet).
type CalibreBookPresence struct {
	ID            int64    `json:"id"`
	SyncLogID     int64    `json:"syncLogId"`
	LibraryID     int64    `json:"libraryId"`
	CalibreBookID int64    `json:"calibreBookId"`
	BookID        *int64   `json:"bookId,omitempty"`
	FileHash      *string  `json:"fileHash,omitempty"`
	ObservedAt    UnixTime `json:"observedAt"`
	// MatchingFileHashes contains digests verified for catalog matching.
	MatchingFileHashes []string `json:"-"`
}

// CalibreBookTombstone records that a Calibre book vanished from a library.
// FirstSeenAt/LastSeenAt/RemovedAt satisfy first_seen_at <= last_seen_at and
// (removed_at IS NULL OR removed_at >= last_seen_at), enforced by DB CHECK
// constraints. LastHash and RemovedAt are pointers because both columns are
// nullable (RemovedAt is cleared when a book re-appears after a tombstone).
type CalibreBookTombstone struct {
	ID            int64     `json:"id"`
	LibraryID     int64     `json:"libraryId"`
	CalibreBookID int64     `json:"calibreBookId"`
	BookID        *int64    `json:"bookId,omitempty"`
	LastHash      *string   `json:"lastHash,omitempty"`
	FirstSeenAt   UnixTime  `json:"firstSeenAt"`
	LastSeenAt    UnixTime  `json:"lastSeenAt"`
	RemovedAt     *UnixTime `json:"removedAt,omitempty"`
}

// ScheduleKind identifies the job type a calibre_schedules row drives.
type ScheduleKind string

const (
	// ScheduleKindSync schedules a Calibre library sync.
	ScheduleKindSync ScheduleKind = "sync"
	// ScheduleKindBackup schedules a mega-library folder backup.
	ScheduleKindBackup ScheduleKind = "backup"
)

// Valid reports whether k is one of the recognized schedule kinds.
func (k ScheduleKind) Valid() bool {
	return k == ScheduleKindSync || k == ScheduleKindBackup
}

// ScheduleStatus enumerates the DB-enforced values of
// calibre_schedules.last_status. 'running' is recorded while a tick is
// in-flight so a crashed scheduler leaves a diagnosable footprint.
type ScheduleStatus string

const (
	// ScheduleStatusSuccess indicates the last tick completed without error.
	ScheduleStatusSuccess ScheduleStatus = "success"
	// ScheduleStatusFailure indicates the last tick returned an error.
	ScheduleStatusFailure ScheduleStatus = "failure"
	// ScheduleStatusSkipped indicates the last tick was skipped (for
	// example because another run was already in progress).
	ScheduleStatusSkipped ScheduleStatus = "skipped"
	// ScheduleStatusRunning indicates a tick is currently in flight.
	ScheduleStatusRunning ScheduleStatus = "running"
)

// CalibreSchedule describes a cron- or interval-driven job tied to a library.
// Exactly one of Cron or IntervalSeconds must be non-nil (enforced by DB
// CHECK). NextRunAt and LastRunAt use *UnixTime to model nullability; note
// that UnixTime's zero-value is already treated as NULL by its driver.Valuer
// implementation, but pointer form makes nullability explicit in JSON and
// avoids any ambiguity when a caller deliberately wants to clear the field.
type CalibreSchedule struct {
	ID              int64           `json:"id"`
	LibraryID       int64           `json:"libraryId"`
	Kind            ScheduleKind    `json:"kind"`
	Cron            *string         `json:"cron,omitempty"`
	IntervalSeconds *int64          `json:"intervalSeconds,omitempty"`
	Enabled         bool            `json:"enabled"`
	NextRunAt       *UnixTime       `json:"nextRunAt,omitempty"`
	LastRunAt       *UnixTime       `json:"lastRunAt,omitempty"`
	LastStatus      *ScheduleStatus `json:"lastStatus,omitempty"`
	LastError       *string         `json:"lastError,omitempty"`
	CreatedAt       UnixTime        `json:"createdAt"`
	UpdatedAt       UnixTime        `json:"updatedAt"`
	Generation      string          `json:"-"`
}

// Validate reports whether the schedule's invariants hold. It mirrors the DB
// CHECK constraints so the Go side can reject malformed rows before they
// reach SQLite.
func (s *CalibreSchedule) Validate() error {
	if s == nil {
		return fmt.Errorf("calibre schedule: nil receiver")
	}
	if !s.Kind.Valid() {
		return fmt.Errorf("calibre schedule: kind %q must be one of sync|backup", s.Kind)
	}
	hasCron := s.Cron != nil
	hasInterval := s.IntervalSeconds != nil
	if hasCron == hasInterval {
		return fmt.Errorf("calibre schedule: exactly one of cron or intervalSeconds must be set")
	}
	if hasCron && *s.Cron == "" {
		return fmt.Errorf("calibre schedule: cron must be non-empty when set")
	}
	if hasInterval && *s.IntervalSeconds < 60 {
		return fmt.Errorf("calibre schedule: intervalSeconds %d is below 60s floor", *s.IntervalSeconds)
	}
	if s.LastStatus != nil {
		switch *s.LastStatus {
		case ScheduleStatusSuccess, ScheduleStatusFailure,
			ScheduleStatusSkipped, ScheduleStatusRunning:
		default:
			return fmt.Errorf("calibre schedule: lastStatus %q is not a recognized value", *s.LastStatus)
		}
	}
	return nil
}

// CalibreOverlapRow is a single row of the calibre_book_overlap view: the set
// of libraries that currently contain a given book_id.
type CalibreOverlapRow struct {
	BookID       int64   `json:"bookId"`
	LibraryIDs   []int64 `json:"libraryIds"`
	LibraryCount int     `json:"libraryCount"`
}

// BookVersion is a distilled "version" of a logical book: one distinct
// file_hash value observed across any presence row for that book_id, with the
// time range during which the hash was seen and the set of libraries that
// observed it. It is a read-only projection used by the overlap UI to answer
// "how many distinct byte-identical copies of this logical book exist in the
// fleet, and where did they come from?"
type BookVersion struct {
	// Hash is the canonical lowercase-hex SHA-256 digest shared by every
	// presence row in this group.
	Hash string `json:"hash"`
	// FirstSeenAt is the earliest observed_at across all presence rows for
	// this (book_id, file_hash) pair.
	FirstSeenAt UnixTime `json:"firstSeenAt"`
	// LastSeenAt is the latest observed_at across all presence rows for this
	// (book_id, file_hash) pair.
	LastSeenAt UnixTime `json:"lastSeenAt"`
	// LibraryIDs is the set of libraries (sorted ascending) that have
	// observed this exact hash for this book.
	LibraryIDs []int64 `json:"libraryIds"`
}

// UnmarshalLibraryIDs parses the JSON-encoded library_ids column emitted by
// the calibre_book_overlap view into a []int64. It exists so repo code that
// scans the view has a single, tested parsing site.
//
// Input comes from SQL `json_group_array(DISTINCT library_id)`, so the
// helper does NOT dedupe on its own -- duplicates should be impossible
// upstream. If a synthetic or hand-built caller passes a JSON array with
// repeats (e.g. `[1,1,2]`), the repeats are preserved verbatim; any
// dedup is the caller's responsibility. Literal `null` is treated like
// an absent value and returns `(nil, nil)`. Any non-array JSON such as a
// bare number or object returns an unmarshal error, as does a numeric
// value that overflows int64.
func UnmarshalLibraryIDs(s string) ([]int64, error) {
	if s == "" || s == "null" {
		return nil, nil
	}
	var ids []int64
	if err := json.Unmarshal([]byte(s), &ids); err != nil {
		return nil, fmt.Errorf("calibre overlap: parse library_ids %q: %w", s, err)
	}
	return ids, nil
}
