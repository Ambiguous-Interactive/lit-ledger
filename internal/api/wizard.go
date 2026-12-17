package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

const (
	wizardStateKey     = "wizard_state"
	wizardCompletedKey = "wizard_completed"
)

type updateStepRequest struct {
	StepData map[string]any `json:"stepData"`
}

// WizardHandler handles HTTP requests for the setup wizard.
type WizardHandler struct {
	configSvc *services.ConfigService
}

// NewWizardHandler returns a WizardHandler backed by the given config service.
func NewWizardHandler(configSvc *services.ConfigService) *WizardHandler {
	requireNonNilDependency("NewWizardHandler", "ConfigService", configSvc)
	return &WizardHandler{configSvc: configSvc}
}

// GetState returns the current wizard state. If no state exists yet, a default
// initial state is returned.
func (h *WizardHandler) GetState(c *echo.Context) error {
	ctx := c.Request().Context()

	state, repaired, err := h.loadState(ctx)
	if err != nil {
		return handleError(c, err)
	}
	if repaired {
		c.Logger().Warn("wizard state invariant was repaired while loading state")
	}

	return c.JSON(http.StatusOK, ItemResponse[config.WizardState]{Data: *state})
}

// UpdateStep updates a specific wizard step with the provided data.
func (h *WizardHandler) UpdateStep(c *echo.Context) error {
	ctx := c.Request().Context()
	stepParam := c.Param("step")
	step := config.WizardStep(stepParam)

	state, repaired, err := h.loadState(ctx)
	if err != nil {
		return handleError(c, err)
	}
	if repaired {
		c.Logger().Warn("wizard state invariant was repaired before update")
	}

	if !state.IsValidStep(step) {
		return handleError(c, &services.ValidationError{
			Field: "step",
			// stepParam is caller-supplied path segment input; echoing it
			// back names the rejected value.
			Message: clientSafeMessage(fmt.Sprintf("invalid wizard step %q", stepParam)),
		})
	}

	if state.Completed && step != config.StepComplete {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"wizard update rejected after completion: requested_step=%q current_step=%q",
			step,
			state.CurrentStep,
		))
		return handleError(c, &services.ValidationError{
			Field:   "step",
			Message: "wizard is already completed; only \"complete\" can be updated",
		})
	}

	if !state.CanNavigateTo(step) {
		return handleError(c, &services.ValidationError{
			Field: "step",
			// stepParam is caller input; state.CurrentStep is a validated
			// server-authored enum value. Both are safe to echo back.
			Message: clientSafeMessage(fmt.Sprintf("cannot navigate to step %q from current step %q", stepParam, state.CurrentStep)),
		})
	}

	var req updateStepRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	if ensureWizardStepDataInitialized(state) {
		c.Logger().Warn("wizard state stepData map was nil before update; initialized empty map")
	}

	for k, v := range req.StepData {
		state.StepData[k] = v
	}

	// For the calibre step we batch the calibre_enabled row with the wizard
	// state write so a crash between them cannot desynchronise persisted
	// state. extractedCalibreEnabled is nil when the payload does not carry a
	// calibre.enabled flag (no-op).
	var extractedCalibreEnabled *string
	if step == config.StepCalibre {
		val, err := extractCalibreEnabledFromStepData(req.StepData)
		if err != nil {
			return handleError(c, err)
		}
		extractedCalibreEnabled = val
	}

	state.CurrentStep = step

	if step == config.StepComplete {
		state.Completed = true
		state.CurrentStep = config.StepComplete
		if err := h.saveCompletedState(ctx, state, extractedCalibreEnabled); err != nil {
			return handleError(c, err)
		}
	} else if err := h.saveState(ctx, state, extractedCalibreEnabled); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[config.WizardState]{Data: *state})
}

// loadState reads the wizard state from app_config, returning a new default
// state if none exists yet.
func (h *WizardHandler) loadState(ctx context.Context) (*config.WizardState, bool, error) {
	cfg, err := h.configSvc.Get(ctx, wizardStateKey)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			state := config.NewWizardState()
			repaired := ensureWizardStepDataInitialized(state)
			completionFlag, repairedFlag, flagErr := h.loadCompletionFlag(ctx)
			if flagErr != nil {
				return nil, false, flagErr
			}
			repaired = repaired || repairedFlag
			if reconcileWizardCompletionState(state, completionFlag) {
				if saveErr := h.saveCompletedState(ctx, state, nil); saveErr != nil {
					return nil, false, fmt.Errorf("repairing wizard completion invariant: %w", saveErr)
				}
				repaired = true
			}
			return state, repaired, nil
		}
		return nil, false, fmt.Errorf("loading wizard state: %w", err)
	}

	var state config.WizardState
	if err := json.Unmarshal([]byte(cfg.Value), &state); err != nil {
		return nil, false, fmt.Errorf("unmarshalling wizard state: %w", err)
	}
	repaired := ensureWizardStepDataInitialized(&state)

	completionFlag, repairedFlag, err := h.loadCompletionFlag(ctx)
	if err != nil {
		return nil, false, err
	}
	repaired = repaired || repairedFlag

	if reconcileWizardCompletionState(&state, completionFlag) {
		if saveErr := h.saveCompletedState(ctx, &state, nil); saveErr != nil {
			return nil, false, fmt.Errorf("repairing wizard completion invariant: %w", saveErr)
		}
		repaired = true
	}

	return &state, repaired, nil
}

