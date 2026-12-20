package db

import (
	"context"
	"database/sql"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

const rollingDeployCompatContractSlug = "rolling_deploy_compat"

type rollingDeployMigrationAllowEntry struct {
	pathSuffix string
	detector   string
	snippet    string
	reason     string
}

var rollingDeployMigrationAllowList = []rollingDeployMigrationAllowEntry{
	{
		pathSuffix: "internal/db/migrations/068_upload_scan_unscanned.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE upload_sessions",
		reason:     "Scannerless-unscanned rollout: SQLite cannot widen an inline CHECK, so upload_sessions is rebuilt with the widened scan_status constraint. The visible columns, keys, and write shapes are unchanged, so old binaries keep writing the same values; the swap completes inside the migration transaction.",
	},
	{
		pathSuffix: "internal/db/migrations/068_upload_scan_unscanned.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE upload_sessions_068_new RENAME TO upload_sessions",
		reason:     "Scannerless-unscanned rollout: installs the rebuilt upload_sessions table with the widened scan_status CHECK after copying all rows.",
	},
	{
		pathSuffix: "internal/db/migrations/068_upload_scan_unscanned.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE storage_assets",
		reason:     "Scannerless-unscanned rollout: SQLite cannot widen an inline CHECK, so storage_assets is rebuilt with scan_status IN ('clean','unscanned'). Old binaries only ever insert 'clean', which the widened CHECK still accepts; the swap completes inside the migration transaction.",
	},
	{
		pathSuffix: "internal/db/migrations/068_upload_scan_unscanned.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE storage_assets_068_new RENAME TO storage_assets",
		reason:     "Scannerless-unscanned rollout: installs the rebuilt storage_assets table with the widened scan_status CHECK after copying all rows.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/072_upload_scan_unscanned.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE upload_sessions DROP CONSTRAINT IF EXISTS upload_sessions_scan_status_check",
		reason:     "Scannerless-unscanned rollout: replaces the scan_status CHECK with a widened one; a widening is not tightening, so old-binary writes keep satisfying the new constraint.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/072_upload_scan_unscanned.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE storage_assets DROP CONSTRAINT IF EXISTS storage_assets_scan_status_check",
		reason:     "Scannerless-unscanned rollout: replaces the scan_status CHECK with a widened one; a widening is not tightening, so old-binary writes keep satisfying the new constraint.",
	},
	{
		pathSuffix: "internal/db/migrations/069_storage_assets_s3_provider.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE storage_assets",
		reason:     "S3-provider rollout: SQLite cannot widen an inline CHECK, so storage_assets is rebuilt with provider IN ('local','s3') so an s3 deployment records the backend holding its published copies. Old binaries only ever insert 'local', which the widened CHECK still accepts; the swap completes inside the migration transaction.",
	},
	{
		pathSuffix: "internal/db/migrations/069_storage_assets_s3_provider.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE storage_assets_069_new RENAME TO storage_assets",
		reason:     "S3-provider rollout: installs the rebuilt storage_assets table with the widened provider CHECK after copying all rows.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/073_storage_assets_s3_provider.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE storage_assets DROP CONSTRAINT IF EXISTS storage_assets_provider_check",
		reason:     "S3-provider rollout: replaces the provider CHECK with a widened one so an s3 deployment records the backend holding its published copies; a widening is not tightening, so old-binary writes keep satisfying the new constraint.",
	},
	{
		pathSuffix: "internal/db/migrations/001_initial_schema.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_ai",
		reason:     "Initial schema baseline trigger, not a rolling deploy schema contraction.",
	},
	{
		pathSuffix: "internal/db/migrations/001_initial_schema.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_ad",
		reason:     "Initial schema baseline trigger, not a rolling deploy schema contraction.",
	},
	{
		pathSuffix: "internal/db/migrations/001_initial_schema.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_au",
		reason:     "Initial schema baseline trigger, not a rolling deploy schema contraction.",
	},
	{
		pathSuffix: "internal/db/migrations/013_file_hash_index.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER digital_files_file_hash_format_insert",
		reason:     "Accepted validation trigger for an existing nullable column; it does not remove or rename app-visible schema.",
	},
	{
		pathSuffix: "internal/db/migrations/013_file_hash_index.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER digital_files_file_hash_format_update",
		reason:     "Accepted validation trigger for an existing nullable column; it does not remove or rename app-visible schema.",
	},
	{
		pathSuffix: "internal/db/migrations/014_calibre_presence.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER calibre_book_presence_no_update",
		reason:     "Accepted invariant trigger on a table introduced by the same migration.",
	},
	{
		pathSuffix: "internal/db/migrations/014_calibre_presence.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER calibre_book_presence_observed_at_monotonic",
		reason:     "Accepted invariant trigger on a table introduced by the same migration.",
	},
	{
		pathSuffix: "internal/db/migrations/014_calibre_presence.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER calibre_book_tombstones_first_seen_monotonic",
		reason:     "Accepted invariant trigger on a table introduced by the same migration.",
	},
	{
		pathSuffix: "internal/db/migrations/015_calibre_schedules.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER calibre_schedules_next_run_monotonic",
		reason:     "Accepted invariant trigger on a table introduced by the same migration.",
	},
	{
		pathSuffix: "internal/db/migrations/032_push_device_legacy_owner_claim.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER push_subscriptions_claim_legacy_userless_ai",
		reason:     "Additive ownership-repair trigger: old-binary inserts that omit user_id after bootstrap are stamped to the completed bootstrap admin, preserving rolling-deploy compatibility without removing or tightening any existing write shape.",
	},
	{
		pathSuffix: "internal/db/migrations/032_push_device_legacy_owner_claim.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER device_registrations_claim_legacy_userless_ai",
		reason:     "Additive ownership-repair trigger: old-binary inserts that omit user_id after bootstrap are stamped to the completed bootstrap admin, preserving rolling-deploy compatibility without removing or tightening any existing write shape.",
	},
	{
		pathSuffix: "internal/db/migrations/021_editions.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE _editions_021_survivors",
		reason:     "Drops only a migration-local scratch table after the data rewrite has completed.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE user_ratings",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. SQLite cannot drop an inline UNIQUE(book_id) index, so the leaf table user_ratings is rebuilt (rows copied into user_ratings_new before the drop) to swap UNIQUE(book_id) for the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index after the swap; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE user_ratings_new RENAME TO user_ratings",
		reason:     "Phase 5 per-user scope (part of the same DELIBERATE BREAKING, NOT rolling-deploy-safe rebuild as the DROP TABLE above): renames the rebuilt user_ratings_new into place. Requires a full stop/start restart because the new composite UNIQUE(user_id, book_id) no longer satisfies the old binary's ON CONFLICT(book_id) upsert.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE user_reviews",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. SQLite cannot drop an inline UNIQUE(book_id) index, so the leaf table user_reviews is rebuilt (rows copied into user_reviews_new before the drop) to swap UNIQUE(book_id) for the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index after the swap; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE user_reviews_new RENAME TO user_reviews",
		reason:     "Phase 5 per-user scope (part of the same DELIBERATE BREAKING, NOT rolling-deploy-safe rebuild as the DROP TABLE above): renames the rebuilt user_reviews_new into place. Requires a full stop/start restart because the new composite UNIQUE(user_id, book_id) no longer satisfies the old binary's ON CONFLICT(book_id) upsert.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE reading_status",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. SQLite cannot drop an inline UNIQUE(book_id) index, so the leaf table reading_status is rebuilt (rows copied into reading_status_new before the drop) to swap UNIQUE(book_id) for the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index after the swap; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/030_user_content_user_scope.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE reading_status_new RENAME TO reading_status",
		reason:     "Phase 5 per-user scope (part of the same DELIBERATE BREAKING, NOT rolling-deploy-safe rebuild as the DROP TABLE above): renames the rebuilt reading_status_new into place. Requires a full stop/start restart because the new composite UNIQUE(user_id, book_id) no longer satisfies the old binary's ON CONFLICT(book_id) upsert.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/032_user_content_user_scope.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE user_ratings DROP CONSTRAINT IF EXISTS user_ratings_book_id_key",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. Replaces the single-column UNIQUE(book_id) with the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index once the old constraint is dropped, so an old instance running concurrently with the new schema errors on rating writes; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/032_user_content_user_scope.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE user_reviews DROP CONSTRAINT IF EXISTS user_reviews_book_id_key",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. Replaces the single-column UNIQUE(book_id) with the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index once the old constraint is dropped, so an old instance running concurrently with the new schema errors on review writes; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/032_user_content_user_scope.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE reading_status DROP CONSTRAINT IF EXISTS reading_status_book_id_key",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. Replaces the single-column UNIQUE(book_id) with the composite UNIQUE(user_id, book_id). The prior binary's ON CONFLICT(book_id) upsert has no matching unique index once the old constraint is dropped, so an old instance running concurrently with the new schema errors on status writes; per-user scoping is fundamentally incompatible with UNIQUE(book_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/036_personal_recommendation_user_scope.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE personal_recommendations",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. SQLite cannot drop an inline UNIQUE(book_id, contact_id) index, so the leaf table personal_recommendations is rebuilt (rows copied into personal_recommendations_new before the drop) to swap UNIQUE(book_id, contact_id) for the per-user UNIQUE(user_id, book_id, contact_id). The prior binary's writes have no matching unique index after the swap; per-user scoping is fundamentally incompatible with the old global UNIQUE(book_id, contact_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/036_personal_recommendation_user_scope.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE personal_recommendations_new RENAME TO personal_recommendations",
		reason:     "Phase 5 per-user scope (part of the same DELIBERATE BREAKING, NOT rolling-deploy-safe rebuild as the DROP TABLE above): renames the rebuilt personal_recommendations_new into place. Requires a full stop/start restart because the new per-user UNIQUE(user_id, book_id, contact_id) no longer matches the old binary's global UNIQUE(book_id, contact_id) write shape.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/038_personal_recommendation_user_scope.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE personal_recommendations DROP CONSTRAINT IF EXISTS personal_recommendations_book_id_contact_id_key",
		reason:     "Phase 5 per-user scope: DELIBERATE BREAKING CHANGE, NOT rolling-deploy safe. Replaces the global UNIQUE(book_id, contact_id) with the per-user UNIQUE(user_id, book_id, contact_id). The prior binary's writes have no matching unique index once the old constraint is dropped, so an old instance running concurrently with the new schema no longer enforces the same duplicate-prevention key; per-user scoping is fundamentally incompatible with the old global UNIQUE(book_id, contact_id). Requires a full stop/start restart (operators must stop the old binary before applying). Acceptable at the current single-node/pre-production stage; strict expand/contract for uniqueness-key changes is deferred to the Phase 10 AWS multi-instance work.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/039_books_dedupe_trigram.sql",
		detector:   "do_block",
		snippet:    "CREATE EXTENSION IF NOT EXISTS pg_trgm",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive extension enablement. The DO block only attempts to install optional pg_trgm support and catches unavailable/unauthorized installs; existing table shape and old-binary writes are unchanged, and the repository falls back to portable scoring if similarity() remains unavailable.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/039_books_dedupe_trigram.sql",
		detector:   "do_block",
		snippet:    "CREATE INDEX IF NOT EXISTS idx_books_title_trgm ON books USING GIN",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive indexes for the new fuzzy dedupe candidate prefilter. The DO block creates only IF NOT EXISTS trigram indexes after confirming gin_trgm_ops exists; old binaries can ignore the indexes and continue writing unchanged.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_title_fuzzy_ai AFTER INSERT ON books",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-title FTS index. It mirrors new book rows into a new auxiliary FTS table only; old binaries can ignore the table and continue their existing writes.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_title_fuzzy_ad AFTER DELETE ON books",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-title FTS index. It removes only auxiliary FTS rows for deleted books and does not change old-binary write semantics.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_title_fuzzy_au AFTER UPDATE OF title ON books",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-title FTS index. It refreshes only auxiliary FTS rows after title updates and leaves old-binary writes compatible.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER authors_fuzzy_ai AFTER INSERT ON authors",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-author FTS index. It mirrors new author rows into a new auxiliary FTS table only; old binaries can ignore the table and continue their existing writes.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER authors_fuzzy_ad AFTER DELETE ON authors",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-author FTS index. It removes only auxiliary FTS rows for deleted authors and does not change old-binary write semantics.",
	},
	{
		pathSuffix: "internal/db/migrations/038_books_title_author_match_indexes.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER authors_fuzzy_au AFTER UPDATE OF name ON authors",
		reason:     "Phase 3 dedupe quality: rolling-deploy safe additive trigger for the normalized fuzzy-author FTS index. It refreshes only auxiliary FTS rows after name updates and leaves old-binary writes compatible.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_au AFTER UPDATE OF title, subtitle, description ON books",
		reason:     "Phase 6 ownership rollout: narrows the legacy FTS repair trigger so old-binary ownership backfills do not rewrite FTS rows for metadata-neutral library_id updates.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER books_library_id_default_ai",
		reason:     "Phase 6 ownership rollout: additive old-binary repair trigger for omitted books.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER source_configs_library_id_default_ai",
		reason:     "Phase 6 ownership rollout: additive old-binary repair trigger for omitted source_configs.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE source_config_schedules",
		reason:     "Phase 6 ownership uniqueness-key swap: source_config_schedules is copied to a migration-local table before rebuilding its source_configs parent, then restored before commit.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE source_configs",
		reason:     "Phase 6 ownership uniqueness-key swap: SQLite cannot drop inline UNIQUE(source_id, label), so source_configs is rebuilt to enforce UNIQUE(library_id, source_id, label). Requires the migration transaction to complete before old binaries resume writes.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "drop_table",
		snippet:    "DROP TABLE source_config_schedules_040_saved",
		reason:     "Drops only the migration-local schedule preservation table after source_config_schedules has been restored.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "rename_table",
		snippet:    "ALTER TABLE source_configs_040_new RENAME TO source_configs",
		reason:     "Phase 6 ownership uniqueness-key swap: installs the rebuilt source_configs table with per-library label uniqueness after copying all rows.",
	},
	{
		pathSuffix: "internal/db/migrations/postgres/044_library_ownership.sql",
		detector:   "drop_constraint",
		snippet:    "ALTER TABLE source_configs DROP CONSTRAINT IF EXISTS source_configs_source_id_label_key",
		reason:     "Phase 6 ownership uniqueness-key swap: replaces global source config label uniqueness with per-library label uniqueness.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER import_history_library_id_default_ai",
		reason:     "Phase 6 ownership rollout: additive old-binary repair trigger for omitted import_history.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/040_library_ownership.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER calibre_libraries_owner_library_id_default_ai",
		reason:     "Phase 6 ownership rollout: additive old-binary repair trigger for omitted calibre_libraries.owner_library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/042_sync_library_scope.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER ebook_sync_configs_library_id_default_ai",
		reason:     "Phase 6 sync library scope rollout: additive old-binary repair trigger for omitted ebook_sync_configs.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/042_sync_library_scope.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER ebook_sync_events_library_id_default_ai",
		reason:     "Phase 6 sync library scope rollout: additive old-binary repair trigger for omitted ebook_sync_events.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/042_sync_library_scope.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER ebook_sync_events_library_id_config_ai",
		reason:     "Phase 6 sync library scope rollout: additive old-binary repair trigger that makes config-backed ebook_sync_events inherit the config library.",
	},
	{
		pathSuffix: "internal/db/migrations/042_sync_library_scope.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER ebook_sync_events_book_library_id_au",
		reason:     "Phase 6 sync library scope rollout: additive old-binary repair trigger that keeps ebook_sync book library ownership aligned when a legacy ingest attaches book_id after inserting the event.",
	},
	{
		pathSuffix: "internal/db/migrations/043_enrichment_library_scope.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER enrichment_jobs_library_id_default_ai",
		reason:     "Phase 6 enrichment library scope rollout: additive old-binary repair trigger for omitted enrichment_jobs.library_id values.",
	},
	{
		pathSuffix: "internal/db/migrations/044_audit_events.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER audit_events_no_update",
		reason:     "Append-only invariant trigger on the audit_events table introduced by the same migration; no existing write shape is tightened.",
	},
	{
		pathSuffix: "internal/db/migrations/044_audit_events.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER audit_events_no_delete",
		reason:     "Append-only invariant trigger on the audit_events table introduced by the same migration; no existing write shape is tightened.",
	},
	{
		pathSuffix: "internal/db/migrations/048_oidc_invitations.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER invitations_require_oidc_redemption",
		reason:     "Only the new opt-in SSO invitations require a verified identity. Existing rows and old-binary inserts default to token-only redemption. The identity repository contract checks the old redemption statement.",
	},
	{
		pathSuffix: "internal/db/migrations/049_calibre_cover_selection.sql",
		detector:   "create_trigger",
		snippet:    "CREATE TRIGGER clear_calibre_cover_before_mapping_delete",
		reason:     "Clears the cover only for a selection written by the new recovery command. Existing rows and old-binary inserts default to no selection. Mapping deletes remain valid.",
	},
}

type rollingDeployMigrationFinding struct {
	path      string
	line      int
	detector  string
	statement string
	message   string
}

type sqlToken struct {
	text   string
	start  int
	line   int
	quoted bool
}

func TestRollingDeployLegacyBookInsertDefaultsAddedColumns(t *testing.T) {
	t.Parallel()

	runRepositoryContract(t, rollingDeployCompatContractSlug, runRollingDeployLegacyBookInsertDefaultsAddedColumnsContract)
}

func TestRollingDeployLegacyEditionInsertDefaultsAddedColumns(t *testing.T) {
	t.Parallel()

	runRepositoryContract(t, rollingDeployCompatContractSlug, runRollingDeployLegacyEditionInsertDefaultsAddedColumnsContract)
}

func TestRollingDeployLegacyEnrichmentJobInsertDefaultsAddedColumns(t *testing.T) {
	t.Parallel()

	runRepositoryContract(t, rollingDeployCompatContractSlug, runRollingDeployLegacyEnrichmentJobInsertDefaultsAddedColumnsContract)
}

// TestRollingDeployLegacyPushDeviceInsertOwnershipRecovery proves the
// rolling-deploy-compatibility contract of migrations 031/032 (SQLite) and
// 033/034 (Postgres): a previously-shipped binary that INSERTs into
// push_subscriptions / device_registrations WITHOUT a user_id keeps working,
// pre-bootstrap rows remain nullable for BootstrapFirstAdmin, and post-bootstrap
// late legacy inserts are attributed to the completed bootstrap admin.
func TestRollingDeployLegacyPushDeviceInsertOwnershipRecovery(t *testing.T) {
	t.Parallel()

	runRepositoryContract(t, rollingDeployCompatContractSlug, runRollingDeployLegacyPushDeviceInsertOwnershipRecoveryContract)
}

func runRollingDeployLegacyBookInsertDefaultsAddedColumnsContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	now := int64(1_700_000_000_000)
	insertQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, created_at, updated_at)
		VALUES (?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertQuery,
		"rolling deploy legacy insert", now, now).Scan(&id); err != nil {
		t.Fatalf("legacy INSERT omitting added columns failed after all migrations: %v", err)
	}

	var source, mediaType string
	var coverGeneration int64
	readQuery := database.Dialect().RewritePlaceholders(
		`SELECT source, media_type, cover_generation FROM books WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, readQuery, id).
		Scan(&source, &mediaType, &coverGeneration); err != nil {
		t.Fatalf("read defaulted columns: %v", err)
	}
	if source != sources.DefaultID {
		t.Errorf("source = %q, want %q", source, sources.DefaultID)
	}
	if mediaType != models.MediaTypeUnknown {
		t.Errorf("media_type = %q, want %q", mediaType, models.MediaTypeUnknown)
	}
	if coverGeneration != 0 {
		t.Errorf("cover_generation = %d, want 0", coverGeneration)
	}

	got, err := NewBookRepository(database).GetByID(ctx, id)
	if err != nil {
		t.Fatalf("BookRepository.GetByID legacy row: %v", err)
	}
	if got.Source != sources.DefaultID || got.MediaType != models.MediaTypeUnknown || got.CoverGeneration != 0 {
		t.Fatalf("repository scan defaults = source %q media_type %q cover_generation %d; want %q %q 0",
			got.Source, got.MediaType, got.CoverGeneration, sources.DefaultID, models.MediaTypeUnknown)
	}
}

func runRollingDeployLegacyEditionInsertDefaultsAddedColumnsContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	now := int64(1_700_000_001_000)
	bookID := insertRollingDeployCompatBook(t, database, "rolling deploy legacy edition insert", now)

	insertEditionQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO editions (book_id, format, is_physical)
		VALUES (?, ?, ?)
		RETURNING id`)
	var editionID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertEditionQuery, bookID, "epub", int64(0)).Scan(&editionID); err != nil {
		t.Fatalf("legacy editions INSERT omitting added columns failed after all migrations: %v", err)
	}

	insertDigitalFileQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO digital_files (edition_id, file_path)
		VALUES (?, ?)
		RETURNING id`)
	var digitalFileID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertDigitalFileQuery,
		editionID, "/rolling-deploy-compat/legacy-edition.epub").Scan(&digitalFileID); err != nil {
		t.Fatalf("legacy digital_files child INSERT against legacy edition failed: %v", err)
	}

	insertBookInstanceQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO book_instances (edition_id)
		VALUES (?)
		RETURNING id`)
	var bookInstanceID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertBookInstanceQuery, editionID).Scan(&bookInstanceID); err != nil {
		t.Fatalf("legacy book_instances child INSERT against legacy edition failed: %v", err)
	}

	var sourceIDNull, externalIDNull, createdAtNull bool
	readQuery := database.Dialect().RewritePlaceholders(
		`SELECT source_id IS NULL, external_id IS NULL, created_at IS NULL FROM editions WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, readQuery, editionID).
		Scan(&sourceIDNull, &externalIDNull, &createdAtNull); err != nil {
		t.Fatalf("read defaulted edition columns: %v", err)
	}
	if !sourceIDNull || !externalIDNull || !createdAtNull {
		t.Fatalf("legacy edition added-column NULL state = source_id:%v external_id:%v created_at:%v; want all true",
			sourceIDNull, externalIDNull, createdAtNull)
	}

	editions, err := NewEditionsRepository(database).ListByBookID(ctx, bookID)
	if err != nil {
		t.Fatalf("EditionsRepository.ListByBookID legacy row: %v", err)
	}
	if len(editions) != 1 {
		t.Fatalf("legacy edition list length = %d, want 1: %+v", len(editions), editions)
	}
	gotEdition := editions[0]
	if gotEdition.ID != editionID || gotEdition.BookID != bookID || gotEdition.SourceID != "" ||
		gotEdition.ExternalID != "" || gotEdition.Format != "epub" || gotEdition.IsPhysical || gotEdition.CreatedAt != nil {
		t.Fatalf("repository scan legacy edition = %+v, want id=%d book_id=%d source/external empty format epub physical false created_at nil",
			gotEdition, editionID, bookID)
	}

	assertRollingDeployCompatChildFK(t, database, "digital_files", digitalFileID, editionID)
	assertRollingDeployCompatChildFK(t, database, "book_instances", bookInstanceID, editionID)
}

func runRollingDeployLegacyEnrichmentJobInsertDefaultsAddedColumnsContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	now := int64(1_700_000_002_000)
	insertJobQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO enrichment_jobs (
			status, filter_json, total_books,
			processed_books, succeeded_books, failed_books,
			created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var jobID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertJobQuery,
		string(models.EnrichmentJobStatusQueued), `{"query":"rolling-deploy-compat"}`,
		int64(1), int64(0), int64(0), int64(0), now).Scan(&jobID); err != nil {
		t.Fatalf("legacy enrichment_jobs INSERT omitting policy columns failed after all migrations: %v", err)
	}

	insertChildQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO enrichment_job_books (job_id, book_id, status)
		VALUES (?, ?, ?)`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if _, err := database.Writer().ExecContext(ctx, insertChildQuery,
		jobID, int64(42), string(models.EnrichmentJobBookStatusPending)); err != nil {
		t.Fatalf("legacy enrichment_job_books child INSERT against legacy job failed: %v", err)
	}

	var confidenceFloorNull, mergeStrategyNull bool
	readQuery := database.Dialect().RewritePlaceholders(
		`SELECT confidence_floor IS NULL, merge_strategy IS NULL FROM enrichment_jobs WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, readQuery, jobID).
		Scan(&confidenceFloorNull, &mergeStrategyNull); err != nil {
		t.Fatalf("read defaulted enrichment job columns: %v", err)
	}
	if !confidenceFloorNull || !mergeStrategyNull {
		t.Fatalf("legacy enrichment job added-column NULL state = confidence_floor:%v merge_strategy:%v; want both true",
			confidenceFloorNull, mergeStrategyNull)
	}

	// library_id is the actual subject of migration 043/047: an old binary that
	// omits it must still land a valid row whose library_id is backfilled to the
	// default library — by the SQLite AFTER INSERT trigger / the Postgres
	// DEFAULT 1. This is the one novel risk of the slice, because enrichment_jobs
	// (unlike the sync tables) carries the global single-active partial unique
	// index: the trigger's UPDATE fires on a row already in
	// idx_enrichment_jobs_one_active. Assert both that library_id landed on disk
	// AND that the status is untouched (still 'queued'), proving the backfill
	// does not disturb the active-job key. (This is also the only rolling-deploy
	// coverage of the trigger/DEFAULT path on an active-status row on Postgres.)
	assertEnrichmentJobLibraryIDOnDisk(t, database, jobID, models.DefaultLibraryID)
	var statusAfterBackfill string
	statusQuery := database.Dialect().RewritePlaceholders(
		`SELECT status FROM enrichment_jobs WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, statusQuery, jobID).Scan(&statusAfterBackfill); err != nil {
		t.Fatalf("read status after library_id backfill: %v", err)
	}
	if statusAfterBackfill != string(models.EnrichmentJobStatusQueued) {
		t.Fatalf("legacy enrichment job status after library_id backfill = %q, want %q (trigger must not disturb the active-job key)",
			statusAfterBackfill, string(models.EnrichmentJobStatusQueued))
	}

	repo := NewEnrichmentJobsRepository(database)
	gotJob, err := repo.GetJob(ctx, jobID)
	if err != nil {
		t.Fatalf("EnrichmentJobsRepository.GetJob legacy row: %v", err)
	}
	if gotJob.ConfidenceFloor != nil || gotJob.MergeStrategy != nil {
		t.Fatalf("repository scan legacy enrichment job policy columns = confidence_floor:%v merge_strategy:%v; want nil nil",
			gotJob.ConfidenceFloor, gotJob.MergeStrategy)
	}

	children, total, err := repo.ListJobBooks(ctx, jobID, 10, 0)
	if err != nil {
		t.Fatalf("EnrichmentJobsRepository.ListJobBooks legacy child row: %v", err)
	}
	if total != 1 || len(children) != 1 {
		t.Fatalf("legacy enrichment child rows total=%d len=%d, want 1/1: %+v", total, len(children), children)
	}
	if children[0].JobID != jobID || children[0].BookID != 42 || children[0].Status != models.EnrichmentJobBookStatusPending {
		t.Fatalf("legacy enrichment child row = %+v, want job_id=%d book_id=42 status=pending", children[0], jobID)
	}
}

