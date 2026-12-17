package settings

// dep.noop.* keys back the noopManager test fake exported by
// internal/deps. Both keys are TestOnly=true and Surfaced=false:
// operators never see them in the Settings UI, and the generator
// (cmd/generate-settings-registry) and /api/config list responses
// (Phase 6) filter them out so they never escape into production
// surfaces. Their sole purpose is to keep deps.Registry's "EnabledKey
// must be registered as KindBool" and "ModeKey must be registered as
// KindEnum" invariants satisfiable by the noop fake.
//
// The Resetable=true flag mirrors the future calibre/ollama settings
// so the reset-to-defaults flow exercises the dep keys path even
// before Phase 3.5 lands.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "dep.noop.enabled",
			Kind:        KindBool,
			Group:       "Dependencies",
			Label:       "Noop dependency enabled",
			Description: "Test-only toggle for the noop dependency Manager. Hidden from the Settings UI.",
			Default:     false,
			Surfaced:    false,
			Resetable:   true,
			Sensitivity: SensPublic,
			TestOnly:    true,
		},
		Setting{
			Key:         "dep.noop.mode",
			Kind:        KindEnum,
			Group:       "Dependencies",
			Label:       "Noop dependency mode",
			Description: "Test-only mode selector for the noop dependency Manager. Hidden from the Settings UI.",
			Default:     "external",
			Options: []EnumOption{
				{Value: "auto", Label: "Auto"},
				{Value: "external", Label: "External"},
			},
			Surfaced:    false,
			Resetable:   true,
			Sensitivity: SensPublic,
			TestOnly:    true,
		},
	)
}
