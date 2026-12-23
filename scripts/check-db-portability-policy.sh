#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="${DB_PORTABILITY_REPO_ROOT:-$(cd "$SCRIPT_DIR/.." && pwd)}"
BASELINE_MIGRATION="${DB_PORTABILITY_BASELINE:-026_book_cover_generation.sql}"

ADR_FILE="$REPO_ROOT/docs/adr/0003-database-portability-strategy.md"
INVARIANTS_FILE="$REPO_ROOT/.llm/skills/platform-invariants/SKILL.md"
MIGRATION_DIR="$REPO_ROOT/internal/db/migrations"

BASELINE_MIGRATIONS=(
    "001_initial_schema.sql"
    "002_seed_categories.sql"
    "003_backup_history.sql"
    "004_calibre_sync.sql"
    "005_llm_embeddings.sql"
    "006_ebook_sync.sql"
    "007_mega_library_backup.sql"
    "008_notifications.sql"
    "009_user_reviews_ratings.sql"
    "010_push_subscriptions.sql"
    "011_device_registrations.sql"
    "012_book_source.sql"
    "013_file_hash_index.sql"
    "014_calibre_presence.sql"
    "015_calibre_schedules.sql"
    "016_librarything_backfill.sql"
    "017_source_configs.sql"
    "018_book_enrichment.sql"
    "019_book_formats.sql"
    "020_book_media_type.sql"
    "021_editions.sql"
    "022_editions_canonical_format.sql"
    "023_enrichment_jobs.sql"
    "024_enrichment_jobs_unique_active.sql"
    "025_enrichment_jobs_policy_columns.sql"
    "026_book_cover_generation.sql"
)

failures=()

record_failure() {
    failures+=("$1")
}

require_file() {
    local path="$1"
    local description="$2"
    if [[ ! -f "$path" ]]; then
        record_failure "$description missing: $path"
    fi
}

migration_number() {
    local name="$1"
    printf '%s\n' "${name%%_*}"
}

migration_number_value() {
    local number="$1"
    printf '%d\n' "$((10#$number))"
}

is_baseline_migration() {
    local name="$1"
    local baseline_migration
    for baseline_migration in "${BASELINE_MIGRATIONS[@]}"; do
        if [[ "$name" == "$baseline_migration" ]]; then
            return 0
        fi
    done
    return 1
}

grep_fixed_present() {
    local pattern="$1"
    local file="$2"
    local description="$3"
    local stderr_file stderr_first_line rc=0
    stderr_file="$(mktemp)"
    grep -Fq -- "$pattern" "$file" 2>"$stderr_file" || rc=$?
    stderr_first_line="$(head -n1 "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            return 0
            ;;
        1)
            return 1
            ;;
        *)
            record_failure "grep error scanning $description in $file: exit=$rc stderr=${stderr_first_line}"
            return 2
            ;;
    esac
}

require_fixed_present() {
    local pattern="$1"
    local file="$2"
    local description="$3"
    local failure_message="$4"
    local rc=0
    grep_fixed_present "$pattern" "$file" "$description" || rc=$?
    if (( rc == 1 )); then
        record_failure "$failure_message"
    fi
}

contains_regex() {
    local pattern="$1"
    local file="$2"
    local description="$3"
    local stderr_file stderr_first_line rc=0
    stderr_file="$(mktemp)"
    grep -Eiq -- "$pattern" "$file" 2>"$stderr_file" || rc=$?
    stderr_first_line="$(head -n1 "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            return 0
            ;;
        1)
            return 1
            ;;
        *)
            record_failure "grep error scanning $description in $file: exit=$rc stderr=${stderr_first_line}"
            return 2
            ;;
    esac
}

