package settings

// Ollama (LLM) dependency settings. Owned by
// internal/deps/ollama.Manager (Phase 3.5). The legacy OLLAMA_URL /
// OLLAMA_MODEL / OLLAMA_EMBED_MODEL env vars become deprecated
// aliases in Phase 6: when set, they force dep.ollama.mode=external
// and override the URL/model with a startup-log warning.
//
// dep.ollama.url is a KindURL; the validator allows http/https only
// (see validate.go). Operators who run Ollama on a Unix socket should
// switch to mode=auto so the supervisor takes over the lifetime.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "dep.ollama.enabled",
			Kind:        KindBool,
			Group:       "LLM",
			Label:       "Auto-host Ollama",
			Description: "When enabled, lit-ledger uses Ollama via the configured mode (auto-host or external). Disable to skip LLM features entirely.",
			Default:     true,
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.ollama.mode",
			Kind:        KindEnum,
			Group:       "LLM",
			Label:       "Ollama mode",
			Description: "Auto runs Ollama in a managed Docker container via the supervisor sidecar. External targets the URL configured below.",
			Default:     "auto",
			Options: []EnumOption{
				{Value: "auto", Label: "Auto-host (Docker)"},
				{Value: "external", Label: "External (HTTP server)"},
			},
			WizardStep:  "llm",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.ollama.url",
			Kind:        KindURL,
			Group:       "LLM",
			Label:       "Ollama URL",
			Description: "URL of the Ollama HTTP server. Only consulted when mode=external.",
			Default:     "http://localhost:11434",
			WizardStep:  "llm",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.ollama.model",
			Kind:        KindString,
			Group:       "LLM",
			Label:       "Ollama generation model",
			Description: "Name of the Ollama model used for prompt generation (e.g. llama3.2).",
			Default:     "llama3.2",
			WizardStep:  "llm",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "dep.ollama.embed_model",
			Kind:        KindString,
			Group:       "LLM",
			Label:       "Ollama embedding model",
			Description: "Name of the Ollama model used to compute text embeddings (e.g. nomic-embed-text).",
			Default:     "nomic-embed-text",
			WizardStep:  "llm",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
	)
}
