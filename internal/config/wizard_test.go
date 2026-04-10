package config

import "testing"

func TestAllSteps(t *testing.T) {
	t.Parallel()

	want := []WizardStep{
		StepWelcome,
		StepDataDir,
		StepCalibre,
		StepImport,
		StepExternalAPIs,
		StepLLM,
		StepTheme,
		StepComplete,
	}

	got := AllSteps()
	if len(got) != len(want) {
		t.Fatalf("AllSteps() length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("AllSteps()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNewWizardState(t *testing.T) {
	t.Parallel()

	state := NewWizardState()
	if state.CurrentStep != StepWelcome {
		t.Fatalf("CurrentStep = %q, want %q", state.CurrentStep, StepWelcome)
	}
	if state.Completed {
		t.Fatal("Completed = true, want false")
	}
	if state.StepData == nil {
		t.Fatal("StepData is nil, want initialized map")
	}
}

func TestWizardStateStepIndex(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		step WizardStep
		want int
	}{
		{name: "first step", step: StepWelcome, want: 0},
		{name: "last step", step: StepComplete, want: 7},
		{name: "invalid step", step: WizardStep("not_a_step"), want: -1},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			state := &WizardState{CurrentStep: tc.step}
			if got := state.StepIndex(); got != tc.want {
				t.Fatalf("StepIndex() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestWizardStateIsValidStep(t *testing.T) {
	t.Parallel()

	state := &WizardState{CurrentStep: StepWelcome}
	tests := []struct {
		name string
		step WizardStep
		want bool
	}{
		{name: "valid", step: StepCalibre, want: true},
		{name: "invalid", step: WizardStep("skip_to_end"), want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := state.IsValidStep(tc.step); got != tc.want {
				t.Fatalf("IsValidStep(%q) = %v, want %v", tc.step, got, tc.want)
			}
		})
	}
}

func TestWizardStateCanNavigateTo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		from WizardStep
		to   WizardStep
		want bool
	}{
		{name: "same step", from: StepWelcome, to: StepWelcome, want: true},
		{name: "next step", from: StepWelcome, to: StepDataDir, want: true},
		{name: "previous step", from: StepImport, to: StepCalibre, want: true},
		{name: "skip ahead too far", from: StepWelcome, to: StepCalibre, want: false},
		{name: "invalid target", from: StepWelcome, to: WizardStep("invalid"), want: false},
		{name: "invalid current", from: WizardStep("invalid"), to: StepWelcome, want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			state := &WizardState{CurrentStep: tc.from}
			if got := state.CanNavigateTo(tc.to); got != tc.want {
				t.Fatalf("CanNavigateTo(%q -> %q) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestWizardStateCanNavigateToCompletedState(t *testing.T) {
	t.Parallel()

	state := &WizardState{
		CurrentStep: StepComplete,
		Completed:   true,
	}

	for _, step := range AllSteps() {
		step := step
		t.Run("completed_to_"+string(step), func(t *testing.T) {
			t.Parallel()
			want := step == StepComplete
			if got := state.CanNavigateTo(step); got != want {
				t.Fatalf("CanNavigateTo(%q) = %v, want %v", step, got, want)
			}
		})
	}
}

func TestWizardStepIndexConsistency(t *testing.T) {
	t.Parallel()

	seen := make(map[WizardStep]bool, len(wizardSteps))
	for _, step := range wizardSteps {
		if seen[step] {
			t.Fatalf("duplicate step %q in wizardSteps", step)
		}
		seen[step] = true
	}

	if len(wizardStepIndex) != len(wizardSteps) {
		t.Fatalf("wizardStepIndex length = %d, want %d", len(wizardStepIndex), len(wizardSteps))
	}

	for i, step := range wizardSteps {
		idx, ok := wizardStepIndex[step]
		if !ok {
			t.Fatalf("step %q missing from wizardStepIndex", step)
		}
		if idx != i {
			t.Fatalf("wizardStepIndex[%q] = %d, want %d", step, idx, i)
		}
	}
}
