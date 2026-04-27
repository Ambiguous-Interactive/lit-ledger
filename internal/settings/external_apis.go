package settings

// External-API credentials. Both providers are SaaS — auto-host does
// not apply (see plan, "Out of scope") — but they share the Settings
// surface (search + reset + redacted listing).
func init() {
	MustRegisterAll(
		Setting{
			Key:         "google_books_api_key",
			Kind:        KindString,
			Group:       "External APIs",
			Label:       "Google Books API key",
			Description: "API key used by the Google Books metadata enrichment provider.",
			Default:     "",
			WizardStep:  "external_apis",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensRedactInList,
		},
		Setting{
			Key:         "tastedive_api_key",
			Kind:        KindString,
			Group:       "External APIs",
			Label:       "TasteDive API key",
			Description: "API key used by the TasteDive recommendations provider.",
			Default:     "",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensRedactInList,
		},
	)
}