func (h *WizardHandler) loadCompletionFlag(ctx context.Context) (bool, bool, error) {
	completedCfg, err := h.configSvc.Get(ctx, wizardCompletedKey)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("loading wizard completion flag: %w", err)
	}

	completed, err := strconv.ParseBool(strings.TrimSpace(completedCfg.Value))
	if err != nil {
		if setErr := h.configSvc.Set(ctx, wizardCompletedKey, "false"); setErr != nil {
			return false, false, fmt.Errorf(
				"parsing wizard completion flag %q: %w (also failed to reset flag: %v)",
				completedCfg.Value,
				err,
				setErr,
			)
		}
		return false, true, nil
	}

	return completed, false, nil
}

func reconcileWizardCompletionState(state *config.WizardState, completionFlag bool) bool {
	shouldBeCompleted := completionFlag || state.Completed || state.CurrentStep == config.StepComplete
	if !shouldBeCompleted {
		return false
	}

	if state.Completed && state.CurrentStep == config.StepComplete {
		return false
	}

	state.Completed = true
	state.CurrentStep = config.StepComplete
	return true
}

func ensureWizardStepDataInitialized(state *config.WizardState) bool {
	if state.StepData != nil {
		return false
	}
	state.StepData = make(map[string]any)
	return true
}

// extractCalibreEnabledFromStepData inspects stepData["calibre"]["enabled"]
// and returns the string form ("true"/"false") to be persisted under
// config.AppConfigKeyCalibreEnabled, or nil when the flag is absent or the
// enclosing "calibre" object is absent / the wrong shape. Non-bool, non-string
// values (null, numbers, arrays, objects) are treated as "no flag present"
// rather than validation errors: wizard steps legitimately carry unrelated
// sub-objects, and rejecting a step purely because some neighbouring JSON is
// exotic would break clients that submit extra fields.
//
// Returning an error is reserved for a STRING value that cannot be parsed as
// a boolean, which is an actionable mistake callers should see.
func extractCalibreEnabledFromStepData(stepData map[string]any) (*string, error) {
	raw, ok := stepData["calibre"]
	if !ok {
		return nil, nil
	}
	calibreMap, ok := raw.(map[string]any)
	if !ok {
		return nil, nil
	}
	enabledRaw, ok := calibreMap["enabled"]
	if !ok {
		return nil, nil
	}

	switch v := enabledRaw.(type) {
	case bool:
		s := strconv.FormatBool(v)
		return &s, nil
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		if lower != "true" && lower != "false" {
			return nil, &services.ValidationError{
				Field: "stepData.calibre.enabled",
				// v is caller-supplied JSON string input; echo via %q to
				// name the rejected value.
				Message: clientSafeMessage(fmt.Sprintf("must be \"true\" or \"false\", got %q", v)),
			}
		}
		return &lower, nil
	default:
		// Null, numbers, arrays, objects — treat as "no flag present".
		return nil, nil
	}
}

// saveState persists the wizard state as JSON to app_config. If
// calibreEnabled is non-nil, both writes happen in a single transaction so a
// crash between them cannot desynchronise persisted state.
func (h *WizardHandler) saveState(ctx context.Context, state *config.WizardState, calibreEnabled *string) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshalling wizard state: %w", err)
	}
	if calibreEnabled == nil {
		if err := h.configSvc.Set(ctx, wizardStateKey, string(data)); err != nil {
			return fmt.Errorf("saving wizard state: %w", err)
		}
		return nil
	}
	if err := h.configSvc.SetMany(ctx, map[string]string{
		wizardStateKey:                    string(data),
		config.AppConfigKeyCalibreEnabled: *calibreEnabled,
	}); err != nil {
		return fmt.Errorf("saving wizard state: %w", err)
	}
	return nil
}

// saveCompletedState atomically persists wizard state, the completion flag,
// and optionally the calibre_enabled flag in a single transaction.
func (h *WizardHandler) saveCompletedState(ctx context.Context, state *config.WizardState, calibreEnabled *string) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshalling completed wizard state: %w", err)
	}

	entries := map[string]string{
		wizardStateKey:     string(data),
		wizardCompletedKey: "true",
	}
	if calibreEnabled != nil {
		entries[config.AppConfigKeyCalibreEnabled] = *calibreEnabled
	}

	if err := h.configSvc.SetMany(ctx, entries); err != nil {
		return fmt.Errorf("saving completed wizard state: %w", err)
	}

	return nil
}