func runRollingDeployLegacyPushDeviceInsertOwnershipRecoveryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	now := int64(1_700_000_003_000)

	// An old binary inserts a push subscription WITHOUT user_id before first
	// admin bootstrap (the column did not exist when it was compiled). The
	// nullable column must accept this and default to NULL so BootstrapFirstAdmin
	// can claim it later on fresh installs.
	insertPushQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, created_at)
		VALUES (?, ?, ?, ?)
		RETURNING id`)
	var pushID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertPushQuery,
		"https://rolling-deploy-compat.example/legacy-push", "legacy-p256dh", "legacy-auth", now).Scan(&pushID); err != nil {
		t.Fatalf("legacy push_subscriptions INSERT omitting user_id failed after all migrations: %v", err)
	}

	var pushUserIDNull bool
	readPushQuery := database.Dialect().RewritePlaceholders(
		`SELECT user_id IS NULL FROM push_subscriptions WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, readPushQuery, pushID).Scan(&pushUserIDNull); err != nil {
		t.Fatalf("read defaulted push_subscriptions.user_id: %v", err)
	}
	if !pushUserIDNull {
		t.Fatalf("pre-bootstrap legacy push subscription user_id is not NULL; migrations 031/033 must leave it claimable by BootstrapFirstAdmin")
	}

	// Same for an old-binary device registration insert before bootstrap.
	insertDeviceQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO device_registrations (device_token, platform, created_at, updated_at)
		VALUES (?, ?, ?, ?)
		RETURNING id`)
	var deviceID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, insertDeviceQuery,
		"rolling-deploy-compat-legacy-device", "android", now, now).Scan(&deviceID); err != nil {
		t.Fatalf("legacy device_registrations INSERT omitting user_id failed after all migrations: %v", err)
	}

	var deviceUserIDNull bool
	readDeviceQuery := database.Dialect().RewritePlaceholders(
		`SELECT user_id IS NULL FROM device_registrations WHERE id = ?`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(ctx, readDeviceQuery, deviceID).Scan(&deviceUserIDNull); err != nil {
		t.Fatalf("read defaulted device_registrations.user_id: %v", err)
	}
	if !deviceUserIDNull {
		t.Fatalf("pre-bootstrap legacy device registration user_id is not NULL; migrations 031/033 must leave it claimable by BootstrapFirstAdmin")
	}

	adminUserID := seedRollingDeployCompletedBootstrap(t, database, now)
	postBootstrapPushID := insertRollingDeployLegacyPushSubscription(t, database,
		"https://rolling-deploy-compat.example/post-bootstrap-push", now+1)
	postBootstrapDeviceID := insertRollingDeployLegacyDeviceRegistration(t, database,
		"rolling-deploy-compat-post-bootstrap-device", now+1)

	if got := rollingDeployRowUserID(t, database, "push_subscriptions", postBootstrapPushID); !got.Valid || got.Int64 != adminUserID {
		t.Fatalf("post-bootstrap legacy push subscription user_id = %+v, want bootstrap admin id %d", got, adminUserID)
	}
	if got := rollingDeployRowUserID(t, database, "device_registrations", postBootstrapDeviceID); !got.Valid || got.Int64 != adminUserID {
		t.Fatalf("post-bootstrap legacy device registration user_id = %+v, want bootstrap admin id %d", got, adminUserID)
	}

	// Clean up so this contract is re-runnable across SQLite/Postgres harnesses.
	t.Cleanup(func() {
		delPush := database.Dialect().RewritePlaceholders("DELETE FROM push_subscriptions WHERE id IN (?, ?)")
		//#nosec G701 -- test-owned cleanup SQL; id is bound as a parameter
		if _, err := database.Writer().ExecContext(context.Background(), delPush, pushID, postBootstrapPushID); err != nil {
			t.Fatalf("cleaning rolling-deploy push subscriptions %d/%d: %v", pushID, postBootstrapPushID, err)
		}
		delDevice := database.Dialect().RewritePlaceholders("DELETE FROM device_registrations WHERE id IN (?, ?)")
		//#nosec G701 -- test-owned cleanup SQL; id is bound as a parameter
		if _, err := database.Writer().ExecContext(context.Background(), delDevice, deviceID, postBootstrapDeviceID); err != nil {
			t.Fatalf("cleaning rolling-deploy device registrations %d/%d: %v", deviceID, postBootstrapDeviceID, err)
		}
	})
}

func seedRollingDeployCompletedBootstrap(t *testing.T, database *DB, now int64) int64 {
	t.Helper()

	ctx := context.Background()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var userID int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(ctx, query,
		"Rolling Deploy Bootstrap Admin", "rolling-deploy-bootstrap@example.test", "active", now, now).Scan(&userID); err != nil {
		t.Fatalf("seeding rolling-deploy bootstrap user: %v", err)
	}
	bootstrapQuery := database.Dialect().RewritePlaceholders(
		`INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at) VALUES (?, ?, ?)`)
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if _, err := database.Writer().ExecContext(ctx, bootstrapQuery, int64(1), userID, now); err != nil {
		t.Fatalf("seeding rolling-deploy identity_bootstrap: %v", err)
	}
	return userID
}

func insertRollingDeployLegacyPushSubscription(t *testing.T, database *DB, endpoint string, now int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, created_at)
		VALUES (?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		endpoint, "legacy-p256dh", "legacy-auth", now).Scan(&id); err != nil {
		t.Fatalf("legacy push_subscriptions INSERT omitting user_id failed after all migrations: %v", err)
	}
	return id
}

func insertRollingDeployLegacyDeviceRegistration(t *testing.T, database *DB, token string, now int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO device_registrations (device_token, platform, created_at, updated_at)
		VALUES (?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		token, "android", now, now).Scan(&id); err != nil {
		t.Fatalf("legacy device_registrations INSERT omitting user_id failed after all migrations: %v", err)
	}
	return id
}

func rollingDeployRowUserID(t *testing.T, database *DB, table string, id int64) sql.NullInt64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`SELECT user_id FROM ` + table + ` WHERE id = ?`)
	var userID sql.NullInt64
	//#nosec G201,G701 -- table is a test-owned literal selected by callers in this file; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&userID); err != nil {
		t.Fatalf("read %s.user_id for id %d: %v", table, id, err)
	}
	return userID
}

func insertRollingDeployCompatBook(t *testing.T, database *DB, title string, now int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, created_at, updated_at)
		VALUES (?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL template passed through the dialect placeholder rewriter; all row values are bound parameters
	if err := database.Writer().QueryRowContext(context.Background(), query, title, now, now).Scan(&id); err != nil {
		t.Fatalf("insert rolling deploy compat book %q: %v", title, err)
	}
	return id
}

func assertRollingDeployCompatChildFK(t *testing.T, database *DB, table string, id, wantEditionID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT edition_id FROM ` + table + ` WHERE id = ?`)
	var gotEditionID int64
	//#nosec G201,G701 -- table is a test-owned literal selected by callers in this file; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&gotEditionID); err != nil {
		t.Fatalf("read %s child %d edition_id: %v", table, id, err)
	}
	if gotEditionID != wantEditionID {
		t.Fatalf("%s child %d edition_id = %d, want %d", table, id, gotEditionID, wantEditionID)
	}
}

