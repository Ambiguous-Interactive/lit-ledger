package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/labstack/echo/v5"
)

// EnsureTriggerer is the narrow surface the Ensure / Restart handlers
// need from the dependency reconciler. The interface lets tests
// substitute a recording fake without spinning up the supervising
// goroutine; production wiring passes a *deps.Reconciler.
type EnsureTriggerer interface {
	TriggerEnsure(ctx context.Context, depID string) (deps.Phase, error)
}

type phaseSnapshotter interface {
	PhaseSnapshotFor(depID string) deps.PhaseSnapshot
}

// remediationKindDevNoSupervisor identifies the actionable hint we attach
// to a DepStatus when an auto-mode dep fails because the dev environment
// has no supervisor running. The frontend renders a "Copy command" banner
// keyed off this string; keep it stable across releases.
const remediationKindDevNoSupervisor = "dev-no-supervisor"

// remediationKindHostBindMissing identifies the actionable hint we attach
// to a DepStatus when the supervisor forwarded a bind source the host
// docker daemon could not resolve ("bind source path does not exist").
// The fix is operator-side compose config (set SUPERVISOR_*_HOST_PATH to
// a host filesystem path) so we do NOT ship a Command — the frontend
// renders a doc link instead. Stable wire string across releases.
const remediationKindHostBindMissing = "host-bind-missing"

// remediationKindDepRuntimeSpecIncompatible identifies failures where the
// supervisor-managed container spec is too strict for the upstream image
// (for example, a read-only rootfs or noexec tmpfs breaking startup).
const remediationKindDepRuntimeSpecIncompatible = "dep-runtime-spec-incompatible"

// remediationKindDepDataDirUnwritable identifies failures where the dep can
// start in principle but cannot write required bootstrap state into its
// persistent data directory.
const remediationKindDepDataDirUnwritable = "dep-data-dir-unwritable"

// remediationKindDepRestartLoop identifies failures where the container is
// trapped in Docker restart policy churn and needs the operator to inspect the
// latest state/log diagnostics rather than retry blindly.
const remediationKindDepRestartLoop = "dep-restart-loop"

// hostBindMissingDocURL points the frontend at the runbook describing
// the SUPERVISOR_*_HOST_PATH contract. The lit-ledger app does not serve
// `/docs/...` as a static route today, so the wire payload links at the
// canonical GitHub blob URL — the runbook is checked into the repo at
// `docs/runbooks/supervisor-host-bind.md` and the GitHub view renders
// markdown in-browser. If a future release adds a server-side `/docs/`
// route, swap this to the relative path; both ends rendezvous on this
// constant.
const hostBindMissingDocURL = "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/supervisor-host-bind.md"

const depRuntimeSpecDocURL = "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/supervisor-dep-runtime-spec.md"

const depDataDirUnwritableDocURL = "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/supervisor-dep-data-dir.md"

const depRestartLoopDocURL = "https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/docs/runbooks/supervisor-dep-restart-loop.md"

// devSupervisorRemediationCommand is the operator-facing command line that
// the remediation banner offers as a one-click copy. Centralised here so
// the wire payload, the frontend rendering, and any future docs link stay
// in lockstep.
const devSupervisorRemediationCommand = "scripts/dev.sh --with-deps"

// Remediation is an optional, structured hint the API attaches to a
// DepStatus when the platform recognises a failure mode it can suggest a
// fix for. It is intentionally tiny — a stable Kind discriminator, an
// optional shell Command the operator can run, and an optional Doc link
// for richer guidance. The frontend keys its rendering off Kind so new
// remediation flavors can be added without breaking older clients.
//
// Kind values are stable across releases: "dev-no-supervisor" today,
// future kinds (e.g. "supervisor-restart-needed") will be appended. An
// empty Kind means "no remediation"; the field is omitempty on the
// containing DepStatus, so the wire payload only carries the field when
// there is something concrete to suggest.
type Remediation struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Doc     string `json:"doc,omitempty"`
}

// DepsHandler exposes the deps.Registry to HTTP clients via the
// /api/deps surface. It owns no state of its own beyond pointers to the
// shared Registry and HealthCache; both are constructed in
// RegisterRoutes (Phase 6) and reused by GET /api/system/status so the
// banner and the per-dep page agree on what the registry knows.
//
// The handler intentionally never exposes deps.Manager methods directly:
// every endpoint translates to a JSON-stable shape (DepStatus,
// DepEndpoint) so the wire payload stays decoupled from internal
// interface evolution. Phase 7's frontend types pin to those shapes.
type DepsHandler struct {
	reg        *deps.Registry
	cache      *deps.HealthCache
	reconciler EnsureTriggerer
	logger     *slog.Logger
}

