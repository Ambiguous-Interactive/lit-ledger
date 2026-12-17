package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
	"github.com/labstack/echo/v5"
)

// resetRequest is the JSON body accepted by POST /api/config/reset.
//
// Empty Keys means "reset every Resetable=true setting"; an explicit list
// limits the operation to the named keys (each must be registered AND
// Resetable=true). IncludeSecrets opts into wiping SensSecret-classified
// settings as part of the reset; without it, secrets survive.
//
// TestOnly settings are NEVER reset, regardless of IncludeSecrets — the
// reset path will not surface them even when they would otherwise be
// eligible.
type resetRequest struct {
	Keys           []string `json:"keys,omitempty"`
	IncludeSecrets bool     `json:"includeSecrets,omitempty"`
}

// resetResponse carries the post-reset state of every key the operation
// rewrote. The map is empty when nothing was reset (no keys matched, or
// the registry contains no Resetable=true entries) — callers see a 200
// with an empty payload rather than a no-op error.
//
// Each value is the new app_config string-form, identical to what
// /api/config returns; clients can re-paint the Settings UI from this
// payload without re-fetching the list.
type resetResponse struct {
	Reset map[string]string `json:"reset"`
}

// configResetRateLimit caps client-driven reset traffic. The 10s
// cooldown matches the plan's "1 / 10 s per IP" policy. The cooldown is
// enforced on the FIRST hit (the IP becomes ineligible until cooldown
// elapses), which mirrors the existing unsafeAdmin / fs rate limiters'
// burst-of-one semantics.
const configResetCooldown = 10 * time.Second

// configResetMaxIPs caps the in-memory rate-limit table so a flood of
// distinct IPs cannot grow the map without bound. When the table hits
// this size, the oldest entries are evicted on the next sweep. 4096 is
// well under the kernel's typical conntrack table and well over what a
// real operator would ever generate.
const configResetMaxIPs = 4096

// resetRateLimiter is a tiny in-memory cooldown tracker: one entry per
// client IP, last-hit timestamp, lazily swept on every call. The store
// is unsynchronized except via mu — every read+write goes through
// allow(), which is the single mutator.
//
// Why hand-rolled (vs echo's middleware.RateLimiter): the existing
// router uses RateLimiter for filesystem and admin endpoints with a
// burst-aware policy; the reset endpoint wants strict cooldown
// semantics (one hit per 10s, no burst credit) and we want the limiter
// to be testable without spinning up the full router. A 30-line struct
// is cheaper than threading a third RateLimiter config and matches the
// plan's "small in-memory map" guidance.
type resetRateLimiter struct {
	mu       sync.Mutex
	cooldown time.Duration
	now      func() time.Time
	hits     map[string]time.Time
	maxSize  int
}

// newResetRateLimiter constructs a limiter with the given cooldown.
// A zero or negative cooldown falls back to configResetCooldown so a
// misconfigured caller cannot accidentally disable the limiter.
func newResetRateLimiter(cooldown time.Duration) *resetRateLimiter {
	if cooldown <= 0 {
		cooldown = configResetCooldown
	}
	return &resetRateLimiter{
		cooldown: cooldown,
		now:      time.Now,
		hits:     make(map[string]time.Time),
		maxSize:  configResetMaxIPs,
	}
}

// allow returns true and records the hit when identifier has not
// triggered the limiter within cooldown. Returns false (do NOT process
// the request) otherwise. An empty identifier disables rate-limiting
// for the call (matches the existing limiters' behavior when the IP
// extractor returns "").
func (l *resetRateLimiter) allow(identifier string) bool {
	if l == nil {
		return true
	}
	if identifier == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if last, ok := l.hits[identifier]; ok {
		if now.Sub(last) < l.cooldown {
			return false
		}
	}

	// Opportunistic eviction: when the table is at capacity, drop every
	// entry whose cooldown has already elapsed. This keeps the map
	// bounded under attack without taking on a background sweeper. Worst
	// case the call walks the entire map once — at maxSize=4096 that's
	// trivial and only happens at the threshold.
	if len(l.hits) >= l.maxSize {
		for ip, t := range l.hits {
			if now.Sub(t) >= l.cooldown {
				delete(l.hits, ip)
			}
		}
	}

	l.hits[identifier] = now
	return true
}

