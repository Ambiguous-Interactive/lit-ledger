// Package services activity_service.go aggregates "what's currently in
// flight" across the long-running job services so the /activity page
// can render every active job from a single endpoint.
//
// Two access patterns are supported:
//
//   - List(ctx) reads CURRENT state from the source-of-truth repos
//     (enrichment_jobs, calibre_sync_logs, mega_backup_records, deps
//     registry). This is what callers fetch on first connect.
//   - Subscribe(ctx) bridges relevant [eventbus.Bus] topics into a
//     channel of [ActivityEntry] values so subscribers see updates
//     without polling. The bus pushes UPDATES; List provides the
//     initial snapshot.
package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// ActivityEntry is the canonical wire shape for one in-flight job. The
// fields mirror what the <JobsPanel> renders against; the underlying
// service kind is encoded in Type ("enrichment_job", "calibre_sync",
// "mega_backup", "dep") so the activity panel can dispatch to the right
// renderer.
type ActivityEntry struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Status    string         `json:"status"`
	Progress  float64        `json:"progress"`
	StartedAt time.Time      `json:"startedAt"`
	ETA       *time.Time     `json:"eta,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// activityEnrichmentRepo is the minimal repo surface ActivityService
// needs from the enrichment service to project the active job (List) and
// to resolve a job's owning library for stream-frame audience filtering
// (GetJob). GetJob resolves a job by id regardless of its lifecycle
// state, so a terminal status frame for a just-finished job still
// resolves its library — GetActiveJob alone could not, since it returns
// nil once the job leaves the active set.
type activityEnrichmentRepo interface {
	GetActiveJob(ctx context.Context) (*models.EnrichmentJob, error)
	GetJob(ctx context.Context, id int64) (*models.EnrichmentJob, error)
}

// activityCalibreRepo is the minimal repo surface for active calibre
// syncs. The implementation is the *CalibreSyncService since both
// methods exist on the service-layer surface (ListLibraries +
// GetSyncStatus).
type activityCalibreRepo interface {
	ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error)
	GetSyncStatus(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error)
}

// activityBackupRepo is the minimal repo surface for active mega backups.
type activityBackupRepo interface {
	ListHistory(ctx context.Context, limit, offset int) ([]models.MegaBackupRecord, int, error)
}

// DepPhaseSource exposes the per-dep lifecycle phase the reconciler has
// recorded. The activity service overlays Phase / AttemptStartedAt onto
// each Manager's Health snapshot before the in-flight filter runs —
// production Manager.HealthCheck implementations DO NOT populate Phase
// (it lives in the reconciler's state map), so without an overlay the
// phase filter would silently drop every dep into PhaseIdle and the
// Activity feed would never surface a Pulling/Starting transition.
//
// *deps.Reconciler satisfies this interface; tests can substitute a
// fake to assert overlay-before-filter semantics without spinning up
// the supervising goroutine.
type DepPhaseSource interface {
	PhaseFor(depID string) deps.Phase
	AttemptStartedAt(depID string) time.Time
}

type depPhaseSnapshotSource interface {
	PhaseSnapshotFor(depID string) deps.PhaseSnapshot
}

// ActivityService aggregates active long-running jobs across services.
type ActivityService struct {
	enrichment activityEnrichmentRepo
	calibre    activityCalibreRepo
	backups    activityBackupRepo
	depsReg    *deps.Registry
	depsCache  *deps.HealthCache
	depsPhase  DepPhaseSource
	bus        *eventbus.Bus
	logger     *slog.Logger
}

// setLogger implements loggerSetter so [WithLogger] can wire activity
// aggregation diagnostics through the same router logger as the underlying
// long-running services.
func (s *ActivityService) setLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// NewActivityService builds an ActivityService. Any repository may be
// nil; List silently skips a section whose repo is unwired so a
// minimal-router boot does not require every service. The bus argument
// is REQUIRED: Subscribe panics on nil, but List works without it.
//
// phaseSource is the dep lifecycle phase oracle. When non-nil, the
// activity service overlays the reconciler-driven Phase /
// AttemptStartedAt onto each dep's Health snapshot BEFORE the
// Pulling/Starting filter — without this, production Manager.HealthCheck
// implementations would all report Phase="" and the filter would drop
// every dep. May be nil for legacy callers; in that case the activity
// service falls back to whatever Phase the Manager itself populates,
// which in practice means no deps surface at all.
func NewActivityService(
	enrichment activityEnrichmentRepo,
	calibre activityCalibreRepo,
	backups activityBackupRepo,
	depsReg *deps.Registry,
	depsCache *deps.HealthCache,
	phaseSource DepPhaseSource,
	bus *eventbus.Bus,
	opts ...Option,
) *ActivityService {
	svc := &ActivityService{
		enrichment: enrichment,
		calibre:    calibre,
		backups:    backups,
		depsReg:    depsReg,
		depsCache:  depsCache,
		depsPhase:  phaseSource,
		bus:        bus,
		logger:     discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// List returns the union of currently-active jobs the principal is
// authorized to see across every wired service. Errors from one section
// do NOT abort the whole list — a down-stream repo failure is logged and
// the section is skipped so the caller still sees the rest.
//
// Audience policy (mirrors the per-resource enforcement on the underlying
// routes so the aggregate feed cannot leak cross-library):
//   - Enrichment jobs are library-scoped: a job is visible only to a
//     library_admin of its owning library (instance admins administer
//     every library). This matches the per-library gate on the six
//     /api/enrichment/jobs/* routes.
//   - Calibre sync, mega backup, and dependency lifecycle are
//     instance-scoped operator activity with no per-library dimension,
//     so they are visible to instance admins only.
//
// A nil principal (unauthenticated) sees nothing. The HTTP handler
// rejects a missing principal before reaching here, so the nil guard is
// defence in depth.
func (s *ActivityService) List(ctx context.Context, principal *AuthPrincipal) ([]ActivityEntry, error) {
	if s == nil {
		return nil, nil
	}
	if principal == nil {
		return []ActivityEntry{}, nil
	}
	out := make([]ActivityEntry, 0, 4)

	if s.enrichment != nil {
		entry, libraryID, ok, err := s.fetchEnrichment(ctx)
		if err != nil {
			s.logger.Warn("activity service: skipping enrichment activity", slog.Any("err", err))
		} else if ok && principal.IsLibraryAdminOf(libraryID) {
			out = append(out, entry)
		}
	}
	if principal.InstanceAdmin {
		if s.calibre != nil {
			if entries, err := s.fetchCalibreSyncs(ctx); err != nil {
				s.logger.Warn("activity service: skipping calibre activity", slog.Any("err", err))
			} else if len(entries) > 0 {
				out = append(out, entries...)
			}
		}
		if s.backups != nil {
			if entry, ok, err := s.fetchActiveBackup(ctx); err != nil {
				s.logger.Warn("activity service: skipping backup activity", slog.Any("err", err))
			} else if ok {
				out = append(out, entry)
			}
		}
		if s.depsReg != nil {
			out = append(out, s.fetchDepEntries(ctx)...)
		}
	}
	return out, nil
}

// fetchEnrichment projects the active enrichment job into an
// ActivityEntry. The returned int64 is the job's owning library id (so
// the caller can apply the library_admin audience check); the bool is
// false when no active job exists.
func (s *ActivityService) fetchEnrichment(ctx context.Context) (ActivityEntry, int64, bool, error) {
	job, err := s.enrichment.GetActiveJob(ctx)
	if err != nil || job == nil {
		return ActivityEntry{}, 0, false, err
	}
	progress := 0.0
	if job.TotalBooks > 0 {
		progress = float64(job.ProcessedBooks) / float64(job.TotalBooks)
	}
	startedAt := job.CreatedAt.Time
	if job.StartedAt != nil {
		startedAt = job.StartedAt.Time
	}
	return ActivityEntry{
		Type:      enrichmentSubResource,
		ID:        strconv.FormatInt(job.ID, 10),
		Title:     fmt.Sprintf("Enrichment job #%d", job.ID),
		Status:    string(job.Status),
		Progress:  progress,
		StartedAt: startedAt,
		Detail: map[string]any{
			"jobId":          job.ID,
			"totalBooks":     job.TotalBooks,
			"processedBooks": job.ProcessedBooks,
			"succeededBooks": job.SucceededBooks,
			"failedBooks":    job.FailedBooks,
		},
	}, models.NormalizeLibraryIDForRead(job.LibraryID), true, nil
}

// fetchCalibreSyncs scans every Calibre library for an in-flight sync
// (status="running"). GetSyncStatus returns the most recent sync log
// per library; we surface only those whose status is still "running".
func (s *ActivityService) fetchCalibreSyncs(ctx context.Context) ([]ActivityEntry, error) {
	libs, err := s.calibre.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ActivityEntry, 0, len(libs))
	for i := range libs {
		lib := libs[i]
		log, err := s.calibre.GetSyncStatus(ctx, lib.ID)
		if err != nil {
			if !errors.Is(err, db.ErrNotFound) {
				s.logger.Warn("activity service: skipping calibre library sync status",
					slog.Int64("libraryID", lib.ID),
					slog.Any("err", err),
				)
			}
			continue
		}
		if log == nil {
			continue
		}
		if log.Status != "running" {
			continue
		}
		out = append(out, ActivityEntry{
			Type:      calibreSyncSubResource,
			ID:        strconv.FormatInt(log.ID, 10),
			Title:     fmt.Sprintf("Calibre sync: %s", lib.Name),
			Status:    log.Status,
			Progress:  0,
			StartedAt: log.StartedAt.Time,
			Detail: map[string]any{
				"libraryId":   lib.ID,
				"libraryName": lib.Name,
				"syncLogId":   log.ID,
			},
		})
	}
	return out, nil
}

// fetchActiveBackup returns the first running mega backup row. Mega
// backup is single-active by design, so a one-row scan is enough.
func (s *ActivityService) fetchActiveBackup(ctx context.Context) (ActivityEntry, bool, error) {
	records, _, err := s.backups.ListHistory(ctx, 5, 0)
	if err != nil {
		return ActivityEntry{}, false, err
	}
	for i := range records {
		r := records[i]
		if r.Status != "running" {
			continue
		}
		progress := 0.0
		if r.TotalFiles > 0 {
			progress = float64(r.FilesCopied) / float64(r.TotalFiles)
		}
		return ActivityEntry{
			Type:      megaBackupSubResource,
			ID:        strconv.FormatInt(r.ID, 10),
			Title:     fmt.Sprintf("Calibre library backup #%d", r.ID),
			Status:    r.Status,
			Progress:  progress,
			StartedAt: r.StartedAt.Time,
			Detail: map[string]any{
				"backupId":    r.ID,
				"backupType":  r.BackupType,
				"filesCopied": r.FilesCopied,
				"totalFiles":  r.TotalFiles,
			},
		}, true, nil
	}
	return ActivityEntry{}, false, nil
}

// depActivitySubResource is the [eventbus.Resource.Type] value used by
// dep state events.
const depActivitySubResource = "dep"

// fetchDepEntries projects in-flight deps into ActivityEntries.
//
// Semantic change (Wave 1, see plan section A "Activity feed
// correction"): only deps in [deps.PhasePulling] or [deps.PhaseStarting]
// are surfaced. PhaseRunning is steady-state success. PhaseIdle and
// PhaseDisabled are not work. PhaseFailed is reported via the dep
// status banner and the per-dep card; surfacing it as a permanently-0%
// activity row is what made the Activity page look hung. Filtering
// here keeps the Activity feed honest: only transitional states
// produce a row, and the row's Progress is computed from elapsed time
// since the attempt began so the bar moves while the pull is in
// flight.
//
// Progress is clamped to [0, 0.95] so the bar never reaches 100%
// before the dep actually flips to PhaseRunning (which removes the
// row entirely on the next snapshot).
func (s *ActivityService) fetchDepEntries(ctx context.Context) []ActivityEntry {
	entries := s.depsReg.AllEnabledEntries()
	out := make([]ActivityEntry, 0, len(entries))
	now := time.Now()
	for _, entry := range entries {
		depID := entry.ID
		health := deps.CheckedHealthForID(ctx, depID, entry.Manager, s.depsCache)
		var snapshot deps.PhaseSnapshot
		// Overlay reconciler-driven Phase / AttemptStartedAt onto the
		// snapshot. Production Manager.HealthCheck implementations do
		// NOT populate Phase — that state lives in the reconciler's per-
		// dep map (deps.Reconciler.PhaseFor / AttemptStartedAt). Without
		// this overlay every dep would land in PhaseIdle (the zero
		// value) and the filter below would drop them all, making the
		// Activity feed dep section dead in production.
		// Splice rationale: see DepPhaseSource doc comment and
		// .llm/skills/dependency-autohost/SKILL.md "Lifecycle invariant".
		if s.depsPhase != nil {
			if snapshotSource, ok := s.depsPhase.(depPhaseSnapshotSource); ok {
				snapshot = snapshotSource.PhaseSnapshotFor(depID)
			}
			overlayDepPhase(depID, &health, s.depsPhase)
		}
		phase := health.Phase
		if phase != deps.PhasePulling && phase != deps.PhaseStarting {
			continue
		}
		if health.Healthy {
			continue
		}
		startedAt := health.AttemptStartedAt
		if startedAt.IsZero() {
			startedAt = health.CheckedAt
		}
		if startedAt.IsZero() {
			startedAt = now
		}
		// Progress: time-since-attempt-started over the worst-case
		// pull deadline (5 minutes), clamped to [0, 0.95]. The
		// clamp guarantees the in-flight bar never asserts
		// completion; only the PhaseRunning transition (which
		// removes the row) signals done.
		const pullExpectedDuration = 5 * time.Minute
		progress := 0.0
		if elapsed := now.Sub(startedAt); elapsed > 0 {
			progress = float64(elapsed) / float64(pullExpectedDuration)
		}
		if progress < 0 {
			progress = 0
		}
		if progress > 0.95 {
			progress = 0.95
		}
		diagnostic := depDiagnostic(health)
		out = append(out, ActivityEntry{
			Type:      depActivitySubResource,
			ID:        depID,
			Title:     fmt.Sprintf("Dependency: %s", depID),
			Status:    string(phase),
			Progress:  progress,
			StartedAt: startedAt,
			Detail:    depActivityDetail(depID, phase, health, snapshot, diagnostic, now.Sub(startedAt)),
		})
	}
	return out
}

func depActivityDetail(depID string, phase deps.Phase, health deps.Health, snapshot deps.PhaseSnapshot, diagnostic string, elapsed time.Duration) map[string]any {
	detail := map[string]any{
		"depId":          depID,
		"phase":          string(phase),
		"reason":         health.Reason,
		"diagnostic":     diagnostic,
		"reported":       string(health.Reported),
		"effective":      string(health.Effective),
		"reportedMode":   string(health.Reported),
		"effectiveMode":  string(health.Effective),
		"elapsedSeconds": elapsed.Seconds(),
	}
	if !health.AttemptStartedAt.IsZero() {
		detail["attemptStartedAt"] = health.AttemptStartedAt
	}
	if !snapshot.PhaseUpdatedAt.IsZero() {
		detail["phaseUpdatedAt"] = snapshot.PhaseUpdatedAt
	}
	if !snapshot.NextAttemptAt.IsZero() {
		detail["nextAttemptAt"] = snapshot.NextAttemptAt
	}
	if snapshot.ConsecutiveFailures > 0 {
		detail["consecutiveFailures"] = snapshot.ConsecutiveFailures
	}
	if snapshot.EnsureDeadline > 0 {
		detail["ensureDeadlineSeconds"] = snapshot.EnsureDeadline.Seconds()
	}
	if snapshot.WarmupDeadline > 0 {
		detail["warmupDeadlineSeconds"] = snapshot.WarmupDeadline.Seconds()
	}
	return detail
}

func overlayDepPhase(depID string, health *deps.Health, source DepPhaseSource) {
	if health == nil || source == nil {
		return
	}
	if snapshotSource, ok := source.(depPhaseSnapshotSource); ok {
		snapshot := snapshotSource.PhaseSnapshotFor(depID)
		if snapshot.Phase != "" {
			health.Phase = snapshot.Phase
		}
		if !snapshot.AttemptStartedAt.IsZero() {
			health.AttemptStartedAt = snapshot.AttemptStartedAt
		}
		if snapshot.Reason != "" {
			health.Reason = snapshot.Reason
		}
		return
	}
	if reconcilerPhase := source.PhaseFor(depID); reconcilerPhase != "" {
		health.Phase = reconcilerPhase
	}
	if startedAt := source.AttemptStartedAt(depID); !startedAt.IsZero() {
		health.AttemptStartedAt = startedAt
	}
}

func depDiagnostic(health deps.Health) string {
	if health.Reason != "" {
		return health.Reason
	}
	switch health.Phase {
	case deps.PhasePulling:
		return "supervisor ensure is running; waiting for Docker image pull/create/start"
	case deps.PhaseStarting:
		return "supervisor ensure succeeded; waiting for dependency health check"
	default:
		return ""
	}
}

// activitySubscriberBuffer is the per-subscriber channel capacity used
// by Subscribe.
const activitySubscriberBuffer = 32

// Subscribe returns a channel that bridges [eventbus.TopicJobs] +
// [eventbus.TopicDeps] + [eventbus.TopicSchedules] events into
// [ActivityEntry] values the principal is authorized to see. The cancel
// function unregisters the subscriber and closes the channel. Subscribe
// returns an error if the service was constructed without a bus.
//
// Each projected frame passes through the same audience policy as List
// (see [ActivityService.entryVisibleTo]) before reaching the channel, so
// the stream cannot leak an activity a non-instance-admin could not see
// via the snapshot endpoint. A nil principal (unauthenticated) receives
// nothing; the HTTP handler rejects a missing principal before calling
// Subscribe, so this is defence in depth.
//
// The channel buffer is bounded; events that the bus dropped onto the
// underlying subscription will skip the dropped frames in the activity
// stream too. That is acceptable: the activity panel re-fetches via
// List on reconnect, so a dropped event never produces a permanent
// inconsistency.
func (s *ActivityService) Subscribe(ctx context.Context, principal *AuthPrincipal) (<-chan ActivityEntry, func(), error) {
	if s == nil || s.bus == nil {
		return nil, nil, fmt.Errorf("activity service: bus not configured")
	}
	topics := []string{
		eventbus.TopicJobs,
		eventbus.TopicDeps,
		eventbus.TopicSchedules,
	}
	_, evtCh, cancel := s.bus.Subscribe(topics, activitySubscriberBuffer)

	out := make(chan ActivityEntry, activitySubscriberBuffer)
	go func() {
		defer close(out)
		// libraryByJobID memoizes the immutable enrichment job → library
		// mapping for the lifetime of this subscriber, so a burst of
		// per-book progress frames for one job costs at most one GetJob
		// lookup. The cache is goroutine-local — one per connection,
		// garbage-collected when the stream ends — so it needs no locking.
		libraryByJobID := make(map[string]int64)
		for {
			select {
			case <-ctx.Done():
				return
			case evt, ok := <-evtCh:
				if !ok {
					return
				}
				entry, ok := projectEventToActivity(evt)
				if !ok {
					continue
				}
				if !s.entryVisibleTo(ctx, principal, entry, libraryByJobID) {
					continue
				}
				select {
				case out <- entry:
				default:
					// slow consumer: drop rather than block
				}
			}
		}
	}()
	return out, cancel, nil
}

// entryVisibleTo reports whether principal may see entry on the activity
// stream, applying the same audience policy as List: enrichment jobs are
// visible to a library_admin of the job's owning library (instance admins
// see every library), and every instance-scoped kind (calibre sync, mega
// backup, dep, schedule, or any unknown type) is instance-admin-only.
// Fails closed for a nil principal or an enrichment frame whose library
// cannot be resolved.
//
// cache memoizes job-id → library-id for the lifetime of the subscriber
// so a stream of per-book progress frames for one job triggers at most
// one repository lookup.
func (s *ActivityService) entryVisibleTo(ctx context.Context, principal *AuthPrincipal, entry ActivityEntry, cache map[string]int64) bool {
	if principal == nil {
		return false
	}
	if principal.InstanceAdmin {
		return true
	}
	if entry.Type == enrichmentSubResource {
		libraryID, ok := s.resolveEnrichmentLibrary(ctx, entry.ID, cache)
		if !ok {
			return false
		}
		return principal.IsLibraryAdminOf(libraryID)
	}
	// calibre_sync, mega_backup, dep, schedule, and any unknown kind are
	// instance-scoped: not visible to a non-instance-admin.
	return false
}

// resolveEnrichmentLibrary returns the owning library id of the
// enrichment job named by jobID (the [ActivityEntry.ID] string), reading
// through cache so repeated frames for one job avoid repeated lookups. A
// job's library is fixed at creation, so a cached value never goes stale.
// Returns ok=false on an unparseable id, a missing/deleted job, or a
// lookup error — every such case fails closed at the call site.
func (s *ActivityService) resolveEnrichmentLibrary(ctx context.Context, jobID string, cache map[string]int64) (int64, bool) {
	if cache != nil {
		if libraryID, ok := cache[jobID]; ok {
			return libraryID, true
		}
	}
	if s.enrichment == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(jobID, 10, 64)
	if err != nil {
		return 0, false
	}
	job, err := s.enrichment.GetJob(ctx, id)
	if err != nil || job == nil {
		return 0, false
	}
	libraryID := models.NormalizeLibraryIDForRead(job.LibraryID)
	if cache != nil {
		cache[jobID] = libraryID
	}
	return libraryID, true
}

// projectEventToActivity translates a generic [eventbus.Event] into an
// [ActivityEntry] when the event carries enough information to render
// one row. Events that do not project (an unknown sub-resource type,
// a missing payload) are silently skipped — the consumer's next List
// call surfaces the missing state on demand.
func projectEventToActivity(evt eventbus.Event) (ActivityEntry, bool) {
	if evt.Resource == nil {
		return ActivityEntry{}, false
	}
	entry := ActivityEntry{
		Type:      evt.Resource.Type,
		ID:        evt.Resource.ID,
		Status:    evt.Action,
		StartedAt: evt.Timestamp,
	}
	if len(evt.Payload) > 0 {
		var detail map[string]any
		if err := json.Unmarshal(evt.Payload, &detail); err == nil {
			entry.Detail = detail
			if status, ok := detail["status"].(string); ok && status != "" {
				entry.Status = status
			} else if entry.Type == depActivitySubResource {
				if phase, ok := detail["phase"].(string); ok && phase != "" {
					entry.Status = phase
				}
			}
			// Best-effort progress derivation when the payload carries
			// processed/total or filesCopied/totalFiles fields.
			if proc, ok := numericField(detail, "processed"); ok {
				if total, ok := numericField(detail, "total"); ok && total > 0 {
					entry.Progress = proc / total
				}
			} else if proc, ok := numericField(detail, "filesCopied"); ok {
				if total, ok := numericField(detail, "totalFiles"); ok && total > 0 {
					entry.Progress = proc / total
				}
			} else if proc, ok := numericField(detail, "processedBooks"); ok {
				if total, ok := numericField(detail, "totalBooks"); ok && total > 0 {
					entry.Progress = proc / total
				}
			}
		}
	}
	switch entry.Type {
	case enrichmentSubResource:
		entry.Title = "Enrichment job #" + entry.ID
	case calibreSyncSubResource:
		entry.Title = "Calibre sync " + entry.ID
	case megaBackupSubResource:
		entry.Title = "Calibre library backup #" + entry.ID
	case scheduleSubResource:
		entry.Title = "Schedule " + entry.ID
	case depActivitySubResource:
		entry.Title = "Dependency: " + entry.ID
	default:
		entry.Title = entry.Type + " " + entry.ID
	}
	return entry, true
}

// numericField extracts a numeric value from a JSON-decoded map. JSON
// numbers decode as float64; other shapes (string, nil, missing) return
// (0, false).
func numericField(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}