// NewDepsHandler returns a DepsHandler backed by reg and cache. Both
// arguments are required: a nil Registry would make every request a
// 404 and a nil HealthCache would force every health probe to bypass
// the cache, hammering the supervisor. The constructor panics on a nil
// argument so misconfiguration surfaces at boot rather than under
// load. The guard is expressed via requireNonNilDependency to satisfy
// dependency_guard_test.go's AST audit.
//
// The Ensure / Restart routes additionally require a reconciler — wire
// it via [DepsHandler.WithReconciler] before registering those routes.
// Without a reconciler the routes return 503 (the lifecycle path is
// unavailable in this router instance).
func NewDepsHandler(reg *deps.Registry, cache *deps.HealthCache) *DepsHandler {
	requireNonNilDependency("NewDepsHandler", "reg", reg)
	requireNonNilDependency("NewDepsHandler", "cache", cache)
	return &DepsHandler{reg: reg, cache: cache, logger: slog.New(slog.DiscardHandler)}
}

// WithReconciler installs the lifecycle reconciler used by the Ensure
// and Restart handlers. Returns the receiver so router.go can chain
// the call. A nil reconciler clears the field; the affected routes
// then return 503.
func (h *DepsHandler) WithReconciler(rec EnsureTriggerer) *DepsHandler {
	h.reconciler = rec
	return h
}

// WithLogger installs an slog.Logger used for warn-level diagnostics
// inside the Restart handler (Stop failure is logged but does not
// short-circuit the subsequent TriggerEnsure call). A nil logger is
// silently ignored.
func (h *DepsHandler) WithLogger(logger *slog.Logger) *DepsHandler {
	if logger != nil {
		h.logger = logger
	}
	return h
}

// DepStatus is the JSON-stable per-dep payload for /api/deps and
// /api/deps/:id. It is a flattened projection of the Manager surface,
// designed so the frontend can render a card per dep without re-running
// derivations.
//
// JSON field order is alphabetical within the struct definition; the Go
// compiler emits keys in declaration order so the wire payload's key
// order matches what readers expect.
//
// Mode is derived from Manager.DefaultMode (the configured value the
// registry observes today). The richer "Reported vs Effective" pair
// lives on Health, so /api/system/status can render an honest banner
// when an auto-mode dep silently falls back to external.
type DepStatus struct {
	ID          string       `json:"id"`
	EnabledKey  string       `json:"enabledKey"`
	ModeKey     string       `json:"modeKey,omitempty"`
	Mode        string       `json:"mode"`
	Health      deps.Health  `json:"health"`
	Endpoint    DepEndpoint  `json:"endpoint"`
	Remediation *Remediation `json:"remediation,omitempty"`
}

// DepEndpoint mirrors Manager.Endpoint()'s (url, ready, reason) tuple
// in JSON-friendly form. URL is omitempty so the wire stays clean for
// not-yet-running deps; Reason carries the operator-facing explanation
// when Ready is false.
type DepEndpoint struct {
	URL    string `json:"url,omitempty"`
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
}

// List handles GET /api/deps. Returns a paged-shape envelope with one
// DepStatus per registered Manager (including disabled ones — the
// frontend renders disabled cards as "off"). Health is computed via
// CheckedHealth so concurrent requests share the same cached snapshot.
//
// The slice is already sorted by Registry.All (DependencyID lexical
// order); the handler does not re-sort.
func (h *DepsHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	entries := h.reg.AllEntries()
	out := make([]DepStatus, 0, len(entries))
	for _, entry := range entries {
		out = append(out, h.buildStatus(c, entry.ID, entry.Manager))
	}
	return c.JSON(http.StatusOK, ListResponse[DepStatus]{
		Data: out,
		Meta: unpagedListMetadata(len(out)),
	})
}

// Get handles GET /api/deps/:id. Returns 404 when no Manager is
// registered under id. Mirror of List for a single dep.
func (h *DepsHandler) Get(c *echo.Context) error {
	id := c.Param("id")
	m, ok := h.reg.Get(id)
	if !ok {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[DepStatus]{Data: h.buildStatus(c, id, m)})
}

