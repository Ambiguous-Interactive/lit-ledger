package services

import (
	"context"
	"fmt"
	"strconv"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// MergeStrategyBlankWins is the safe per-field write strategy used by
// the bulk enrichment apply path: only fill empty book fields, never
// overwrite a curated value. Mirrors the per-book EnrichmentPanel's
// "Keep current" default.
const MergeStrategyBlankWins = "blank-wins"

// MergeStrategyConfidentOverwrite tells the bulk apply path to replace
// a non-empty book field with the enrichment value when the
// contributing candidate's per-field confidence is >= policy.Floor.
const MergeStrategyConfidentOverwrite = "confident-overwrite"

// BulkApplyPolicy bundles the two knobs that govern bulk-apply
// behavior. Floor is the confidence floor below which a candidate is
// audited as low-confidence and the apply is skipped (Floor=0 disables
// the check entirely). Strategy is one of [MergeStrategyBlankWins] or
// [MergeStrategyConfidentOverwrite]. Construct via
// [EnrichmentService.BulkApplyPolicy] which reads the per-process
// settings; the bulk job worker caches the resolved policy ONCE per
// job to avoid racing per-book reads against an operator editing the
// settings mid-run.
//
// Zero-value contract: an empty Strategy ("") is treated as
// [MergeStrategyBlankWins] by [EnrichmentService.ApplyMergedToBook]
// for backwards compatibility (the apply path's
// `policy.Strategy != MergeStrategyConfidentOverwrite` short-circuit
// covers the empty case). New code should construct policies
// EXPLICITLY via [EnrichmentService.BulkApplyPolicy] (process-wide
// defaults) or [DefaultBulkApplyPolicy] (package defaults) so the
// reader can see the floor + strategy at the call site and the
// "what happens with the zero value?" question never has to be
// asked.
type BulkApplyPolicy struct {
	Floor    float64
	Strategy string
}

// DefaultBulkApplyPolicy returns the package-default bulk-apply
// policy: the per-book floor is [metadata.DefaultBulkConfidenceFloor]
// and the strategy is the safe [MergeStrategyBlankWins]. Used by
// tests + callers that want a self-documenting "construct the
// default" call site rather than the bare zero value
// [BulkApplyPolicy]{}, whose meaning depends on the apply path's
// "empty strategy means blank-wins" interpretation.
func DefaultBulkApplyPolicy() BulkApplyPolicy {
	return BulkApplyPolicy{
		Floor:    metadata.DefaultBulkConfidenceFloor,
		Strategy: MergeStrategyBlankWins,
	}
}

// EnrichmentService provides business logic for metadata enrichment operations.
type EnrichmentService struct {
	enricher     *metadata.Enricher
	metadataRepo *db.MetadataRepository
	bookRepo     *db.BookRepository
	authorRepo   *db.AuthorRepository

	// bus is optional; when non-nil, ApplyMergedToBook publishes a
	// [eventbus.TopicBooks] update event after a successful book write so
	// the bulk enrichment worker stops bypassing the realtime invalidation
	// pipeline. Every publish is `s.bus != nil` guarded so nil-bus tests
	// keep working unchanged.
	bus *eventbus.Bus

	// configRepo is optional; when non-nil, [BulkApplyPolicy] reads
	// per-process overrides for the confidence floor and merge strategy
	// from app_config. Nil-safe: a missing repo returns the package
	// defaults (DefaultBulkConfidenceFloor + MergeStrategyBlankWins) so
	// tests that construct the service without the wiring keep working.
	configRepo enrichmentConfigRepo
}

// enrichmentConfigRepo is the minimal subset of *db.ConfigRepository the
// service consumes for policy reads. Defining it here lets tests inject
// a stub without standing up the full SQLite + migrations stack and
// keeps the service free of a hard repo dependency.
type enrichmentConfigRepo interface {
	Get(ctx context.Context, key string) (*models.AppConfig, error)
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *EnrichmentService) setBus(bus *eventbus.Bus) { s.bus = bus }

// setConfigRepo implements enrichmentConfigRepoSetter so
// [WithConfigRepo] can attach a repo at construction time.
func (s *EnrichmentService) setConfigRepo(repo enrichmentConfigRepo) { s.configRepo = repo }

// WithConfigRepo wires a config repository into the EnrichmentService
// so [EnrichmentService.BulkApplyPolicy] can read per-process overrides
// for the bulk apply confidence floor and merge strategy. Pass nil to
// leave the repo unset (the default); the policy method then returns
// the package defaults. Mirrors the option pattern of [WithBus] /
// [WithLogger].
func WithConfigRepo(repo enrichmentConfigRepo) Option {
	return func(svc any) {
		if repo == nil {
			return
		}
		if setter, ok := svc.(enrichmentConfigRepoSetter); ok {
			setter.setConfigRepo(repo)
		}
	}
}

// enrichmentConfigRepoSetter is the unexported interface implemented by
// services that accept a config repo via [WithConfigRepo]. Mirrors
// [busSetter] / [loggerSetter] so the same Option surface composes
// uniformly across constructors.
type enrichmentConfigRepoSetter interface {
	setConfigRepo(enrichmentConfigRepo)
}

// BulkApplyPolicy resolves the effective bulk-apply policy from the
// process-wide settings (when wired via [WithConfigRepo]). Falls back
// to the package defaults when the repo is unset, missing the keys, or
// returns unparseable values — a startup misconfiguration cannot
// silently flip a long-running bulk job into "overwrite curated data"
// mode. Returns (DefaultBulkConfidenceFloor, MergeStrategyBlankWins)
// in every fallback path.
//
// The bulk job worker MUST cache this value at job start (NOT per
// book) so a race between an operator editing the setting and the
// per-book apply call cannot mid-job change the policy.
func (s *EnrichmentService) BulkApplyPolicy(ctx context.Context) BulkApplyPolicy {
	policy := BulkApplyPolicy{
		Floor:    metadata.DefaultBulkConfidenceFloor,
		Strategy: MergeStrategyBlankWins,
	}
	if s == nil || s.configRepo == nil {
		return policy
	}
	if row, err := s.configRepo.Get(ctx, "enrichment.bulk.confidence_floor"); err == nil && row != nil {
		if v, parseErr := strconv.ParseFloat(row.Value, 64); parseErr == nil && v >= 0.0 && v <= 1.0 {
			policy.Floor = v
		}
	}
	if row, err := s.configRepo.Get(ctx, "enrichment.bulk.merge_strategy"); err == nil && row != nil {
		switch row.Value {
		case MergeStrategyBlankWins, MergeStrategyConfidentOverwrite:
			policy.Strategy = row.Value
		}
	}
	return policy
}

// NewEnrichmentService returns an EnrichmentService backed by the given dependencies.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so bulk enrichment apply emits realtime events.
func NewEnrichmentService(enricher *metadata.Enricher, metadataRepo *db.MetadataRepository, bookRepo *db.BookRepository, authorRepo *db.AuthorRepository, opts ...Option) *EnrichmentService {
	svc := &EnrichmentService{
		enricher:     enricher,
		metadataRepo: metadataRepo,
		bookRepo:     bookRepo,
		authorRepo:   authorRepo,
	}
	applyOptions(svc, opts)
	return svc
}

// publishBookUpdated emits a [eventbus.TopicBooks] update event for the
// given book id. Used by [EnrichmentService.ApplyMergedToBook] after a
// successful book row update so the bulk enrichment worker no longer
// bypasses the realtime invalidation pipeline. The bus pointer is
// nil-checked so tests that construct the service without [WithBus]
// continue to work unchanged.
func (s *EnrichmentService) publishBookUpdated(ctx context.Context, bookID int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(bookID, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionUpdated,
		eventbus.WithResource("book", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"books", idStr},
			[]string{"books", idStr, "metadata-sources"},
			[]string{"readingStatus"},
		),
	)
	s.bus.Publish(ctx, evt)
}