func TestMigrationSourceRollingDeployCompatibilityGuard(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	migrationsRoot := filepath.Join(repoRoot, "internal", "db", "migrations")

	for i, entry := range rollingDeployMigrationAllowList {
		if entry.pathSuffix == "" {
			t.Fatalf("allowlist entry #%d missing pathSuffix", i)
		}
		if entry.detector == "" {
			t.Fatalf("allowlist entry %s %q missing detector", entry.pathSuffix, entry.snippet)
		}
		if entry.snippet == "" {
			t.Fatalf("allowlist entry %s missing snippet", entry.pathSuffix)
		}
		if entry.reason == "" {
			t.Fatalf("allowlist entry %s %q missing reason", entry.pathSuffix, entry.snippet)
		}
	}

	hits := make([]int, len(rollingDeployMigrationAllowList))
	var violations []string
	files := testutil.WalkGoSourceFiles(t, []string{migrationsRoot}, testutil.WalkOptions{Extensions: []string{".sql"}})
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read migration %q: %v", path, err)
		}

		isSQLiteMigration := !strings.Contains(filepath.ToSlash(path), "/migrations/postgres/")
		for _, finding := range rollingDeployMigrationFindings(path, string(raw), isSQLiteMigration) {
			if rollingDeployMigrationFindingAllowed(finding, hits) {
				continue
			}
			violations = append(violations,
				finding.path+":"+strconv.Itoa(finding.line)+": "+finding.message+": "+firstLine(strings.TrimSpace(finding.statement)))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"migration rolling-deploy compatibility violations:\n%s\n\nFix: use expand/contract migrations. ADD COLUMN ... NOT NULL must carry a DEFAULT in the same added-column clause; identity_bootstrap user_id backfills must include an EXISTS bootstrap guard; destructive/tightening operations require a narrow allowlist entry.",
			strings.Join(violations, "\n"),
		)
	}

	var stale []string
	for i, count := range hits {
		entry := rollingDeployMigrationAllowList[i]
		if count != 1 {
			stale = append(stale, entry.pathSuffix+" "+entry.detector+" "+strconv.Quote(entry.snippet)+" expected hits 1 got "+strconv.Itoa(count))
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("rollingDeployMigrationAllowList entries did not match exactly one finding:\n%s", strings.Join(stale, "\n"))
	}
}

