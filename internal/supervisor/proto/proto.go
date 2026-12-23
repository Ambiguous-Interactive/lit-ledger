// Package proto defines the wire types for the lit-ledger ⇄ supervisor RPC.
//
// The protocol is INTENTIONALLY MINIMAL. The supervisor is the security
// boundary that lets the lit-ledger main process stay socket-free; widening
// this surface re-introduces the very risks the sidecar exists to contain:
//
//   - Accepting user-controlled paths or image tags = command-injection /
//     arbitrary container launch.
//   - Accepting Action strings that aren't allowlisted = surprising verbs.
//   - Failing to validate DepID against an allowlist = arbitrary service
//     starts.
//
// Invariants enforced by internal/supervisor/rpc_contract_test.go:
//
//  1. Request has EXACTLY two fields (Action, DepID). Adding a field requires
//     a CHANGELOG entry plus a contract-test allowlist update plus a security
//     review.
//  2. AllActions enumerates every Action constant declared in this file.
//  3. The server.go handler dispatches ONLY the four canonical Actions.
//
// See .llm/skills/supervisor-rpc-contract/SKILL.md for the operator-facing
// description of these invariants.
package proto

import (
	"errors"
	"fmt"
	"regexp"
)

// depIDPattern is the canonical character-set rule for DepID. It is the
// same shape as DependencyID in internal/deps: lowercase alphanumerics,
// underscore, and hyphen, starting with a letter or digit, max length 31.
// Restricting the alphabet means DepID values can never contain shell
// metacharacters, path separators, or whitespace — defense in depth on
// top of the server-side allowlist check.
var depIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,30}$`)

// Action is the verb sent across the supervisor RPC. Only the values listed
// in AllActions are accepted; anything else is rejected at Validate() time.
//
// Adding a new Action requires:
//
//  1. Append the new constant below.
//  2. Append the new constant to AllActions.
//  3. Extend the switch in internal/supervisor/server.go to dispatch it.
//  4. Update internal/supervisor/rpc_contract_test.go's expected-action set.
//  5. Add a CHANGELOG entry.
type Action string

const (
	// ActionEnsure asks the supervisor to start the dep if it is not already
	// running, idempotently.
	ActionEnsure Action = "ensure"
	// ActionStop asks the supervisor to gracefully stop the dep.
	ActionStop Action = "stop"
	// ActionRestart asks the supervisor to restart the dep.
	ActionRestart Action = "restart"
	// ActionStatus asks the supervisor to report whether the dep is running
	// without changing its state.
	ActionStatus Action = "status"
)

// AllActions is the canonical allowlist of supervisor RPC verbs. The contract
// test (internal/supervisor/rpc_contract_test.go) enforces that this slice
// matches the Action constants 1:1; adding an action without updating the
// contract-test expected set fails CI.
var AllActions = []Action{
	ActionEnsure,
	ActionStop,
	ActionRestart,
	ActionStatus,
}

// Request is the JSON body of POST /rpc. It carries NO user-controlled paths,
// NO image tags, and NO extra args. Per-dep configuration (image tag, library
// path, mounts) lives in environment variables on the supervisor itself; the
// lit-ledger process cannot smuggle Docker arguments because it does not pass
// any.
//
// Adding a field is a security-sensitive change. Required steps before
// merging:
//
//  1. Update CHANGELOG.
//  2. Extend the allowlist in internal/supervisor/rpc_contract_test.go with
//     a rationale comment.
//  3. Security review.
type Request struct {
	// Action is the verb. Must be one of AllActions.
	Action Action `json:"action"`
	// DepID names the managed dependency. Must match one of the supervisor's
	// allowlisted DepIDs (see cmd/supervisor/main.go).
	DepID string `json:"depId"`
}

// Response is the JSON body returned from POST /rpc.
//
// Unlike Request, Response carries supervisor-derived information back to
// lit-ledger and is not part of the security boundary in the same way:
// lit-ledger trusts the supervisor; the supervisor does not trust lit-ledger.
// New response fields are still subject to the contract test for symmetry.
type Response struct {
	// Running reports whether the dep is currently running.
	Running bool `json:"running"`
	// Version is an opaque version string the supervisor reports for
	// observability (e.g. an image tag or container label). Empty if unknown.
	Version string `json:"version,omitempty"`
	// Endpoint is the in-cluster address lit-ledger should reach the dep at,
	// e.g. "https://lit-ledger-calibre:8181". Empty when not applicable
	// (Stop, certain Status responses).
	Endpoint string `json:"endpoint,omitempty"`
	// Error is a non-empty human-readable message when the supervisor could
	// not satisfy the request. The HTTP status code distinguishes
	// validation failures (400) from supervisor-internal failures (503).
	Error string `json:"error,omitempty"`
}

// Validate enforces the invariants on a Request: Action is in AllActions
// and DepID is non-empty AND matches the depIDPattern character set. DepID
// allowlist enforcement happens server-side; this only catches malformed
// payloads. Restricting the DepID character set defends against an
// attacker smuggling shell metacharacters into a DepID and any future
// server-side code that might forward DepID to a downstream system.
func (r Request) Validate() error {
	if r.DepID == "" {
		return errors.New("depId is required")
	}
	if !depIDPattern.MatchString(r.DepID) {
		return fmt.Errorf("depId %q has an invalid character set", r.DepID)
	}
	for _, allowed := range AllActions {
		if r.Action == allowed {
			return nil
		}
	}
	return fmt.Errorf("action %q is not in the allowlist", string(r.Action))
}