// refund clears the last-attempt timestamp for identifier so a future
// allow(identifier) call within the cooldown window succeeds. Use this
// when a request was rate-limit-counted but turned out to be malformed
// or otherwise non-meaningful (e.g. a bootstrap caller whose JSON failed
// to parse) so a legitimate retry within the cooldown is not punished
// for the operator's typo. A no-op on nil limiters and empty
// identifiers, mirroring allow().
func (l *resetRateLimiter) refund(identifier string) {
	if l == nil {
		return
	}
	if identifier == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, identifier)
}

// ConfigHandler.resetLimiter is the per-handler limiter. It is created
// lazily on first use so test callers that never trigger the reset path
// don't allocate the table.
//
// The field is added to ConfigHandler in this file to keep the resets
// concern out of config.go. The constructor in config.go does not need
// to change — Go zero-initializes the pointer to nil, and the lazy
// init in the handler entry guards it.

// rateLimiter returns the handler's reset rate limiter, creating it on
// first use. Lazy init keeps NewConfigHandler unchanged and lets tests
// that don't exercise the reset path skip the allocation.
func (h *ConfigHandler) rateLimiter() *resetRateLimiter {
	h.resetLimiterOnce.Do(func() {
		h.resetLimiter = newResetRateLimiter(configResetCooldown)
	})
	return h.resetLimiter
}