func TestDBRepositorySQLAvoidsWildcardSelects(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dbRoot := filepath.Dir(thisFile)

	var violations []string
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})
	var scannedFiles []string
	for _, path := range files {
		if filepath.Base(path) == filepath.Base(thisFile) {
			continue
		}
		scannedFiles = append(scannedFiles, path)
	}
	violations = append(violations, wildcardSelectViolationsForFiles(t, scannedFiles)...)

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository wildcard SELECT compatibility violations:\n%s\n\nFix: enumerate the SELECT projection explicitly. SELECT * changes scan order/arity when migrations add columns.",
			strings.Join(violations, "\n"),
		)
	}
}

func TestNotNullAddColumnDefaultDetectorSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{
			name: "not null with default",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual';",
			want: false,
		},
		{
			name: "not null with null default",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT NULL;",
			want: true,
		},
		{
			name: "not null with parenthesized null default",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT (NULL);",
			want: true,
		},
		{
			name: "not null without default",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL;",
			want: true,
		},
		{
			name: "postgres add column without column keyword",
			sql:  "ALTER TABLE books ADD source TEXT NOT NULL;",
			want: true,
		},
		{
			name: "postgres add column if not exists",
			sql:  "ALTER TABLE IF EXISTS books ADD COLUMN IF NOT EXISTS source TEXT NOT NULL;",
			want: true,
		},
		{
			name: "postgres add if not exists without column keyword",
			sql:  "ALTER TABLE IF EXISTS books ADD IF NOT EXISTS source TEXT NOT NULL;",
			want: true,
		},
		{
			name: "quoted default column name does not satisfy default keyword",
			sql:  `ALTER TABLE books ADD COLUMN "DEFAULT" TEXT NOT NULL;`,
			want: true,
		},
		{
			name: "default in line comment does not satisfy",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL; -- DEFAULT 'manual'",
			want: true,
		},
		{
			name: "default in string does not satisfy",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL CHECK (source <> 'DEFAULT');",
			want: true,
		},
		{
			name: "default in check expression does not satisfy",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL CHECK (DEFAULT <> 'manual');",
			want: true,
		},
		{
			name: "each add column clause checked",
			sql:  "ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual', ADD COLUMN media_type TEXT NOT NULL;",
			want: true,
		},
		{
			name: "nullable add column",
			sql:  "ALTER TABLE books ADD COLUMN subtitle TEXT;",
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := hasFinding(rollingDeployMigrationFindings("fixture.sql", tc.sql, true), "add_column_not_null_without_default")
			if got != tc.want {
				t.Fatalf("not null add column finding = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMigrationDestructiveDetectorSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		sql      string
		detector string
	}{
		{name: "drop table", sql: "DROP TABLE old_books;", detector: "drop_table"},
		{name: "drop column", sql: "ALTER TABLE books DROP COLUMN old_title;", detector: "drop_column"},
		{name: "postgres drop column without column keyword", sql: "ALTER TABLE IF EXISTS books DROP old_title;", detector: "drop_column"},
		{name: "postgres drop column if exists", sql: "ALTER TABLE books DROP COLUMN IF EXISTS old_title;", detector: "drop_column"},
		{name: "postgres drop if exists without column keyword", sql: "ALTER TABLE books DROP IF EXISTS old_title;", detector: "drop_column"},
		{name: "rename table", sql: "ALTER TABLE books RENAME TO library_books;", detector: "rename_table"},
		{name: "rename column", sql: "ALTER TABLE books RENAME COLUMN title TO display_title;", detector: "rename_column"},
		{name: "postgres rename column without column keyword", sql: "ALTER TABLE IF EXISTS books RENAME title TO display_title;", detector: "rename_column"},
		{name: "set not null", sql: "ALTER TABLE books ALTER COLUMN title SET NOT NULL;", detector: "alter_column_set_not_null"},
		{name: "postgres set not null without column keyword", sql: "ALTER TABLE IF EXISTS books ALTER title SET NOT NULL;", detector: "alter_column_set_not_null"},
		{name: "drop constraint", sql: "ALTER TABLE books DROP CONSTRAINT books_title_check;", detector: "drop_constraint"},
		{name: "sqlite create trigger", sql: "CREATE TRIGGER books_no_update BEFORE UPDATE ON books BEGIN SELECT RAISE(ABORT, 'x'); END;", detector: "create_trigger"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !hasFinding(rollingDeployMigrationFindings("fixture.sql", tc.sql, true), tc.detector) {
				t.Fatalf("missing detector %q for %s", tc.detector, tc.sql)
			}
		})
	}

	if hasFinding(rollingDeployMigrationFindings("fixture.sql", "CREATE TRIGGER pg_trigger BEFORE UPDATE ON books EXECUTE FUNCTION update();", false), "create_trigger") {
		t.Fatal("Postgres CREATE TRIGGER should not be reported by the SQLite trigger detector")
	}
}

