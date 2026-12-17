package settings

// General system-level settings and wizard-owned state.
//
// data_directory_override has no canonical default — the value is an
// operator-chosen absolute path applied at the next startup; "reset"
// semantics is row-deletion (Phase 6 will encode this via ResetMode).
//
// wizard_state and wizard_completed drive the first-run state machine
// in internal/api/wizard.go; resetting them would re-trigger flows the
// operator explicitly completed, so both are Resetable=false.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "data_directory_override",
			Kind:        KindPath,
			Group:       "General",
			Label:       "Data directory override",
			Description: "Absolute path used as the application data directory on the next startup. Leave blank to fall back to DATA_DIR.",
			Default:     nil,
			Surfaced:    true,
			Resetable:   false,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "wizard_state",
			Kind:        KindJSON,
			Group:       "Wizard",
			Label:       "Setup wizard state",
			Description: "Serialized wizard state. Owned by the setup wizard handler; not user-editable.",
			Default:     nil,
			Surfaced:    false,
			Resetable:   false,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "wizard_completed",
			Kind:        KindBool,
			Group:       "Wizard",
			Label:       "Setup wizard completed",
			Description: "True when the first-run setup wizard has been completed. Owned by the wizard handler.",
			Default:     false,
			Surfaced:    false,
			Resetable:   false,
			Sensitivity: SensPublic,
		},
	)
}