contains_sqlite_only_syntax() {
    local file="$1"
    local description="$2"
    local stderr_file stderr_first_line rc=0
    if [[ ! -f "$file" || ! -r "$file" ]]; then
        record_failure "read error scanning $description in $file: not a readable regular file"
        return 2
    fi
    stderr_file="$(mktemp)"
    perl -0ne '
        $found = 1 if /\bSTRICT\b|CREATE\s+VIRTUAL\s+TABLE|USING\s+fts5\b|\bMATCH\b|\bAUTOINCREMENT\b|\bWITHOUT\s+ROWID\b|\bPRAGMA\b|INSERT\s+OR\s+(?:REPLACE|IGNORE)\b|\bREPLACE\s+INTO\b|\bunixepoch\s*\(|\bjson_group_(?:array|object)\s*\(|\blast_insert_rowid\s*\(|\bchanges\s*\(|\bsqlite_(?:master|schema|sequence)\b|\bCOLLATE\s+NOCASE\b/i;
        END { exit($found ? 0 : 1); }
    ' "$file" 2>"$stderr_file" || rc=$?
    stderr_first_line="$(head -n1 "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            return 0
            ;;
        1)
            return 1
            ;;
        *)
            record_failure "read error scanning $description in $file: exit=$rc stderr=${stderr_first_line}"
            return 2
            ;;
    esac
}

contains_postgres_only_syntax() {
    local file="$1"
    local description="$2"
    local stderr_file stderr_first_line rc=0
    if [[ ! -f "$file" || ! -r "$file" ]]; then
        record_failure "read error scanning $description in $file: not a readable regular file"
        return 2
    fi
    stderr_file="$(mktemp)"
    perl -0ne '
        $found = 1 if /\b(?:BIGSERIAL|SMALLSERIAL|SERIAL)\b|\bJSONB\b|\b(?:GEN_RANDOM_UUID|UUID_GENERATE_V4|NOW|TO_TSVECTOR|PLAINTO_TSQUERY|WEBSEARCH_TO_TSQUERY|TO_TSQUERY|UNNEST)\s*\(|::|CREATE\s+TYPE\b|ALTER\s+TYPE\b|CREATE\s+EXTENSION\b|COMMENT\s+ON\b|CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\b|DROP\s+INDEX\s+CONCURRENTLY\b|\bUSING\s+(?:GIN|GIST|BRIN|HASH)\b|\bILIKE\b|\bALTER\s+TABLE\b.*\bALTER\s+COLUMN\b|\b[A-Z_][A-Z0-9_]*\s*\[\s*\]/i;
        END { exit($found ? 0 : 1); }
    ' "$file" 2>"$stderr_file" || rc=$?
    stderr_first_line="$(head -n1 "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            return 0
            ;;
        1)
            return 1
            ;;
        *)
            record_failure "read error scanning $description in $file: exit=$rc stderr=${stderr_first_line}"
            return 2
            ;;
    esac
}

first_regex_match() {
    local pattern="$1"
    local file="$2"
    local description="$3"
    local __result_var="$4"
    local stderr_file stderr_first_line match rc=0
    stderr_file="$(mktemp)"
    match="$(grep -Eim1 -- "$pattern" "$file" 2>"$stderr_file")" || rc=$?
    stderr_first_line="$(head -n1 "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0)
            printf -v "$__result_var" '%s' "$match"
            return 0
            ;;
        1)
            printf -v "$__result_var" ''
            return 1
            ;;
        *)
            record_failure "grep error scanning $description in $file: exit=$rc stderr=${stderr_first_line}"
            printf -v "$__result_var" ''
            return 2
            ;;
    esac
}