// EnrichBook fetches metadata from all configured providers for the given book,
// stores sources for eligible results, and returns the enrichment result.
func (s *EnrichmentService) EnrichBook(ctx context.Context, bookID int64) (*metadata.EnrichmentResult, error) {
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}

	// Look for an ISBN identifier
	identifiers, err := s.metadataRepo.GetIdentifiersByBookID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching identifiers for book %d: %w", bookID, err)
	}

	var isbn string
	for _, ident := range identifiers {
		if ident.Type == "isbn13" || ident.Type == "isbn10" {
			isbn = ident.Value
			break
		}
	}

	// Determine first author (from book authors if available)
	var firstAuthor string
	authors, err := s.bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching book authors: %w", err)
	}
	if len(authors) > 0 {
		author, err := s.authorRepo.GetByID(ctx, authors[0].AuthorID)
		if err == nil {
			firstAuthor = author.Name
		}
	}

	if isbn == "" && book.Title == "" {
		return nil, &ValidationError{Field: "book", Message: "book has no ISBN or title to search by"}
	}

	result, err := s.enricher.Enrich(ctx, isbn, book.Title, firstAuthor)
	if err != nil {
		return nil, fmt.Errorf("enriching book %d: %w", bookID, err)
	}
	if result.NeedsISBNReview {
		return result, nil
	}

	// Atomically replace metadata sources
	var sources []*models.MetadataSource
	for _, sr := range result.Sources {
		if sr.Error != "" {
			continue
		}
		var externalID string
		if sr.Metadata != nil {
			switch sr.Source {
			case "openlibrary":
				externalID = sr.Metadata.OpenLibraryID
			case "google":
				externalID = sr.Metadata.GoogleID
			case "loc":
				externalID = sr.Metadata.LCCN
			}
		}
		src := &models.MetadataSource{
			BookID:     bookID,
			Source:     sr.Source,
			ExternalID: externalID,
			FetchedAt:  models.Now(),
			RawData:    sr.RawData,
		}
		sources = append(sources, src)
	}
	if err := s.metadataRepo.ReplaceSourcesByBookID(ctx, bookID, sources); err != nil {
		return nil, fmt.Errorf("replacing metadata sources for book %d: %w", bookID, err)
	}

	return result, nil
}

// GetEnrichmentSources returns the stored metadata sources for a book.
func (s *EnrichmentService) GetEnrichmentSources(ctx context.Context, bookID int64) ([]models.MetadataSource, error) {
	// Verify book exists
	if _, err := s.bookRepo.GetByID(ctx, bookID); err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}
	return s.metadataRepo.GetSourcesByBookID(ctx, bookID)
}

// SearchMetadata performs a metadata search without storing results. At least
// isbn or title must be provided.
func (s *EnrichmentService) SearchMetadata(ctx context.Context, isbn, title, author string) (*metadata.EnrichmentResult, error) {
	if isbn == "" && title == "" {
		return nil, &ValidationError{Field: "query", Message: "at least isbn or title must be provided"}
	}
	result, err := s.enricher.Enrich(ctx, isbn, title, author)
	if err != nil {
		return nil, fmt.Errorf("searching metadata: %w", err)
	}
	return result, nil
}
