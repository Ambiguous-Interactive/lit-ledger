package settings

// Bulk metadata enrichment policy keys. The two keys below are read once
// per bulk job by the worker (see services.EnrichmentJobService) so a
// per-book read does not race with an operator editing the setting
// mid-run; per-job overrides land on the enrichment_jobs row via
// migration 025_enrichment_jobs_policy_columns.sql.
//
// `enrichment.bulk.confidence_floor` uses KindRatio: the kind's
// built-in validator pins the numeric range to [0.0, 1.0] and the
// kind's normalizer canonicalizes storage to the 2-decimal form
// ("0.85"). The default mirrors metadata.DefaultBulkConfidenceFloor
// and the frontend's CANDIDATE_CONFIDENCE_THRESHOLD so the per-book
// picker auto-expand and the bulk skip threshold agree on what
// counts as "low confidence" out of the box.
//
// `enrichment.bulk.merge_strategy` controls the per-field write
// behavior of the bulk apply path:
//
//   - "blank-wins" (default): fill empty book fields only; never
//     overwrite a curated value. Matches the per-book EnrichmentPanel's
//     "Keep current" default and is the safe choice for libraries
//     where users have hand-curated metadata.
//   - "confident-overwrite": replace a non-empty book field with the
//     enrichment value when the contributing candidate's per-field
//     confidence is at or above the floor. Lets a high-confidence
//     bulk run normalize a library where the curated values were
//     placeholder-quality.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "enrichment.bulk.confidence_floor",
			Kind:        KindRatio,
			Group:       "Enrichment",
			Label:       "Bulk enrichment confidence floor",
			Description: "Books whose best matching candidate scores below this floor are skipped during bulk enrichment (audited as low-confidence). 0.0 disables the check.",
			Default:     "0.85",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "enrichment.bulk.merge_strategy",
			Kind:        KindEnum,
			Group:       "Enrichment",
			Label:       "Bulk enrichment merge strategy",
			Description: "How the bulk apply path writes enrichment values to existing book rows. `blank-wins` only fills empty fields; `confident-overwrite` replaces curated values when the contributor's confidence is at or above the floor.",
			Default:     "blank-wins",
			Options: []EnumOption{
				{Value: "blank-wins", Label: "Fill empty fields only (safe)"},
				{Value: "confident-overwrite", Label: "Overwrite curated values when score >= floor"},
			},
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
	)
}