func TestIdentityBootstrapUserIDBackfillGuardDetectorSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{
			name: "guarded backfill",
			sql: `UPDATE push_subscriptions
				SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
				WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);`,
			want: false,
		},
		{
			name: "unguarded update rewrites nulls to null before bootstrap",
			sql:  "UPDATE push_subscriptions SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1) WHERE user_id IS NULL;",
			want: true,
		},
		{
			name: "or guard still rewrites nulls before bootstrap",
			sql: `UPDATE push_subscriptions
				SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
				WHERE user_id IS NULL OR EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);`,
			want: true,
		},
		{
			name: "trailing or bypass still rewrites before bootstrap",
			sql: `UPDATE push_subscriptions
				SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
				WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1) OR 1 = 1;`,
			want: true,
		},
		{
			name: "missing null filter",
			sql: `UPDATE push_subscriptions
				SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
				WHERE EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);`,
			want: true,
		},
		{
			name: "other user id update",
			sql:  "UPDATE sessions SET user_id = 1 WHERE id = 2;",
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := hasFinding(rollingDeployMigrationFindings("fixture.sql", tc.sql, true), "identity_bootstrap_user_id_backfill_without_exists_guard")
			if got != tc.want {
				t.Fatalf("identity bootstrap backfill guard finding = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRollingDeployInlineAllowMarkerIgnoredInStringLiteral(t *testing.T) {
	t.Parallel()

	sql := `ALTER TABLE books DROP COLUMN old_title, ADD CHECK ('lit-ledger:rolling-deploy-compat allow drop_column' <> '');`
	findings := rollingDeployMigrationFindings("fixture.sql", sql, true)
	var dropColumnFinding rollingDeployMigrationFinding
	for _, finding := range findings {
		if finding.detector == "drop_column" {
			dropColumnFinding = finding
			break
		}
	}
	if dropColumnFinding.detector == "" {
		t.Fatalf("missing drop_column finding for %s", sql)
	}

	hits := make([]int, len(rollingDeployMigrationAllowList))
	if rollingDeployMigrationFindingAllowed(dropColumnFinding, hits) {
		t.Fatal("string literal inline allow marker bypassed drop_column finding")
	}
}

func TestRollingDeployAllowListSnippetIgnoresCommentsAndStrings(t *testing.T) {
	t.Parallel()

	findings := rollingDeployMigrationFindings(
		"internal/db/migrations/021_editions.sql",
		"DROP TABLE books /* DROP TABLE _editions_021_survivors */;",
		true,
	)
	var dropTableFinding rollingDeployMigrationFinding
	for _, finding := range findings {
		if finding.detector == "drop_table" {
			dropTableFinding = finding
			break
		}
	}
	if dropTableFinding.detector == "" {
		t.Fatal("missing drop_table finding for spoof fixture")
	}

	hits := make([]int, len(rollingDeployMigrationAllowList))
	if rollingDeployMigrationFindingAllowed(dropTableFinding, hits) {
		t.Fatal("allowlist snippet in comment bypassed drop_table finding")
	}
}

func TestWildcardSelectDetectorSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{name: "select star", sql: "SELECT * FROM books", want: true},
		{name: "select star then column", sql: "SELECT *, id FROM books", want: true},
		{name: "select alias star", sql: "SELECT b.*, a.name FROM books b JOIN authors a ON a.id = b.id", want: true},
		{name: "select quoted alias star", sql: `SELECT "b".*, a.name FROM books b`, want: true},
		{name: "select wildcard after expression", sql: "SELECT id, * FROM books", want: true},
		{name: "select distinct on star", sql: "SELECT DISTINCT ON (book_id) * FROM book_formats", want: true},
		{name: "select distinct on alias star", sql: "SELECT DISTINCT ON (b.id) b.*, a.name FROM books b JOIN authors a ON a.id = b.id", want: true},
		{name: "count star false positive", sql: "SELECT COUNT(*) FROM books", want: false},
		{name: "distinct on count star false positive", sql: "SELECT DISTINCT ON (COUNT(*)) id FROM books", want: false},
		{name: "string star false positive", sql: "SELECT '*' AS marker FROM books", want: false},
		{name: "quoted star identifier false positive", sql: `SELECT "*" FROM books`, want: false},
		{name: "qualified quoted star identifier false positive", sql: `SELECT books."*" FROM books`, want: false},
		{name: "multiplication false positive", sql: "SELECT price * quantity FROM line_items", want: false},
		{name: "numeric multiplication false positive", sql: "SELECT 1 * quantity FROM line_items", want: false},
		{name: "positional parameter multiplication false positive", sql: "SELECT $1 * quantity FROM line_items", want: false},
		{name: "question parameter multiplication false positive", sql: "SELECT ? * quantity FROM line_items", want: false},
		{name: "parenthesized expression multiplication false positive", sql: "SELECT (price + tax) * quantity FROM line_items", want: false},
		{name: "where glob false positive", sql: "SELECT id FROM books WHERE title GLOB '*'", want: false},
		{name: "subquery wildcard", sql: "SELECT id FROM (SELECT * FROM books) b", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := len(wildcardSelectMatches(tc.sql)) > 0
			if got != tc.want {
				t.Fatalf("wildcardSelectMatches(%q) found match = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}

func TestSQLLexerSkipsDollarQuotedBodies(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
	}{
		{
			name: "empty tag",
			sql: `CREATE FUNCTION compat_fixture() RETURNS void
AS $$
BEGIN
	DROP TABLE books;
	SELECT * FROM books;
END
$$ LANGUAGE plpgsql;`,
		},
		{
			name: "named tag",
			sql: `CREATE FUNCTION compat_fixture() RETURNS void
AS $body$
BEGIN
	DROP TABLE books;
	SELECT * FROM books;
END
$body$ LANGUAGE plpgsql;`,
		},
		{
			name: "nested different tag",
			sql: `CREATE FUNCTION compat_fixture() RETURNS void
AS $function$
BEGIN
	PERFORM $q$SELECT * FROM books$q$;
END
$function$ LANGUAGE plpgsql;`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if hasFinding(rollingDeployMigrationFindings("fixture.sql", tc.sql, false), "drop_table") {
				t.Fatalf("dollar-quoted body was scanned for destructive migration SQL:\n%s", tc.sql)
			}
			if matches := wildcardSelectMatches(tc.sql); len(matches) > 0 {
				t.Fatalf("dollar-quoted body was scanned for wildcard SELECTs: %+v", matches)
			}
		})
	}
}

func TestMigrationDoBlockRequiresExplicitException(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
	}{
		{
			name: "dollar quoted block",
			sql: `DO $$
BEGIN
	ALTER TABLE books DROP COLUMN old_title;
END
$$;`,
		},
		{
			name: "single quoted block",
			sql:  "DO 'BEGIN ALTER TABLE books DROP COLUMN old_title; END';",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings := rollingDeployMigrationFindings("fixture.sql", tc.sql, false)
			if !hasFinding(findings, "do_block") {
				t.Fatalf("missing do_block finding for executable migration block: %#v", findings)
			}
		})
	}
}

func TestSQLStatementAroundIgnoresDollarQuotedSemicolons(t *testing.T) {
	t.Parallel()

	sql := `CREATE FUNCTION compat_fixture() RETURNS void
AS $$
BEGIN
	PERFORM 1;
END
$$ LANGUAGE plpgsql;
ALTER TABLE books DROP COLUMN old_title;`

	findings := rollingDeployMigrationFindings("fixture.sql", sql, false)
	var dropColumnFinding rollingDeployMigrationFinding
	for _, finding := range findings {
		if finding.detector == "drop_column" {
			dropColumnFinding = finding
			break
		}
	}
	if dropColumnFinding.detector == "" {
		t.Fatalf("missing drop_column finding for %s", sql)
	}
	if dropColumnFinding.line != 7 {
		t.Fatalf("drop_column line = %d, want 7", dropColumnFinding.line)
	}
	if !strings.HasPrefix(dropColumnFinding.statement, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatalf("statement = %q, want ALTER TABLE statement only", dropColumnFinding.statement)
	}
}

func TestWildcardSelectViolationsDetectsConstantConcatenation(t *testing.T) {
	t.Parallel()

	source := `package fixture

func query() string {
	return "SELECT " + "*" + " FROM books"
}
`
	violations := wildcardSelectViolationsInSource(t, "fixture.go", []byte(source))
	if len(violations) != 1 {
		t.Fatalf("wildcardSelectViolationsInSource returned %d violations, want 1: %#v", len(violations), violations)
	}
}

func TestWildcardSelectViolationsDetectsConstantIdentifierConcatenation(t *testing.T) {
	t.Parallel()

	source := `package fixture

const star = "*"
const query = "SELECT " + star + " FROM books"
`
	violations := wildcardSelectViolationsInSource(t, "fixture.go", []byte(source))
	if len(violations) != 1 {
		t.Fatalf("wildcardSelectViolationsInSource returned %d violations, want 1: %#v", len(violations), violations)
	}
}

func TestWildcardSelectViolationsSkipsConcatenatedDollarQuote(t *testing.T) {
	t.Parallel()

	source := `package fixture

func query() string {
	return "SELECT " + "$$*$$" + " AS marker FROM books"
}
`
	violations := wildcardSelectViolationsInSource(t, "fixture.go", []byte(source))
	if len(violations) != 0 {
		t.Fatalf("wildcardSelectViolationsInSource returned violations for dollar-quoted marker: %#v", violations)
	}
}

func TestDoBlockAllowSnippetMatchesBodyOnly(t *testing.T) {
	t.Parallel()

	if !doBlockBodyContains(`DO $body$
BEGIN
	ALTER TABLE books DROP COLUMN old_title;
END
$body$;`, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("expected DO allow snippet to match the procedural body")
	}
	if doBlockBodyContains(`DO $body$
BEGIN
	PERFORM 1;
END
$body$;`, "DO $body$") {
		t.Fatal("DO allow snippet matched outer block delimiter instead of body")
	}
	if !doBlockBodyContains("DO 'BEGIN ALTER TABLE books DROP COLUMN old_title; END';", "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("expected single-quoted DO allow snippet to match the procedural body")
	}
	if doBlockBodyContains(`DO $body$
BEGIN
	-- ALTER TABLE books DROP COLUMN old_title;
	PERFORM 1;
END
$body$;`, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("DO allow snippet matched a comment inside the procedural body")
	}
	if doBlockBodyContains(`DO $body$
BEGIN
	PERFORM 'ALTER TABLE books DROP COLUMN old_title';
END
$body$;`, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("DO allow snippet matched a string literal inside the procedural body")
	}
	if !doBlockBodyContains(`DO -- '$fake$'
$$
BEGIN
	ALTER TABLE books DROP COLUMN old_title;
END
$$;`, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("DO allow snippet did not skip a line comment before the procedural body")
	}
	if !doBlockBodyContains(`DO /* '$fake$' */
$$
BEGIN
	ALTER TABLE books DROP COLUMN old_title;
END
$$;`, "ALTER TABLE books DROP COLUMN old_title") {
		t.Fatal("DO allow snippet did not skip a block comment before the procedural body")
	}
}

func TestBookProjectionConstantsAvoidWildcards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		projection string
	}{
		{name: "bookSelectColumns", projection: bookSelectColumns},
		{name: "bookSelectColumnsAliased", projection: bookSelectColumnsAliased},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			query := "SELECT " + tc.projection + " FROM books"
			if matches := wildcardSelectMatches(query); len(matches) > 0 {
				t.Fatalf("%s contains wildcard SELECT projection tokens: %+v", tc.name, matches)
			}
		})
	}
}

