package models

import (
	"encoding/json"
	"fmt"
)

// EnrichmentJobStatus enumerates the DB-enforced values of
// enrichment_jobs.status. Mirrors the CHECK list in migration
// 023_enrichment_jobs.sql.
type EnrichmentJobStatus string

const (
	// EnrichmentJobStatusQueued indicates the job has been enqueued but the
	// worker has not yet started it.
	EnrichmentJobStatusQueued EnrichmentJobStatus = "queued"
	// EnrichmentJobStatusRunning indicates the worker is actively processing
	// books for this job.
	EnrichmentJobStatusRunning EnrichmentJobStatus = "running"
	// EnrichmentJobStatusCompleted indicates every book in the job's
	// resolved set was processed (either succeeded or failed at the
	// per-book level).
	EnrichmentJobStatusCompleted EnrichmentJobStatus = "completed"
	// EnrichmentJobStatusFailed indicates the worker abandoned the job due
	// to an unrecoverable error (or process restart, via RepairOrphans).
	EnrichmentJobStatusFailed EnrichmentJobStatus = "failed"
	// EnrichmentJobStatusCancelled indicates an operator cancelled the job
	// before all books finished processing.
	EnrichmentJobStatusCancelled EnrichmentJobStatus = "cancelled"
)

// Valid reports whether s is one of the recognized enrichment job statuses.
func (s EnrichmentJobStatus) Valid() bool {
	switch s {
	case EnrichmentJobStatusQueued, EnrichmentJobStatusRunning,
		EnrichmentJobStatusCompleted, EnrichmentJobStatusFailed,
		EnrichmentJobStatusCancelled:
		return true
	}
	return false
}

// IsTerminal reports whether s represents a final state. Worker code uses
// this to decide whether a poll-loop iteration should keep watching the job.
func (s EnrichmentJobStatus) IsTerminal() bool {
	switch s {
	case EnrichmentJobStatusCompleted, EnrichmentJobStatusFailed,
		EnrichmentJobStatusCancelled:
		return true
	}
	return false
}

// EnrichmentJobBookStatus enumerates the per-book outcome values stored on
// enrichment_job_books.status. Mirrors the CHECK list in migration
// 023_enrichment_jobs.sql.
type EnrichmentJobBookStatus string

const (
	// EnrichmentJobBookStatusPending indicates the worker has not yet
	// reached this book.
	EnrichmentJobBookStatusPending EnrichmentJobBookStatus = "pending"
	// EnrichmentJobBookStatusSucceeded indicates the per-book enrichment
	// call returned without error.
	EnrichmentJobBookStatusSucceeded EnrichmentJobBookStatus = "succeeded"
	// EnrichmentJobBookStatusFailed indicates the per-book enrichment call
	// returned an error (or panicked); the per-book error message lives
	// in EnrichmentJobBook.Error.
	EnrichmentJobBookStatusFailed EnrichmentJobBookStatus = "failed"
	// EnrichmentJobBookStatusSkipped indicates the worker chose not to
	// enrich the book (e.g. cancellation observed before reaching it).
	EnrichmentJobBookStatusSkipped EnrichmentJobBookStatus = "skipped"
)

// Valid reports whether s is one of the recognized per-book statuses.
func (s EnrichmentJobBookStatus) Valid() bool {
	switch s {
	case EnrichmentJobBookStatusPending, EnrichmentJobBookStatusSucceeded,
		EnrichmentJobBookStatusFailed, EnrichmentJobBookStatusSkipped:
		return true
	}
	return false
}

// EnrichmentMissingField enumerates the per-field gaps the bulk enrichment
// filter can target. Adding a new member is a four-touchpoint change:
// this constant set, EnrichmentFilter.Validate, the SQL filter helper in
// internal/services/enrichment_job_service.go, and the TypeScript
// EnrichmentMissingField union in web/src/lib/types.ts.
const (
	// EnrichmentMissingCover targets books with no cover image (neither
	// CoverImagePath nor CoverImageURL set).
	EnrichmentMissingCover = "cover"
	// EnrichmentMissingDescription targets books with empty Description.
	EnrichmentMissingDescription = "description"
	// EnrichmentMissingPageCount targets books with PageCount=0.
	EnrichmentMissingPageCount = "pageCount"
	// EnrichmentMissingPublicationDate targets books with empty
	// PublicationDate.
	EnrichmentMissingPublicationDate = "publicationDate"
)

// EnrichmentFilter is the wire-format filter accepted by the bulk
// enrichment Enqueue endpoint. The filter is resolved to a stable book-id
// list at enqueue time so a book added mid-run is not surprise-included.
//
// Field semantics:
//   - BookIDs: explicit selection (multi-select path). When non-empty, all
//     other fields are ignored — the worker enriches exactly these books.
//   - MediaType / Source: registry-id filters (digital/physical/... and
//     calibre/librarything/...). Empty means no filter on that axis.
//   - AuthorContains / TitleContains: case-insensitive substring filter
//     on author name / book title.
//   - Missing: list of EnrichmentMissing* tokens; book matches when ANY
//     of the listed fields is empty. (Logical OR across the missing-fields
//     dimension; ANDed against the other dimensions.)
//
// An entirely empty filter is the friendliest default: it resolves to
// "every book in the library." Operators who want a smaller set use the
// Preview endpoint to inspect the count before enqueue.
type EnrichmentFilter struct {
	BookIDs        []int64  `json:"bookIds,omitempty"`
	MediaType      string   `json:"mediaType,omitempty"`
	Source         string   `json:"source,omitempty"`
	AuthorContains string   `json:"authorContains,omitempty"`
	TitleContains  string   `json:"titleContains,omitempty"`
	Missing        []string `json:"missing,omitempty"`
}