// rejectIfRateLimited writes a 429 response and returns true when the
// caller's IP is currently in cooldown. Handlers must check the return
// value and short-circuit when true.
//
// The bucket identifier comes from requestRateLimitIdentifier with
// trustProxyHeaders=false and nil trustedProxyCIDRs because the reset
// endpoint is documented as localhost-only — trusting forwarded headers
// here would let a single proxied attacker rotate IPs and bypass the
// cooldown. Using the shared helper also collapses loopback-family
// aliases (127/8, ::1, ::ffff:127.0.0.1) into one bucket so a local
// attacker cannot alternate between them to double the allowed rate.
func (h *ConfigHandler) rejectIfRateLimited(c *echo.Context) bool {
	limiter := h.rateLimiter()
	identifier := requestRateLimitIdentifier(c.Request(), false, nil)
	if limiter.allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited config reset request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

// ResetAll handles POST /api/config/reset.
//
// Body shape (resetRequest):
//   - empty Keys = reset every Resetable=true Setting in the registry
//     (excluding any Sensitivity >= SensRedactInList unless
//     IncludeSecrets=true; TestOnly always excluded).
//   - explicit Keys = restrict the operation to the named keys; any key
//     that is not registered, not Resetable, or TestOnly produces a
//     ValidationError (400) and aborts the operation. Credential keys
//     (Sensitivity >= SensRedactInList) in the explicit list are still
//     gated on IncludeSecrets.
//
// Credential semantics (canonical phrasing — kept in sync with
// `Defaults(includeSecrets)` in `internal/settings/registry.go` and
// ResetKey below): settings with `Sensitivity >= SensRedactInList`
// (credentials: API keys, tokens, secrets) are preserved across a
// reset unless the caller explicitly passes `IncludeSecrets=true`.
// The opt-in is the user's affirmative consent to wipe credentials,
// surfaced in the UI as the "Also wipe credentials" checkbox in
// <ResetConfirmDialog>.
//
// Bulk writes go through ConfigService.SetMany so the underlying repo
// applies them atomically; secret-default-empty keys (defaults that are
// nil or "") are deleted instead of upserted to mirror the wizard's
// "delete-on-reset" semantics for VAPID-style keys.
//
// Rate-limited at 1 hit / 10 s per client IP via the package-level
// resetRateLimiter; over-limit callers see HTTP 429.
func (h *ConfigHandler) ResetAll(c *echo.Context) error {
	if h.rejectIfRateLimited(c) {
		return nil
	}

	var req resetRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	defaults := settings.Defaults(req.IncludeSecrets)
	// Strip TestOnly entries up front. Defaults() does not honor TestOnly
	// (the registry exposes TestOnly entries for contract tests), but
	// the API surface MUST never reset them.
	for key := range defaults {
		s, ok := settings.Get(key)
		if !ok {
			continue
		}
		if s.TestOnly {
			delete(defaults, key)
		}
	}

	target := defaults
	if len(req.Keys) > 0 {
		target = make(map[string]string, len(req.Keys))
		seen := make(map[string]struct{}, len(req.Keys))
		for _, raw := range req.Keys {
			key := strings.TrimSpace(raw)
			if key == "" {
				return handleError(c, &services.ValidationError{
					Field:   "keys",
					Message: "must not contain empty entries",
				})
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}

			s, ok := settings.Get(key)
			if !ok {
				return handleError(c, &services.ValidationError{
					Field: "keys",
					// key is caller-supplied input; echoing the name back
					// is safe because the registry validated form.
					Message: clientSafeMessage(fmt.Sprintf("unknown setting %q", key)),
				})
			}
			if s.TestOnly {
				return handleError(c, &services.ValidationError{
					Field:   "keys",
					Message: clientSafeMessage(fmt.Sprintf("setting %q cannot be reset", key)),
				})
			}
			if !s.Resetable {
				return handleError(c, &services.ValidationError{
					Field:   "keys",
					Message: clientSafeMessage(fmt.Sprintf("setting %q cannot be reset", key)),
				})
			}
			value, present := defaults[key]
			if !present {
				if s.Sensitivity >= settings.SensRedactInList && !req.IncludeSecrets {
					return handleError(c, &services.ValidationError{
						Field:   "keys",
						Message: clientSafeMessage(fmt.Sprintf("setting %q is a credential; pass includeSecrets=true to reset", key)),
					})
				}
				// No default declared — treat as "delete the row".
				value = ""
			}
			target[key] = value
		}
	}

	return h.applyReset(c, target)
}

// ResetKey handles POST /api/config/:key/reset.
//
// Looks up the registered Setting; returns 404 when the key is not
// registered, 400 when Resetable=false or TestOnly.
//
// Credential semantics (canonical phrasing — kept in sync with
// `Defaults(includeSecrets)` in `internal/settings/registry.go` and
// ResetAll above): settings with `Sensitivity >= SensRedactInList`
// (credentials: API keys, tokens, secrets) are preserved across a
// reset unless the caller explicitly passes `includeSecrets=true`.
// The opt-in is the user's affirmative consent to wipe credentials.
// The wire format is the `?includeSecrets=true` query param ONLY (NOT
// a JSON body) — the frontend's `resetConfigKey` in
// `web/src/lib/api.ts` is locked to this shape by
// `web/src/lib/__tests__/api.test.ts`.
//
// Rate-limit policy is identical to ResetAll — the cooldown is shared
// across both endpoints so a caller that hits one cannot circumvent the
// limit by cycling to the other.
func (h *ConfigHandler) ResetKey(c *echo.Context) error {
	if h.rejectIfRateLimited(c) {
		return nil
	}

	key := strings.TrimSpace(c.Param("key"))
	if key == "" {
		return handleError(c, &services.ValidationError{Field: "key", Message: "is required"})
	}

	s, ok := settings.Get(key)
	if !ok {
		// Not a registered setting — 404, not 400. Mirrors the
		// services-level "ErrNotFound" branch in handleError.
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	}
	if s.TestOnly {
		return handleError(c, &services.ValidationError{
			Field:   "key",
			Message: clientSafeMessage(fmt.Sprintf("setting %q cannot be reset", key)),
		})
	}
	if !s.Resetable {
		return handleError(c, &services.ValidationError{
			Field:   "key",
			Message: clientSafeMessage(fmt.Sprintf("setting %q cannot be reset", key)),
		})
	}

	includeSecrets := strings.EqualFold(strings.TrimSpace(c.QueryParam("includeSecrets")), "true")
	if s.Sensitivity >= settings.SensRedactInList && !includeSecrets {
		return handleError(c, &services.ValidationError{
			Field:   "key",
			Message: clientSafeMessage(fmt.Sprintf("setting %q is a credential; pass includeSecrets=true to reset", key)),
		})
	}

	defaults := settings.Defaults(includeSecrets)
	value, present := defaults[key]
	if !present {
		// No declared default (e.g., a key whose Default==nil and
		// Required==true). Reset semantics for these is row-deletion.
		value = ""
	}

	target := map[string]string{key: value}
	return h.applyReset(c, target)
}

// applyReset is the shared bulk-apply path used by ResetAll and
// ResetKey. It atomically upserts every key whose default is non-empty
// via SetMany, and deletes every key whose default is empty (the
// "delete-on-reset" semantics for VAPID-style keys: empty default means
// "no canonical value" and the row should not exist).
//
// Returns the post-reset state via resetResponse.Reset; deletions show
// up as empty strings so a client can distinguish "not present" from
// "present with empty value" by cross-referencing /api/config.
func (h *ConfigHandler) applyReset(c *echo.Context, target map[string]string) error {
	if len(target) == 0 {
		return c.JSON(http.StatusOK, ItemResponse[resetResponse]{
			Data: resetResponse{Reset: map[string]string{}},
		})
	}

	ctx := c.Request().Context()

	// Partition into upserts (non-empty defaults) and deletes (empty
	// defaults). SetMany handles upserts atomically; Delete is invoked
	// per-key after — Phase 6 review can swap this for a SetManyOrDelete
	// repo helper if the partial-failure window matters in practice.
	upserts := make(map[string]string, len(target))
	deletes := make([]string, 0)
	for key, value := range target {
		if value == "" {
			deletes = append(deletes, key)
			continue
		}
		upserts[key] = value
	}

	if len(upserts) > 0 {
		if err := h.svc.SetMany(ctx, upserts); err != nil {
			return handleError(c, err)
		}
	}
	for _, key := range deletes {
		if err := h.svc.Delete(ctx, key); err != nil && !errors.Is(err, db.ErrNotFound) {
			return handleError(c, err)
		}
	}

	// Build the response from the post-reset state. We avoid a full
	// /api/config refetch because callers care only about the keys we
	// actually touched; the response shape is map[key]value with the
	// canonical default form (or "" for deletions).
	return c.JSON(http.StatusOK, ItemResponse[resetResponse]{
		Data: resetResponse{Reset: target},
	})
}

// listAfterRedaction is the registry-aware filter applied by
// ConfigHandler.List. Splitting it out keeps the handler small and lets
// tests exercise the filter directly.
//
// Behavior, per Phase 6 plan:
//
//   - Setting registered AND s.TestOnly == true: row OMITTED.
//   - Setting registered AND s.Sensitivity == SensSecret: row OMITTED.
//   - Setting registered AND s.Sensitivity == SensRedactInList: row
//     INCLUDED, Value rewritten to "***".
//   - Setting NOT registered (legacy keys): row INCLUDED unchanged.
//
// SensRedactInList replaces the entire value with the literal "***";
// callers needing the real value must hit GET /api/config/:key. The
// filter is non-destructive: it builds a fresh slice rather than
// mutating the input so caller-side state cannot leak into the
// response.
func listAfterRedaction(input []models.AppConfig) []models.AppConfig {
	out := make([]models.AppConfig, 0, len(input))
	for _, row := range input {
		s, ok := settings.Get(row.Key)
		if !ok {
			out = append(out, row)
			continue
		}
		if s.TestOnly {
			continue
		}
		switch s.Sensitivity {
		case settings.SensSecret:
			// never returned by list endpoints
			continue
		case settings.SensRedactInList:
			redacted := row
			redacted.Value = "***"
			out = append(out, redacted)
		default:
			out = append(out, row)
		}
	}
	return out
}