validate_transaction_directives() {
    local file="$1"
    local rel_path="$2"
    local line line_number=0 directive_count=0 saw_sql=0
    if [[ ! -f "$file" || ! -r "$file" ]]; then
        record_failure "read error scanning migration transaction directives in $file: not a readable regular file"
        return 2
    fi
    while IFS= read -r line || [[ -n "$line" ]]; do
        line_number=$((line_number + 1))
        if [[ "$line" =~ ^[[:space:]]*$ ]]; then
            continue
        fi
        if [[ "$line" == *lit-ledger:migration-transaction* ]]; then
            directive_count=$((directive_count + 1))
            if (( saw_sql > 0 )); then
                record_failure "$rel_path has a migration transaction directive after SQL has started on line $line_number"
            fi
            if [[ ! "$line" =~ ^[[:space:]]*--\ lit-ledger:migration-transaction\ none[[:space:]]*$ ]]; then
                record_failure "$rel_path has an unrecognized migration transaction directive on line $line_number: $line"
            fi
        elif [[ "$line" =~ ^[[:space:]]*-- ]]; then
            continue
        else
            saw_sql=1
        fi
    done < "$file"
    if (( directive_count > 1 )); then
        record_failure "$rel_path has multiple migration transaction directives"
    fi
    if (( directive_count > 0 )) && [[ "$rel_path" != postgres/* ]]; then
        record_failure "$rel_path uses a migration transaction directive outside the Postgres migration stream"
    fi
    return 0
}

require_file "$ADR_FILE" "database portability ADR"
require_file "$INVARIANTS_FILE" "platform invariants skill"
if [[ ! -d "$MIGRATION_DIR" ]]; then
    record_failure "migration directory missing: $MIGRATION_DIR"
fi

if [[ -f "$ADR_FILE" ]]; then
    require_fixed_present "$BASELINE_MIGRATION" "$ADR_FILE" "baseline migration" "ADR 0003 must name the baseline migration $BASELINE_MIGRATION"
    require_fixed_present "lit-ledger:db-portability portable" "$ADR_FILE" "portable marker" "ADR 0003 must document the portable migration marker"
    require_fixed_present "lit-ledger:db-portability sqlite-only-approved ADR-0003" "$ADR_FILE" "SQLite-only marker" "ADR 0003 must document the SQLite-only exception marker"
    require_fixed_present "lit-ledger:db-portability postgres-only-approved ADR-0003" "$ADR_FILE" "Postgres-only marker" "ADR 0003 must document the Postgres-only exception marker"
fi

# The strategy's durable home is the invariants skill, not PLAN.md: PLAN.md is a
# remaining-work backlog that must delete landed items (see
# .llm/skills/lean-planning-docs/SKILL.md), so anchoring discoverability there
# breaks as soon as the phase lands.
if [[ -f "$INVARIANTS_FILE" ]]; then
    require_fixed_present "docs/adr/0003-database-portability-strategy.md" "$INVARIANTS_FILE" "portability ADR pointer" "platform-invariants/SKILL.md must keep the database portability strategy discoverable by naming ADR 0003"
    require_fixed_present "lit-ledger:db-portability" "$INVARIANTS_FILE" "portability marker rule" "platform-invariants/SKILL.md must state the lit-ledger:db-portability migration marker rule"
fi

if [[ -d "$MIGRATION_DIR" ]]; then
    while IFS= read -r migration; do
        rel_path="${migration#"$MIGRATION_DIR"/}"
        name="$(basename "$migration")"
        number="$(migration_number "$name")"
        if is_baseline_migration "$rel_path"; then
            continue
        fi

        if [[ ! "$number" =~ ^[0-9]+$ ]]; then
            record_failure "migration has non-numeric prefix: $rel_path"
            continue
        fi
        baseline_number="$(migration_number "$BASELINE_MIGRATION")"
        if (( $(migration_number_value "$number") <= $(migration_number_value "$baseline_number") )); then
            record_failure "$rel_path reuses a baseline migration prefix; new migrations must sort after $BASELINE_MIGRATION"
            continue
        fi

        marker_line=""
        marker_rc=0
        first_regex_match '^--[[:space:]]*lit-ledger:db-portability([[:space:]]+|$)' "$migration" "portability marker" marker_line || marker_rc=$?
        if (( marker_rc == 2 )); then
            continue
        fi
        validate_transaction_directives "$migration" "$rel_path" || continue
        case "$marker_line" in
            "")
                record_failure "$rel_path must declare '-- lit-ledger:db-portability portable', '-- lit-ledger:db-portability sqlite-only-approved ADR-0003', or '-- lit-ledger:db-portability postgres-only-approved ADR-0003'"
                ;;
            *)
                if [[ "$marker_line" =~ ^--[[:space:]]*lit-ledger:db-portability[[:space:]]+portable[[:space:]]*$ ]]; then
                    if contains_sqlite_only_syntax "$migration" "SQLite-only syntax"; then
                        record_failure "$rel_path is marked portable but contains obvious SQLite-only syntax"
                    fi
                    if contains_postgres_only_syntax "$migration" "Postgres-only syntax"; then
                        record_failure "$rel_path is marked portable but contains obvious Postgres-only syntax"
                    fi
                elif [[ "$marker_line" =~ ^--[[:space:]]*lit-ledger:db-portability[[:space:]]+sqlite-only-approved[[:space:]]+ADR-0003[[:space:]]*$ ]]; then
                    rationale_rc=0
                    contains_regex '^--[[:space:]]*Postgres:[[:space:]]*[^[:space:]]' "$migration" "Postgres rationale" || rationale_rc=$?
                    if (( rationale_rc == 1 )); then
                        record_failure "$rel_path has a SQLite-only approval but no non-empty '-- Postgres:' rationale"
                    fi
                    if [[ "$rel_path" == postgres/* ]]; then
                        record_failure "$rel_path uses a SQLite-only approval inside the Postgres migration stream"
                    fi
                elif [[ "$marker_line" =~ ^--[[:space:]]*lit-ledger:db-portability[[:space:]]+postgres-only-approved[[:space:]]+ADR-0003[[:space:]]*$ ]]; then
                    if [[ "$rel_path" != postgres/* ]]; then
                        record_failure "$rel_path has a Postgres-only approval outside the Postgres migration stream"
                    fi
                    rationale_rc=0
                    contains_regex '^--[[:space:]]*SQLite:[[:space:]]*[^[:space:]]' "$migration" "SQLite rationale" || rationale_rc=$?
                    if (( rationale_rc == 1 )); then
                        record_failure "$rel_path has a Postgres-only approval but no non-empty '-- SQLite:' rationale"
                    fi
                else
                    record_failure "$rel_path has an unrecognized db-portability marker: $marker_line"
                fi
                ;;
        esac
    done < <(find "$MIGRATION_DIR" \( -type f -o -type l \) -name '*.sql' | sort)
fi

if (( ${#failures[@]} > 0 )); then
    echo "FAIL: database portability policy drift detected"
    printf ' - %s\n' "${failures[@]}"
    exit 1
fi

echo "PASS: database portability policy is documented and migration markers are in policy"
