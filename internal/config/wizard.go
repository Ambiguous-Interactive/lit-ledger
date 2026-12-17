package config

// WizardStep represents each step in the setup wizard.
type WizardStep string

const (
	// StepWelcome is the initial welcome step.
	StepWelcome WizardStep = "welcome"
	// StepDataDir configures the data directory.
	StepDataDir WizardStep = "data_directory"
	// StepCalibre configures Calibre integration.
	StepCalibre WizardStep = "calibre"
	// StepImport handles initial data import.
	StepImport WizardStep = "import"
	// StepExternalAPIs configures external API keys.
	StepExternalAPIs WizardStep = "external_apis"
	// StepLLM configures LLM/Ollama integration.
	StepLLM WizardStep = "llm"
	// StepTheme configures the UI theme.
	StepTheme WizardStep = "theme"
	// StepComplete marks the wizard as finished.
	StepComplete WizardStep = "complete"
)

// WizardState holds the full wizard state.
type WizardState struct {
	CurrentStep WizardStep     `json:"currentStep"`
	Completed   bool           `json:"completed"`
	StepData    map[string]any `json:"stepData"`
}

var wizardSteps = []WizardStep{
	StepWelcome,
	StepDataDir,
	StepCalibre,
	StepImport,
	StepExternalAPIs,
	StepLLM,
	StepTheme,
	StepComplete,
}

var wizardStepIndex = func() map[WizardStep]int {
	index := make(map[WizardStep]int, len(wizardSteps))
	for i, step := range wizardSteps {
		index[step] = i
	}
	return index
}()

// AllSteps returns the ordered slice of all wizard steps.
func AllSteps() []WizardStep {
	return append([]WizardStep(nil), wizardSteps...)
}

// NewWizardState returns an initial wizard state with the first step selected.
func NewWizardState() *WizardState {
	return &WizardState{
		CurrentStep: StepWelcome,
		Completed:   false,
		StepData:    make(map[string]any),
	}
}

// StepIndex returns the index of the current step in AllSteps, or -1 if
// the current step is not found.
func (s *WizardState) StepIndex() int {
	if idx, ok := wizardStepIndex[s.CurrentStep]; ok {
		return idx
	}
	return -1
}

// IsValidStep reports whether step is a recognized wizard step name.
func (s *WizardState) IsValidStep(step WizardStep) bool {
	_, ok := wizardStepIndex[step]
	return ok
}

// CanNavigateTo reports whether navigation to the target step is allowed.
// A user can navigate to the current step, any previous step, or the next
// step after the current one.
func (s *WizardState) CanNavigateTo(step WizardStep) bool {
	if !s.IsValidStep(step) {
		return false
	}

	if s.Completed {
		return step == StepComplete
	}

	currentIdx := s.StepIndex()
	if currentIdx < 0 {
		return false
	}

	targetIdx, ok := wizardStepIndex[step]
	if !ok {
		return false
	}

	return targetIdx <= currentIdx+1
}
