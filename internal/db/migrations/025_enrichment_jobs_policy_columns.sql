-- 025_enrichment_jobs_policy_columns.sql
-- Per-job overrides for the bulk-enrichment confidence floor and merge
-- strategy.
--
-- The new app_config keys (`enrichment.bulk.confidence_floor` and
-- `enrichment.bulk.merge_strategy`) registered by
-- internal/settings/enrichment.go supply the process-wide defaults; these
-- columns let the API caller override either knob on a single Enqueue.
-- A NULL column means "fall back to the registered setting (and ultimately
-- the package default)" — resolved exactly once per job by the worker so
-- a per-book read does not race with an operator editing the setting
-- mid-run.
--
-- Both columns are nullable and unconstrained at the SQL layer so a
-- legacy job_row written before this migration still loads cleanly. Range
-- enforcement (0.0..1.0 for the floor; allowed enum for the strategy)
-- happens at the API / service layer, with rejected payloads surfacing
-- through services.ValidationError. Operator-edits to the underlying
-- settings flow through the existing /api/config endpoints.

ALTER TABLE enrichment_jobs ADD COLUMN confidence_floor REAL NULL;
ALTER TABLE enrichment_jobs ADD COLUMN merge_strategy   TEXT NULL;