func rollingDeployMigrationFindings(path, sqlText string, isSQLiteMigration bool) []rollingDeployMigrationFinding {
	tokens := lexSQLTokens(sqlText)
	var findings []rollingDeployMigrationFinding

	for i := 0; i < len(tokens); i++ {
		stmtEnd := sqlStatementEnd(tokens, i)

		if tokenKeyword(tokens, i, "DO") && sqlTokenStartsStatement(tokens, i) {
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "do_block", "DO blocks execute procedural SQL during migration and require an explicit rolling-deploy compatibility exception"))
		}
		if tokenKeyword(tokens, i, "UPDATE") && sqlTokenStartsStatement(tokens, i) {
			statement := sqlStatementAround(sqlText, tokens[i].start)
			if identityBootstrapUserIDBackfill(statement) && !identityBootstrapUserIDBackfillGuarded(statement) {
				findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "identity_bootstrap_user_id_backfill_without_exists_guard", "identity_bootstrap user_id backfills must guard against rewriting rows to NULL before bootstrap completes"))
			}
		}
		if tokenKeyword(tokens, i, "DROP") && tokenKeyword(tokens, i+1, "TABLE") {
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "drop_table", "DROP TABLE requires an explicit rolling-deploy compatibility exception"))
		}
		if isSQLiteMigration && tokenKeyword(tokens, i, "CREATE") {
			triggerIndex := i + 1
			if tokenKeyword(tokens, triggerIndex, "TEMP") || tokenKeyword(tokens, triggerIndex, "TEMPORARY") {
				triggerIndex++
			}
			if tokenKeyword(tokens, triggerIndex, "TRIGGER") {
				findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "create_trigger", "CREATE TRIGGER in a SQLite migration requires an explicit rolling-deploy compatibility exception"))
			}
		}
		if tokenKeyword(tokens, i, "ALTER") && tokenKeyword(tokens, i+1, "TABLE") {
			findings = append(findings, alterTableRollingDeployFindings(path, sqlText, tokens, i, stmtEnd)...)
		}
	}

	return findings
}

func identityBootstrapUserIDBackfill(statement string) bool {
	return sqlTokenSequenceContains(statement, "SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)")
}

func identityBootstrapUserIDBackfillGuarded(statement string) bool {
	tokens := lexSQLTokens(statement)
	whereIndex := -1
	for i := range tokens {
		if tokenKeyword(tokens, i, "WHERE") {
			whereIndex = i
			break
		}
	}
	if whereIndex < 0 {
		return false
	}

	whereTokens := tokens[whereIndex:]
	if topLevelKeywordIndex(whereTokens, "OR") >= 0 {
		return false
	}
	return sqlTokenSliceContains(whereTokens, "WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1)")
}

func topLevelKeywordIndex(tokens []sqlToken, keyword string) int {
	depth := 0
	for i, token := range tokens {
		switch token.text {
		case "(":
			depth++
		case ")":
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && sqlTokenKeyword(token, keyword) {
				return i
			}
		}
	}
	return -1
}

func alterTableRollingDeployFindings(path, sqlText string, tokens []sqlToken, stmtStart, stmtEnd int) []rollingDeployMigrationFinding {
	var findings []rollingDeployMigrationFinding
	for i := alterTableActionStart(tokens, stmtStart, stmtEnd); i < stmtEnd; {
		clauseEnd := addColumnClauseEnd(tokens, i+1, stmtEnd)
		switch {
		case tokenKeyword(tokens, i, "ADD"):
			clauseStart, _, ok := addColumnActionBounds(tokens, i, clauseEnd)
			if ok && addColumnClauseHasTopLevelNotNull(tokens, clauseStart, clauseEnd) &&
				!addColumnClauseHasTopLevelNonNullDefault(tokens, clauseStart, clauseEnd) {
				findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "add_column_not_null_without_default", "ADD COLUMN NOT NULL without DEFAULT"))
			}
		case tokenKeyword(tokens, i, "DROP") && tokenKeyword(tokens, i+1, "CONSTRAINT"):
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "drop_constraint", "DROP CONSTRAINT requires an explicit rolling-deploy compatibility exception"))
		case tokenKeyword(tokens, i, "DROP") && dropColumnAction(tokens, i, clauseEnd):
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "drop_column", "DROP COLUMN requires an explicit rolling-deploy compatibility exception"))
		case tokenKeyword(tokens, i, "RENAME") && renameColumnAction(tokens, i, clauseEnd):
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "rename_column", "RENAME COLUMN requires an explicit rolling-deploy compatibility exception"))
		case tokenKeyword(tokens, i, "RENAME") && tokenKeyword(tokens, i+1, "TO"):
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "rename_table", "RENAME TABLE requires an explicit rolling-deploy compatibility exception"))
		case tokenKeyword(tokens, i, "ALTER") && alterColumnActionSetsNotNull(tokens, i, clauseEnd):
			findings = append(findings, newRollingDeployMigrationFinding(path, sqlText, tokens[i], "alter_column_set_not_null", "ALTER COLUMN SET NOT NULL requires an explicit rolling-deploy compatibility exception"))
		}
		i = clauseEnd
		if i < stmtEnd && tokens[i].text == "," {
			i++
		}
	}
	return findings
}

