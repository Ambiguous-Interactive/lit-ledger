// Package eventbus provides an in-process pub/sub bus that distributes
// structured Event values to topic-filtered subscribers. It is the spine of
// the lit-ledger realtime architecture: state-changing services publish
// events, and consumers (SSE handlers, OTEL exporters, in-memory ring
// buffers) fan out from the same source.
//
// The bus is constructed with [New] and injected as a dependency. There is
// no global singleton.
package eventbus

// Canonical topic names. Subscribers filter on these strings; producers
// MUST emit using one of the constants below so the routing surface stays
// finite and discoverable.
const (
	// TopicBooks covers create/update/delete events for the Book resource
	// and any resource embedded in a book record.
	TopicBooks = "books"
	// TopicLoans covers loan lifecycle events (created, returned, overdue).
	TopicLoans = "loans"
	// TopicContacts covers contact create/update/delete events.
	TopicContacts = "contacts"
	// TopicJobs covers progress and status events for long-running jobs
	// such as enrichment, calibre sync, and backups.
	TopicJobs = "jobs"
	// TopicDeps covers dependency-health changes from the supervisor and
	// dependency registry.
	TopicDeps = "deps"
	// TopicSystem covers process-wide system events (startup, shutdown,
	// configuration reloads).
	TopicSystem = "system"
	// TopicNotifications covers user-facing notifications mirrored from
	// the legacy NotificationService broadcast channel.
	TopicNotifications = "notifications"
	// TopicConfig covers configuration changes that consumers need to
	// observe to refresh cached values.
	TopicConfig = "config"
	// TopicSchedules covers scheduler create/update/delete events.
	TopicSchedules = "schedules"
	// TopicCalibreLibraries covers Calibre library create/update/delete
	// and connection-state events.
	TopicCalibreLibraries = "calibre_libraries"
	// TopicEbookSync covers ebook sync progress and completion events.
	TopicEbookSync = "ebook_sync"
	// TopicOTEL covers high-level OpenTelemetry passthrough events
	// surfaced to the in-app observability dashboard.
	TopicOTEL = "otel"
)

// KnownTopics enumerates every canonical topic. It is used by validation
// and tests; new topics MUST be added here when their constant is added.
var KnownTopics = []string{
	TopicBooks,
	TopicLoans,
	TopicContacts,
	TopicJobs,
	TopicDeps,
	TopicSystem,
	TopicNotifications,
	TopicConfig,
	TopicSchedules,
	TopicCalibreLibraries,
	TopicEbookSync,
	TopicOTEL,
}

// Canonical action verbs for [Event.Action]. Producers should prefer these
// values to keep the routing/UI surface predictable. Custom actions are
// permitted but should be used sparingly.
const (
	// ActionCreated denotes a newly persisted resource.
	ActionCreated = "created"
	// ActionUpdated denotes mutation of an existing resource.
	ActionUpdated = "updated"
	// ActionDeleted denotes resource removal.
	ActionDeleted = "deleted"
	// ActionProgress denotes incremental progress on a long-running job.
	ActionProgress = "progress"
	// ActionStatus denotes a status transition (e.g. dependency health,
	// job state) without a resource-level mutation.
	ActionStatus = "status"
)

// IsKnownTopic reports whether topic appears in [KnownTopics].
func IsKnownTopic(topic string) bool {
	for _, t := range KnownTopics {
		if t == topic {
			return true
		}
	}
	return false
}