// buildStatus is the shared projection from Manager → DepStatus used
// by both List and Get. Health is fetched via CheckedHealthForID so the
// cache absorbs duplicate hits when multiple endpoints fire in close
// succession (the Settings page mounts /api/deps and
// /api/system/status simultaneously).
func (h *DepsHandler) buildStatus(c *echo.Context, depID string, m deps.Manager) (status DepStatus) {
	status = DepStatus{
		ID:       depID,
		Health:   deps.Health{Healthy: false, Reason: "dependency manager unavailable"},
		Endpoint: DepEndpoint{Ready: false, Reason: "dependency manager unavailable"},
	}
	defer func() {
		if rec := recover(); rec != nil {
			reason := "dependency manager panicked"
			status.Health = deps.Health{Healthy: false, Reason: reason}
			status.Endpoint = DepEndpoint{Ready: false, Reason: reason}
			status.Remediation = remediationForHealth(status.Health)
			h.logger.Error("deps status projection panicked",
				slog.String("dep", depID),
				slog.Any("recovered", rec),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()
	keys := m.SettingKeys()
	health := deps.CheckedHealthForID(c.Request().Context(), depID, m, h.cache)
	if snapshotter, ok := h.reconciler.(phaseSnapshotter); ok {
		overlayHealthPhase(&health, snapshotter.PhaseSnapshotFor(depID))
	}
	url, ready, reason := m.Endpoint()
	mode := string(m.DefaultMode())
	return DepStatus{
		ID:          depID,
		EnabledKey:  keys.EnabledKey,
		ModeKey:     keys.ModeKey,
		Mode:        mode,
		Health:      health,
		Endpoint:    DepEndpoint{URL: url, Ready: ready, Reason: reason},
		Remediation: remediationForHealth(health),
	}
}

func overlayHealthPhase(health *deps.Health, snapshot deps.PhaseSnapshot) {
	if health == nil {
		return
	}
	if snapshot.Phase != "" {
		health.Phase = snapshot.Phase
	}
	if !snapshot.AttemptStartedAt.IsZero() {
		health.AttemptStartedAt = snapshot.AttemptStartedAt
	}
	if !health.Healthy && snapshot.Reason != "" {
		health.Reason = snapshot.Reason
	}
}

// remediationForHealth inspects the health snapshot and returns a
// Remediation when the failure shape matches a known dev-environment
// pitfall. Today the only recognised pattern is the "dial unix" error
// that surfaces when the supervisor RPC socket is missing — operators in
// dev mode hit this constantly because `scripts/dev.sh` historically did
// not start the supervisor. Returning nil (the common case) leaves the
// DepStatus.Remediation field absent on the wire.
//
// The load-bearing field for gating is `health.Reported` — the mode the
// operator (or the dev fallback wrapper) actually told the manager to
// use. We deliberately do NOT consult Manager.DefaultMode() here: a
// manager whose default is auto but whose Reported value is external
// should NOT carry a "go start the supervisor" hint, because the
// operator already opted out. Conversely, if a future dep ships with
// a non-auto default but the operator (or dev fallback) flipped Reported
// to auto, we DO want the hint to fire — so the Reported gate is the
// only one that matters.
func remediationForHealth(health deps.Health) *Remediation {
	if health.Healthy {
		return nil
	}
	if health.Reported != deps.ModeAuto {
		return nil
	}
	reason := health.Reason
	if strings.Contains(reason, "dial unix") {
		return &Remediation{
			Kind:    remediationKindDevNoSupervisor,
			Command: devSupervisorRemediationCommand,
		}
	}
	// Host-bind misconfig: the supervisor passed a bind source the host
	// docker daemon could not resolve. Surface a doc link rather than a
	// Command — the fix is operator-side compose config edits, not a
	// one-line shell snippet. Match against the docker daemon's exact
	// "bind source path does not exist" phrase, which the supervisor
	// forwards verbatim through the Health.Reason field.
	//
	// Daemon error string assumption: "bind source path does not exist"
	// is a stable phrase from moby/moby (see container/container.go
	// BindMountInvalidSource). If docker rephrases, update both this
	// branch and the test fixture in deps_test.go.
	if strings.Contains(reason, "bind source path does not exist") {
		return &Remediation{
			Kind: remediationKindHostBindMissing,
			Doc:  hostBindMissingDocURL,
		}
	}
	if strings.Contains(reason, "kind="+supervisor.FailureKindRuntimeSpecIncompatible) ||
		reasonContainsAny(reason,
			"Read-only file system",
			"/run/s6/basedir/bin/init: Permission denied",
			"s6-applyuidgid",
			"set supplementary group list",
			"chown failed",
			"/run/dbus",
			"dbus-daemon",
		) {
		return &Remediation{
			Kind: remediationKindDepRuntimeSpecIncompatible,
			Doc:  depRuntimeSpecDocURL,
		}
	}
	if strings.Contains(reason, "kind="+supervisor.FailureKindDataDirUnwritable) ||
		reasonContainsAny(reason,
			"open /root/.ollama/id_ed25519: permission denied",
			"open /config/",
		) {
		return &Remediation{
			Kind: remediationKindDepDataDirUnwritable,
			Doc:  depDataDirUnwritableDocURL,
		}
	}
	if strings.Contains(reason, "kind="+supervisor.FailureKindRestartLoop) ||
		reasonContainsAny(reason,
			"state=restarting",
			"restartCount=",
		) {
		return &Remediation{
			Kind: remediationKindDepRestartLoop,
			Doc:  depRestartLoopDocURL,
		}
	}
	return nil
}

func reasonContainsAny(reason string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(reason, needle) {
			return true
		}
	}
	return false
}

// EnsureResponse is the JSON body returned by Ensure / Restart. Phase
// is the terminal lifecycle phase the reconciler reached (typically
// "starting" on success or "failed" on supervisor RPC error). Reason
// echoes the dep's failure mode when the response carries a non-2xx
// status; success responses omit it.
type EnsureResponse struct {
	Phase  string `json:"phase"`
	Reason string `json:"reason,omitempty"`
}

// Ensure handles POST /api/deps/:id/ensure. The handler dispatches to
// the reconciler's TriggerEnsure path which bypasses the per-dep
// backoff gate. Responses:
//
//   - 200 {phase: "starting"|"running"} on success.
//   - 404 when no Manager is registered under :id.
//   - 409 {phase: "disabled", reason} when the registry's EnabledFunc
//     reports the dep as disabled.
//   - 502 {phase: "failed", reason} when TriggerEnsure returned an
//     error from the supervisor RPC or EnsureRunning.
//   - 503 when the reconciler is not wired (router constructed
//     without dep lifecycle support).
func (h *DepsHandler) Ensure(c *echo.Context) error {
	id := c.Param("id")
	if h.reconciler == nil {
		return c.JSON(http.StatusServiceUnavailable, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusServiceUnavailable,
				Message: "dep lifecycle unavailable",
			},
		})
	}
	if _, ok := h.reg.Get(id); !ok {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	}
	if !h.reg.Enabled(id) {
		return c.JSON(http.StatusConflict, ItemResponse[EnsureResponse]{
			Data: EnsureResponse{
				Phase:  string(deps.PhaseDisabled),
				Reason: "dep is disabled",
			},
		})
	}
	phase, err := h.reconciler.TriggerEnsure(c.Request().Context(), id)
	if err != nil {
		// The reconciler returns a "manager %q not registered" error
		// only when the registry's Get path failed inside TriggerEnsure
		// — the handler-side precheck above already covers the typical
		// 404 case, but we mirror the mapping defensively in case the
		// registry mutates between the precheck and the call (e.g., a
		// future deregistration path). All other errors map to 502
		// because the supervisor RPC / EnsureRunning is the failure
		// surface the operator needs to act on.
		if strings.Contains(err.Error(), "not registered") {
			return c.JSON(http.StatusNotFound, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusNotFound,
					Message: "resource not found",
				},
			})
		}
		return c.JSON(http.StatusBadGateway, ItemResponse[EnsureResponse]{
			Data: EnsureResponse{
				Phase:  string(deps.PhaseFailed),
				Reason: err.Error(),
			},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[EnsureResponse]{Data: EnsureResponse{Phase: string(phase)}})
}