func alterTableActionStart(tokens []sqlToken, stmtStart, stmtEnd int) int {
	i := stmtStart + 2
	if tokenKeyword(tokens, i, "IF") && tokenKeyword(tokens, i+1, "EXISTS") {
		i += 2
	}
	if tokenKeyword(tokens, i, "ONLY") {
		i++
	}
	if i < stmtEnd {
		i++
	}
	for i+1 < stmtEnd && tokens[i].text == "." {
		i += 2
	}
	if i < stmtEnd && tokens[i].text == "*" {
		i++
	}
	return i
}

func addColumnActionBounds(tokens []sqlToken, addIndex, stmtEnd int) (int, int, bool) {
	columnIndex := addIndex + 1
	if tokenKeyword(tokens, columnIndex, "COLUMN") {
		columnIndex++
	}
	if tokenKeyword(tokens, columnIndex, "IF") && tokenKeyword(tokens, columnIndex+1, "NOT") && tokenKeyword(tokens, columnIndex+2, "EXISTS") {
		columnIndex += 3
	}
	if columnIndex >= stmtEnd || !tokenLooksLikeIdentifier(tokens[columnIndex]) || tokenKeyword(tokens, columnIndex, "CONSTRAINT") {
		return 0, 0, false
	}
	clauseStart := columnIndex + 1
	return clauseStart, addColumnClauseEnd(tokens, clauseStart, stmtEnd), true
}

func dropColumnAction(tokens []sqlToken, dropIndex, stmtEnd int) bool {
	columnIndex := dropIndex + 1
	if tokenKeyword(tokens, columnIndex, "COLUMN") {
		columnIndex++
	}
	if tokenKeyword(tokens, columnIndex, "IF") && tokenKeyword(tokens, columnIndex+1, "EXISTS") {
		columnIndex += 2
	}
	return columnIndex < stmtEnd &&
		tokenLooksLikeIdentifier(tokens[columnIndex]) &&
		!tokenKeyword(tokens, columnIndex, "CONSTRAINT")
}

func renameColumnAction(tokens []sqlToken, renameIndex, stmtEnd int) bool {
	columnIndex := renameIndex + 1
	if tokenKeyword(tokens, columnIndex, "COLUMN") {
		columnIndex++
	}
	if columnIndex >= stmtEnd ||
		tokenKeyword(tokens, columnIndex, "CONSTRAINT") ||
		tokenKeyword(tokens, columnIndex, "TO") ||
		!tokenLooksLikeIdentifier(tokens[columnIndex]) {
		return false
	}
	clauseEnd := addColumnClauseEnd(tokens, columnIndex+1, stmtEnd)
	for i := columnIndex + 1; i < clauseEnd; i++ {
		if tokenKeyword(tokens, i, "TO") {
			return true
		}
	}
	return false
}

func alterColumnActionSetsNotNull(tokens []sqlToken, alterIndex, stmtEnd int) bool {
	columnIndex := alterIndex + 1
	if tokenKeyword(tokens, columnIndex, "COLUMN") {
		columnIndex++
	}
	if columnIndex >= stmtEnd ||
		tokenKeyword(tokens, columnIndex, "TABLE") ||
		tokenKeyword(tokens, columnIndex, "CONSTRAINT") ||
		!tokenLooksLikeIdentifier(tokens[columnIndex]) {
		return false
	}
	clauseEnd := addColumnClauseEnd(tokens, columnIndex+1, stmtEnd)
	return alterColumnSetsNotNull(tokens, columnIndex+1, clauseEnd)
}

func addColumnClauseEnd(tokens []sqlToken, start, stmtEnd int) int {
	depth := 0
	for i := start; i < stmtEnd; i++ {
		switch tokens[i].text {
		case "(":
			depth++
		case ")":
			if depth > 0 {
				depth--
			}
		case ",":
			if depth == 0 {
				return i
			}
		}
	}
	return stmtEnd
}

func addColumnClauseHasTopLevelNotNull(tokens []sqlToken, start, end int) bool {
	depth := 0
	for i := start; i < end; i++ {
		switch tokens[i].text {
		case "(":
			depth++
		case ")":
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && tokenKeyword(tokens, i, "NOT") && tokenKeyword(tokens, i+1, "NULL") {
				return true
			}
		}
	}
	return false
}

func addColumnClauseHasTopLevelNonNullDefault(tokens []sqlToken, start, end int) bool {
	depth := 0
	for i := start; i < end; i++ {
		switch tokens[i].text {
		case "(":
			depth++
		case ")":
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && tokenKeyword(tokens, i, "DEFAULT") {
				return !defaultExpressionIsNull(tokens, i+1, end)
			}
		}
	}
	return false
}

func defaultExpressionIsNull(tokens []sqlToken, start, end int) bool {
	i := start
	for i < end && tokens[i].text == "(" {
		i++
	}
	if !tokenKeyword(tokens, i, "NULL") {
		return false
	}
	i++
	for i < end && tokens[i].text == ")" {
		i++
	}
	return i <= end
}

func alterColumnSetsNotNull(tokens []sqlToken, start, stmtEnd int) bool {
	for i := start; i < stmtEnd; i++ {
		if tokenKeyword(tokens, i, "SET") && tokenKeyword(tokens, i+1, "NOT") && tokenKeyword(tokens, i+2, "NULL") {
			return true
		}
		if tokens[i].text == "," {
			return false
		}
	}
	return false
}

func newRollingDeployMigrationFinding(path, sqlText string, tok sqlToken, detector, message string) rollingDeployMigrationFinding {
	return rollingDeployMigrationFinding{
		path:      path,
		line:      tok.line,
		detector:  detector,
		statement: sqlStatementAround(sqlText, tok.start),
		message:   message,
	}
}

func rollingDeployMigrationFindingAllowed(finding rollingDeployMigrationFinding, hits []int) bool {
	for i, entry := range rollingDeployMigrationAllowList {
		if !strings.HasSuffix(filepath.ToSlash(finding.path), entry.pathSuffix) ||
			entry.detector != finding.detector {
			continue
		}
		matched := sqlTokenSequenceContains(finding.statement, entry.snippet)
		if finding.detector == "do_block" {
			matched = doBlockBodyContains(finding.statement, entry.snippet)
		}
		if matched {
			hits[i]++
			return true
		}
	}
	return false
}

func doBlockBodyContains(statement, snippet string) bool {
	body, ok := sqlDoBlockBody(statement)
	return ok && sqlTokenSequenceContains(body, snippet)
}

func sqlDoBlockBody(statement string) (string, bool) {
	for i := 0; i < len(statement); i++ {
		switch statement[i] {
		case '\'':
			body, _ := sqlSingleQuotedStringBody(statement, i)
			return body, true
		case '$':
			openEnd, ok := sqlDollarQuoteOpenEnd(statement, i)
			if !ok {
				continue
			}
			closeEnd := sqlDollarQuoteEnd(statement, i)
			if closeEnd <= openEnd {
				return "", false
			}
			tag := statement[i:openEnd]
			return statement[openEnd : closeEnd-len(tag)], true
		case '-':
			if i+1 < len(statement) && statement[i+1] == '-' {
				i += 2
				for i < len(statement) && statement[i] != '\n' {
					i++
				}
			}
		case '/':
			if i+1 < len(statement) && statement[i+1] == '*' {
				i += 2
				for i < len(statement) && !strings.HasPrefix(statement[i:], "*/") {
					i++
				}
				if i < len(statement) {
					i++
				}
			}
		}
	}
	return "", false
}

func sqlSingleQuotedStringBody(sqlText string, start int) (string, int) {
	i := start + 1
	var body strings.Builder
	for i < len(sqlText) {
		if sqlText[i] == '\'' {
			i++
			if i < len(sqlText) && sqlText[i] == '\'' {
				body.WriteByte('\'')
				i++
				continue
			}
			return body.String(), i
		}
		body.WriteByte(sqlText[i])
		i++
	}
	return body.String(), i
}

func sqlTokenSequenceContains(sqlText, snippet string) bool {
	return sqlTokenSliceContains(lexSQLTokens(sqlText), snippet)
}

