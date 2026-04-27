package settings

// Calibre integration settings. The default tracks the runtime gate in
// internal/api/router.go and internal/api/wizard.go (calibre_enabled is
// the master toggle for the Calibre UI/API surface).
//
// dep.calibre.* keys are owned by internal/deps/calibre.Manager (Phase
// 3.5). They are registered here rather than in a sibling file so the
// Calibre Group renders the legacy calibre_enabled flag and the new
// dependency-mode controls together in the Settings UI.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "calibre_enabled",
			Kind:        KindBool,
			Group:       "Calibre",
			Label:       "Calibre integration",
			Description: "Enable importing and syncing books from a Calibre library.",
			Default:     true,
			WizardStep:  "calibre",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.calibre.enabled",
			Kind:        KindBool,
			Group:       "Calibre",
			Label:       "Auto-host Calibre",
			Description: "When enabled, lit-ledger uses Calibre via the configured mode (auto-host or external). Disable to skip Calibre entirely.",
			Default:     true,
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.calibre.mode",
			Kind:        KindEnum,
			Group:       "Calibre",
			Label:       "Calibre mode",
			Description: "Auto runs Calibre in a managed Docker container via the supervisor sidecar. External uses the local `calibredb` binary.",
			Default:     "auto",
			Options: []EnumOption{
				{Value: "auto", Label: "Auto-host (Docker)"},
				{Value: "external", Label: "External (local binary)"},
			},
			WizardStep:  "calibre",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.calibre.binary_path",
			Kind:        KindPath,
			Group:       "Calibre",
			Label:       "Calibre binary path",
			Description: "Optional override for the path to the `calibredb` binary. Leave blank to resolve via PATH. Only consulted when mode=external.",
			Default:     "",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
	)
}