// Restart handles POST /api/deps/:id/restart. The handler stops the
// manager (best-effort: a Stop failure is logged but does not abort
// the request — the operator clicked Restart specifically because
// something is wrong) and then dispatches to TriggerEnsure. Responses
// match Ensure exactly.
func (h *DepsHandler) Restart(c *echo.Context) error {
	id := c.Param("id")
	if h.reconciler == nil {
		return c.JSON(http.StatusServiceUnavailable, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusServiceUnavailable,
				Message: "dep lifecycle unavailable",
			},
		})
	}
	m, ok := h.reg.Get(id)
	if !ok {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	}
	if !h.reg.Enabled(id) {
		return c.JSON(http.StatusConflict, ItemResponse[EnsureResponse]{
			Data: EnsureResponse{
				Phase:  string(deps.PhaseDisabled),
				Reason: "dep is disabled",
			},
		})
	}
	if err := h.stopForRestart(c.Request().Context(), id, m); err != nil && !errors.Is(err, context.Canceled) {
		h.logger.Warn("dep restart: Stop returned",
			slog.String("dep", id),
			slog.Any("err", err),
		)
	}
	phase, err := h.reconciler.TriggerEnsure(c.Request().Context(), id)
	if err != nil {
		if strings.Contains(err.Error(), "not registered") {
			return c.JSON(http.StatusNotFound, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusNotFound,
					Message: "resource not found",
				},
			})
		}
		return c.JSON(http.StatusBadGateway, ItemResponse[EnsureResponse]{
			Data: EnsureResponse{
				Phase:  string(deps.PhaseFailed),
				Reason: err.Error(),
			},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[EnsureResponse]{Data: EnsureResponse{Phase: string(phase)}})
}

func (h *DepsHandler) stopForRestart(ctx context.Context, depID string, m deps.Manager) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			h.logger.Error("dep restart: Stop panicked",
				slog.String("dep", depID),
				slog.Any("recovered", rec),
				slog.String("stack", string(debug.Stack())),
			)
			err = nil
		}
	}()
	return m.Stop(ctx)
}