func sqlTokenSliceContains(tokens []sqlToken, snippet string) bool {
	want := lexSQLTokens(snippet)
	if len(want) == 0 || len(want) > len(tokens) {
		return false
	}
	for i := 0; i <= len(tokens)-len(want); i++ {
		match := true
		for j := range want {
			if !sqlTokensEquivalent(tokens[i+j], want[j]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func sqlTokensEquivalent(a, b sqlToken) bool {
	if a.quoted || b.quoted {
		return a.quoted == b.quoted && a.text == b.text
	}
	if tokenLooksLikeIdentifier(a) && tokenLooksLikeIdentifier(b) {
		return strings.EqualFold(a.text, b.text)
	}
	return a.text == b.text
}

func hasFinding(findings []rollingDeployMigrationFinding, detector string) bool {
	for _, finding := range findings {
		if finding.detector == detector {
			return true
		}
	}
	return false
}

func wildcardSelectViolationsInSource(t *testing.T, path string, source []byte) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, source, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}
	info := typeInfoForFiles(fset, []*ast.File{fileAST})
	return wildcardSelectViolationsInAST(t, fset, path, fileAST, info)
}

type wildcardSelectParsedFile struct {
	path string
	file *ast.File
}

func wildcardSelectViolationsForFiles(t *testing.T, paths []string) []string {
	t.Helper()

	fset := token.NewFileSet()
	groups := map[string][]wildcardSelectParsedFile{}
	for _, path := range paths {
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		key := filepath.Dir(path) + string(filepath.ListSeparator) + fileAST.Name.Name
		groups[key] = append(groups[key], wildcardSelectParsedFile{path: path, file: fileAST})
	}

	var violations []string
	for _, group := range groups {
		files := make([]*ast.File, 0, len(group))
		for _, parsed := range group {
			files = append(files, parsed.file)
		}
		info := typeInfoForFiles(fset, files)
		for _, parsed := range group {
			violations = append(violations, wildcardSelectViolationsInAST(t, fset, parsed.path, parsed.file, info)...)
		}
	}
	return violations
}

func typeInfoForFiles(fset *token.FileSet, files []*ast.File) *types.Info {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	if len(files) == 0 {
		return info
	}
	config := types.Config{
		Importer: importer.Default(),
		Error:    func(error) {},
	}
	_, _ = config.Check(files[0].Name.Name, fset, files, info)
	return info
}

func wildcardSelectViolationsInAST(t *testing.T, fset *token.FileSet, path string, fileAST *ast.File, info *types.Info) []string {
	t.Helper()

	var violations []string
	ast.Inspect(fileAST, func(n ast.Node) bool {
		expr, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		value, ok := staticStringExprValue(expr, info)
		if !ok {
			return true
		}
		if len(wildcardSelectMatches(value)) == 0 {
			return false
		}
		violations = append(violations, fset.Position(expr.Pos()).String()+": wildcard SELECT in repository SQL: "+firstLine(value))
		return false
	})
	return violations
}

func staticStringExprValue(expr ast.Expr, info *types.Info) (string, bool) {
	typeValue, ok := info.Types[expr]
	if !ok || typeValue.Value == nil || typeValue.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(typeValue.Value), true
}

func wildcardSelectMatches(sql string) []sqlToken {
	tokens := lexSQLTokens(sql)
	var matches []sqlToken
	for i := 0; i < len(tokens); i++ {
		if !tokenKeyword(tokens, i, "SELECT") {
			continue
		}
		depth := 0
		selectItemStarted := false
		for j := selectProjectionStart(tokens, i); j < len(tokens); j++ {
			if depth == 0 && tokenKeyword(tokens, j, "FROM") {
				break
			}
			if depth == 0 && tokens[j].text == "," {
				selectItemStarted = false
				continue
			}
			switch tokens[j].text {
			case "(":
				if depth == 0 {
					selectItemStarted = true
				}
				depth++
				continue
			case ")":
				if depth > 0 {
					depth--
				}
				continue
			}
			if depth != 0 {
				continue
			}
			if !tokens[j].quoted && tokens[j].text == "*" && !selectItemStarted {
				matches = append(matches, tokens[j])
			}
			if tokens[j].text == "." && j+1 < len(tokens) && !tokens[j+1].quoted && tokens[j+1].text == "*" {
				matches = append(matches, tokens[j+1])
			}
			selectItemStarted = true
		}
	}
	return matches
}

func selectProjectionStart(tokens []sqlToken, selectIndex int) int {
	i := selectIndex + 1
	if tokenKeyword(tokens, i, "ALL") {
		return i + 1
	}
	if !tokenKeyword(tokens, i, "DISTINCT") {
		return i
	}
	i++
	if tokenKeyword(tokens, i, "ON") && i+1 < len(tokens) && tokens[i+1].text == "(" {
		i += 2
		depth := 1
		for i < len(tokens) && depth > 0 {
			switch tokens[i].text {
			case "(":
				depth++
			case ")":
				depth--
			}
			i++
		}
	}
	return i
}

func sqlStatementEnd(tokens []sqlToken, start int) int {
	for i := start; i < len(tokens); i++ {
		if tokens[i].text == ";" {
			return i
		}
	}
	return len(tokens)
}

func sqlTokenStartsStatement(tokens []sqlToken, index int) bool {
	if index <= 0 || index >= len(tokens) {
		return index == 0
	}
	return tokens[index-1].text == ";"
}

func sqlStatementAround(sqlText string, offset int) string {
	start, end := 0, len(sqlText)
	for _, tok := range lexSQLTokens(sqlText) {
		if tok.text != ";" {
			continue
		}
		if tok.start < offset {
			start = tok.start + 1
			continue
		}
		end = tok.start
		break
	}
	return strings.TrimSpace(sqlText[start:end])
}

func tokenKeyword(tokens []sqlToken, index int, keyword string) bool {
	return index >= 0 && index < len(tokens) && sqlTokenKeyword(tokens[index], keyword)
}

func sqlTokenKeyword(tok sqlToken, keyword string) bool {
	return !tok.quoted && strings.EqualFold(tok.text, keyword)
}

func tokenLooksLikeIdentifier(tok sqlToken) bool {
	return tok.quoted || (tok.text != "" && isSQLIdentStart(tok.text[0]))
}

func lexSQLTokens(sqlText string) []sqlToken {
	var tokens []sqlToken
	line := 1
	for i := 0; i < len(sqlText); {
		switch {
		case sqlText[i] == '\n':
			line++
			i++
		case isSQLSpace(sqlText[i]):
			i++
		case strings.HasPrefix(sqlText[i:], "--"):
			i += 2
			for i < len(sqlText) && sqlText[i] != '\n' {
				i++
			}
		case strings.HasPrefix(sqlText[i:], "/*"):
			i += 2
			for i < len(sqlText) && !strings.HasPrefix(sqlText[i:], "*/") {
				if sqlText[i] == '\n' {
					line++
				}
				i++
			}
			if i < len(sqlText) {
				i += 2
			}
		case sqlText[i] == '\'':
			i++
			for i < len(sqlText) {
				if sqlText[i] == '\n' {
					line++
				}
				if sqlText[i] == '\'' {
					i++
					if i < len(sqlText) && sqlText[i] == '\'' {
						i++
						continue
					}
					break
				}
				i++
			}
		case sqlText[i] == '"':
			start, tokenLine := i, line
			i++
			var text strings.Builder
			for i < len(sqlText) {
				if sqlText[i] == '\n' {
					line++
				}
				if sqlText[i] == '"' {
					i++
					if i < len(sqlText) && sqlText[i] == '"' {
						text.WriteByte('"')
						i++
						continue
					}
					break
				}
				text.WriteByte(sqlText[i])
				i++
			}
			tokens = append(tokens, sqlToken{text: text.String(), start: start, line: tokenLine, quoted: true})
		case sqlText[i] == '$':
			if end := sqlDollarQuoteEnd(sqlText, i); end > i {
				line += strings.Count(sqlText[i:end], "\n")
				i = end
				continue
			}
			if i+1 < len(sqlText) && isSQLDigit(sqlText[i+1]) {
				start, tokenLine := i, line
				i += 2
				for i < len(sqlText) && isSQLDigit(sqlText[i]) {
					i++
				}
				tokens = append(tokens, sqlToken{text: sqlText[start:i], start: start, line: tokenLine})
				continue
			}
			i++
		case isSQLNumberStart(sqlText, i):
			start, tokenLine := i, line
			i = sqlNumberEnd(sqlText, i)
			tokens = append(tokens, sqlToken{text: sqlText[start:i], start: start, line: tokenLine})
		case isSQLIdentStart(sqlText[i]):
			start, tokenLine := i, line
			i++
			for i < len(sqlText) && isSQLIdentPart(sqlText[i]) {
				i++
			}
			tokens = append(tokens, sqlToken{text: sqlText[start:i], start: start, line: tokenLine})
		case strings.ContainsRune("(),;.*?", rune(sqlText[i])):
			tokens = append(tokens, sqlToken{text: sqlText[i : i+1], start: i, line: line})
			i++
		default:
			i++
		}
	}
	return tokens
}

func sqlDollarQuoteEnd(sqlText string, start int) int {
	openEnd, ok := sqlDollarQuoteOpenEnd(sqlText, start)
	if !ok {
		return -1
	}
	tag := sqlText[start:openEnd]
	if endRel := strings.Index(sqlText[openEnd:], tag); endRel >= 0 {
		return openEnd + endRel + len(tag)
	}
	return len(sqlText)
}

func sqlDollarQuoteOpenEnd(sqlText string, start int) (int, bool) {
	i := start + 1
	if i < len(sqlText) && sqlText[i] != '$' {
		if !isSQLIdentStart(sqlText[i]) {
			return 0, false
		}
		i++
		for i < len(sqlText) && isSQLDollarQuoteTagPart(sqlText[i]) {
			i++
		}
	}
	if i >= len(sqlText) || sqlText[i] != '$' {
		return 0, false
	}
	return i + 1, true
}

func isSQLNumberStart(sqlText string, index int) bool {
	return isSQLDigit(sqlText[index]) ||
		(sqlText[index] == '.' && index+1 < len(sqlText) && isSQLDigit(sqlText[index+1]))
}

func sqlNumberEnd(sqlText string, start int) int {
	i := start
	if sqlText[i] == '.' {
		i++
	}
	for i < len(sqlText) && isSQLDigit(sqlText[i]) {
		i++
	}
	if i < len(sqlText) && sqlText[i] == '.' {
		i++
		for i < len(sqlText) && isSQLDigit(sqlText[i]) {
			i++
		}
	}
	if i < len(sqlText) && (sqlText[i] == 'e' || sqlText[i] == 'E') {
		exp := i + 1
		if exp < len(sqlText) && (sqlText[exp] == '+' || sqlText[exp] == '-') {
			exp++
		}
		if exp < len(sqlText) && isSQLDigit(sqlText[exp]) {
			i = exp + 1
			for i < len(sqlText) && isSQLDigit(sqlText[i]) {
				i++
			}
		}
	}
	return i
}

func isSQLSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

func isSQLIdentStart(b byte) bool {
	return b == '_' || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isSQLIdentPart(b byte) bool {
	return isSQLIdentStart(b) || (b >= '0' && b <= '9') || b == '$'
}

func isSQLDollarQuoteTagPart(b byte) bool {
	return isSQLIdentStart(b) || isSQLDigit(b)
}

func isSQLDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
