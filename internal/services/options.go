package services

import (
	"io"
	"log/slog"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// discardLogger returns a no-op slog.Logger used as the default for
// services that have not been wired with [WithLogger]. The returned
// logger drops every record into io.Discard so production wiring can
// always rely on a non-nil receiver without an explicit nil check at
// every call site.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Option is the cross-service functional-option type used by entity-CRUD
// constructors that want to opt in to optional collaborators (currently
// just the in-process [eventbus.Bus]). The pattern mirrors the one
// pioneered by [NewNotificationService]: each constructor accepts
// `...Option`, applies the slice in order, and ignores options whose
// target setter is not implemented by the receiver. Forward compatibility
// — adding a new option does not require touching every existing
// constructor.
//
// Options are applied via private setter interfaces (e.g. [busSetter]).
// A service that does not implement the setter for a given option is
// silently skipped, so passing [WithBus] to a service that has no bus
// hook is a no-op rather than a compile-time error. This keeps the
// router wiring uniform: every entity-CRUD service receives the same
// `services.WithBus(bus)` option from [internal/api.RegisterRoutes].
type Option func(svc any)

// busSetter is the unexported interface implemented by services that
// accept an [eventbus.Bus] via the [WithBus] option. The interface is
// intentionally package-private so external packages cannot satisfy it
// and inject a bus through the [Option] surface.
type busSetter interface {
	setBus(*eventbus.Bus)
}

// loggerSetter is the unexported interface implemented by services that
// accept a [*slog.Logger] via the [WithLogger] option. Mirrors
// [busSetter] so the same Option surface composes uniformly across
// constructors.
type loggerSetter interface {
	setLogger(*slog.Logger)
}

// leaseSetter is the unexported interface implemented by the background
// services that coordinate DB-backed exclusive job leases via the
// [WithJobLeases] option. Package-private for the same reason as
// [busSetter]: external packages cannot satisfy it and inject a lease
// repository through the Option surface.
type leaseSetter interface {
	setJobLeases(*db.JobLeaseRepository)
}

// WithJobLeases wires the given [*db.JobLeaseRepository] into every
// background service that coordinates its work through an exclusive job
// lease (calibre scheduler, source scheduler, enrichment worker, identity
// cleanup). Pass nil to keep those services leaseless (the default, used
// by tests and embedded runs). The option is a no-op for services that do
// not implement the lease setter.
func WithJobLeases(leases *db.JobLeaseRepository) Option {
	return func(svc any) {
		if leases == nil {
			return
		}
		if setter, ok := svc.(leaseSetter); ok {
			setter.setJobLeases(leases)
		}
	}
}

// WithLogger wires the given [*slog.Logger] into any service whose
// constructor accepts [Option]s and that implements the package-private
// logger setter. Pass nil to keep the service's default no-op logger
// (the project rule 11 idiom). The option is a no-op for services that
// do not implement a logger hook, so the same option slice can be
// threaded through heterogeneous constructors at the router layer
// without per-service branching.
func WithLogger(logger *slog.Logger) Option {
	return func(svc any) {
		if logger == nil {
			return
		}
		if setter, ok := svc.(loggerSetter); ok {
			setter.setLogger(logger)
		}
	}
}

// WithBus wires the given [eventbus.Bus] into any service whose
// constructor accepts [Option]s and that implements the package-private
// bus setter. Pass nil to leave the bus unset (the default). The option
// is a no-op for services that do not have a bus hook, so the same
// option slice can be threaded through heterogeneous constructors at
// the router layer without per-service branching.
func WithBus(bus *eventbus.Bus) Option {
	return func(svc any) {
		if bus == nil {
			return
		}
		if setter, ok := svc.(busSetter); ok {
			setter.setBus(bus)
		}
	}
}

// applyOptions applies opts to svc, skipping nil entries. Constructors
// call this immediately after building the zero-value service struct so
// that subsequent fields (e.g. derived caches) can observe option
// effects.
func applyOptions(svc any, opts []Option) {
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		opt(svc)
	}
}