// Validate checks the filter for malformed entries. It does NOT validate
// MediaType / Source against the runtime registry — that lives in the
// service layer where the registries are imported.
func (f *EnrichmentFilter) Validate() error {
	if f == nil {
		return fmt.Errorf("enrichment filter: nil receiver")
	}
	for _, id := range f.BookIDs {
		if id <= 0 {
			return fmt.Errorf("enrichment filter: bookIds must be positive integers")
		}
	}
	for _, m := range f.Missing {
		switch m {
		case EnrichmentMissingCover, EnrichmentMissingDescription,
			EnrichmentMissingPageCount, EnrichmentMissingPublicationDate:
		default:
			return fmt.Errorf("enrichment filter: missing %q is not a recognized field", m)
		}
	}
	return nil
}

// MarshalJSON is implemented so a nil-typed receiver round-trips as `null`
// instead of crashing. The repository persists the JSON into filter_json;
// downstream callers re-decode via UnmarshalJSON.
//
// (Defined explicitly to keep the wire format frozen even if a future
// EnrichmentFilter field gains exotic JSON behavior.)
func (f *EnrichmentFilter) MarshalJSON() ([]byte, error) {
	if f == nil {
		return []byte("null"), nil
	}
	type alias EnrichmentFilter
	return json.Marshal((*alias)(f))
}

// EnrichmentJob is one row of the enrichment_jobs table augmented with a
// computed Progress field. The worker writes status transitions, the
// per-book counters, and the timestamp columns; everything else is set at
// enqueue time and never mutates.
//
// Progress is in the closed interval [0,1]; it is len(processed)/len(total)
// rounded to two decimal places by the JSON layer (operators see one
// decimal place of precision in the UI).
type EnrichmentJob struct {
	ID int64 `json:"id"`
	// LibraryID is the library the job is scoped to. Every job belongs to
	// exactly one library: the filter is resolved against only this library's
	// books at enqueue time, and the routes are per-library library-admin
	// enforced. Mirrors the library_id column added by migration
	// 043_enrichment_library_scope.sql (Postgres 047). Zero is treated as the
	// default library by the repository on write.
	LibraryID      int64               `json:"libraryId"`
	Status         EnrichmentJobStatus `json:"status"`
	Filter         EnrichmentFilter    `json:"filter"`
	TotalBooks     int                 `json:"totalBooks"`
	ProcessedBooks int                 `json:"processedBooks"`
	SucceededBooks int                 `json:"succeededBooks"`
	FailedBooks    int                 `json:"failedBooks"`
	CreatedAt      UnixTime            `json:"createdAt"`
	StartedAt      *UnixTime           `json:"startedAt,omitempty"`
	FinishedAt     *UnixTime           `json:"finishedAt,omitempty"`
	LastError      *string             `json:"lastError,omitempty"`
	Progress       float64             `json:"progress"`
	// ConfidenceFloor is the per-job override for the bulk apply
	// confidence floor. Nil means "fall back to the registered
	// settings.enrichment.bulk.confidence_floor value (and ultimately
	// metadata.DefaultBulkConfidenceFloor)". Mirrors the
	// confidence_floor column added by migration
	// 025_enrichment_jobs_policy_columns.sql.
	ConfidenceFloor *float64 `json:"confidenceFloor,omitempty"`
	// MergeStrategy is the per-job override for the bulk apply merge
	// strategy. Nil means "fall back to settings". Allowed values are
	// `blank-wins` and `confident-overwrite` — services.MergeStrategy*
	// constants are the canonical definition.
	MergeStrategy *string `json:"mergeStrategy,omitempty"`
}

// ComputeProgress sets Progress to ProcessedBooks/TotalBooks (or 0 when
// TotalBooks is 0). The repository invokes this on every read so callers
// never see a stale Progress field.
func (j *EnrichmentJob) ComputeProgress() {
	if j == nil {
		return
	}
	if j.TotalBooks <= 0 {
		j.Progress = 0
		return
	}
	j.Progress = float64(j.ProcessedBooks) / float64(j.TotalBooks)
}

// EnrichmentJobBook is one row of the enrichment_job_books child table.
// It records the per-book outcome and (on failure) the operator-facing
// error string so the UI can surface why a particular book did not enrich.
type EnrichmentJobBook struct {
	JobID       int64                   `json:"jobId"`
	BookID      int64                   `json:"bookId"`
	Status      EnrichmentJobBookStatus `json:"status"`
	Error       *string                 `json:"error,omitempty"`
	ProcessedAt *UnixTime               `json:"processedAt,omitempty"`
}
