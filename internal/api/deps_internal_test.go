package api

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
)

// TestRemediationForHealth_FiresOnReportedAutoEvenIfDefaultExternal pins
// the contract that the load-bearing field in remediationForHealth is
// `health.Reported` (the mode the operator or dev-fallback wrapper
// actually told the manager to use), NOT Manager.DefaultMode().
//
// The previous implementation also gated on `mode == ModeAuto` (where
// `mode` was Manager.DefaultMode()) — that guard was dead code given
// today's calibre/ollama defaults (both auto), but a future dep could
// ship with a non-auto default and still observe an auto Reported
// (e.g. operator override, or a dev-fallback wrapper that flips the
// stored value the other way). The remediation MUST still fire in that
// case, so we drop the dead `mode` parameter entirely and assert the
// surviving Reported gate is the only check.
func TestRemediationForHealth_FiresOnReportedAutoEvenIfDefaultExternal(t *testing.T) {
	t.Parallel()

	// A hypothetical dep whose DefaultMode would have been external in
	// the old signature, but whose Reported snapshot says auto. The new
	// signature has no `mode` parameter, so this test exists primarily
	// as a regression guard against re-introducing a default-mode gate.
	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    "auto-host enabled but supervisor RPC unreachable: dial unix /tmp/missing.sock: connect: no such file or directory",
	})
	if got == nil {
		t.Fatalf("expected non-nil remediation when health.Reported=auto with dial-unix reason")
	}
	if got.Kind != remediationKindDevNoSupervisor {
		t.Errorf("kind = %q, want %q", got.Kind, remediationKindDevNoSupervisor)
	}
	if got.Command != devSupervisorRemediationCommand {
		t.Errorf("command = %q, want %q", got.Command, devSupervisorRemediationCommand)
	}
}

// TestRemediationForHealth_NoFireWhenReportedExternal mirrors the gate
// from the public _test.go suite but exercises the helper directly to
// pin behavior without going through Echo. Reported=external must NOT
// fire the dev-no-supervisor banner regardless of reason text.
func TestRemediationForHealth_NoFireWhenReportedExternal(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeExternal,
		Effective: deps.ModeExternal,
		Healthy:   false,
		Reason:    "ollama at \"unix:///tmp/ollama.sock\" unreachable: dial unix /tmp/ollama.sock: connect: refused",
	})
	if got != nil {
		t.Errorf("remediation = %+v, want nil for Reported=external", got)
	}
}

// TestRemediationForHealth_NoFireWhenHealthy is the trivial guard:
// healthy snapshots never carry a remediation regardless of what
// Reported says.
func TestRemediationForHealth_NoFireWhenHealthy(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   true,
	})
	if got != nil {
		t.Errorf("remediation = %+v, want nil for healthy snapshot", got)
	}
}

// TestRemediationForHealth_HostBindMissingFires pins the post-cutover
// host-bind-missing branch: an auto-mode dep whose Reason carries the
// docker daemon's "bind source path does not exist" phrase MUST surface
// a host-bind-missing remediation pointing at the runbook. The Command
// stays empty (the fix is operator-side compose config, not a one-line
// shell snippet).
func TestRemediationForHealth_HostBindMissingFires(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    "dep EnsureRunning failed: Error response from daemon: invalid mount config for type \"bind\": bind source path does not exist: /var/lib/lit-ledger/calibre-config",
	})
	if got == nil {
		t.Fatalf("expected non-nil remediation when Reason mentions \"bind source path does not exist\"")
	}
	if got.Kind != remediationKindHostBindMissing {
		t.Errorf("kind = %q, want %q", got.Kind, remediationKindHostBindMissing)
	}
	if got.Doc != hostBindMissingDocURL {
		t.Errorf("doc = %q, want %q", got.Doc, hostBindMissingDocURL)
	}
	if got.Command != "" {
		t.Errorf("command = %q, want empty (fix is operator-side compose config, not a shell command)", got.Command)
	}
}

// TestRemediationForHealth_HostBindMissingNoFireWhenExternal pins the
// mode gate symmetrically with the dial-unix branch: an external-mode
// dep whose reason happens to mention "bind source path does not exist"
// must NOT carry a host-bind-missing remediation (the host-bind contract
// only governs supervisor-managed deps).
//
// We deliberately reuse the EXACT Reason string from the positive case
// (TestRemediationForHealth_HostBindMissingFires) so the only difference
// between the two snapshots is the Reported mode. This pins the gating
// logic precisely: if remediationForHealth ever accidentally keys on
// Effective instead of Reported, or if a future refactor reworded the
// reason and the test reworded with it, the false-positive risk would
// remain hidden. With identical Reason text, only the mode field can
// flip the outcome.
func TestRemediationForHealth_HostBindMissingNoFireWhenExternal(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeExternal,
		Effective: deps.ModeExternal,
		Healthy:   false,
		Reason:    "dep EnsureRunning failed: Error response from daemon: invalid mount config for type \"bind\": bind source path does not exist: /var/lib/lit-ledger/calibre-config",
	})
	if got != nil {
		t.Errorf("remediation = %+v, want nil for Reported=external", got)
	}
}

func TestRemediationForHealth_DepRuntimeSpecIncompatibleFires(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    `supervisor Status failed: supervisor: container "lit-ledger-calibre" is restarting (kind=runtime-spec-incompatible state=restarting restartCount=7 exitCode=126 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/calibre-config->/config(rw)] logTail="/package/admin/s6-overlay-3.2.1.0/libexec/stage0: 87: exec: /run/s6/basedir/bin/init: Permission denied")`,
	})
	if got == nil {
		t.Fatal("expected remediation for runtime-spec incompatible dep")
	}
	if got.Kind != remediationKindDepRuntimeSpecIncompatible {
		t.Fatalf("kind = %q, want %q", got.Kind, remediationKindDepRuntimeSpecIncompatible)
	}
	if got.Doc != depRuntimeSpecDocURL {
		t.Fatalf("doc = %q, want %q", got.Doc, depRuntimeSpecDocURL)
	}
	if got.Command != "" {
		t.Fatalf("command = %q, want empty", got.Command)
	}
}

func TestRemediationForHealth_DepDataDirUnwritableFires(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    `supervisor Status failed: supervisor: container "lit-ledger-ollama" is not running (kind=data-dir-unwritable state=exited restartCount=2 exitCode=1 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/ollama->/root/.ollama(rw)] logTail="Error: open /root/.ollama/id_ed25519: permission denied")`,
	})
	if got == nil {
		t.Fatal("expected remediation for unwritable data dir")
	}
	if got.Kind != remediationKindDepDataDirUnwritable {
		t.Fatalf("kind = %q, want %q", got.Kind, remediationKindDepDataDirUnwritable)
	}
	if got.Doc != depDataDirUnwritableDocURL {
		t.Fatalf("doc = %q, want %q", got.Doc, depDataDirUnwritableDocURL)
	}
}

func TestRemediationForHealth_DepRestartLoopFires(t *testing.T) {
	t.Parallel()

	got := remediationForHealth(deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    `supervisor Status failed: supervisor: container "lit-ledger-calibre" is restarting (kind=restart-loop state=restarting restartCount=7 exitCode=126 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/calibre-config->/config(rw)])`,
	})
	if got == nil {
		t.Fatal("expected remediation for restart loop")
	}
	if got.Kind != remediationKindDepRestartLoop {
		t.Fatalf("kind = %q, want %q", got.Kind, remediationKindDepRestartLoop)
	}
	if got.Doc != depRestartLoopDocURL {
		t.Fatalf("doc = %q, want %q", got.Doc, depRestartLoopDocURL)
	}
}
