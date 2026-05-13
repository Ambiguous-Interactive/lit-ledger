#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
CHECK_SCRIPT="$REPO_ROOT/scripts/check-db-portability-policy.sh"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

tmp_root=""
cleanup() {
    if [[ -n "$tmp_root" && -d "$tmp_root" ]]; then
        rm -rf "$tmp_root"
    fi
}
trap cleanup EXIT INT TERM

tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/db-portability-policy-XXXXXX")"

write_minimal_repo() {
    local root="$1"
    mkdir -p "$root/docs/adr" "$root/internal/db/migrations"
    cat > "$root/docs/adr/0003-database-portability-strategy.md" <<'EOF'
# 0003 - Database portability strategy

Baseline migration boundary: 026_book_cover_generation.sql.

Markers:

```sql
-- lit-ledger:db-portability portable
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
```
EOF
    cat > "$root/PLAN.md" <<'EOF'
# Plan

- [x] Introduce a database portability strategy.
EOF
    cat > "$root/internal/db/migrations/026_book_cover_generation.sql" <<'EOF'
ALTER TABLE books ADD COLUMN cover_generated_at INTEGER;
EOF
}

run_policy() {
    local root="$1"
    DB_PORTABILITY_REPO_ROOT="$root" bash "$CHECK_SCRIPT"
}

expect_policy_fail() {
    local root="$1"
    local description="$2"
    if run_policy "$root" >/dev/null 2>&1; then
        fail "$description"
    fi
}

case_root="$tmp_root/pass"
write_minimal_repo "$case_root"
run_policy "$case_root" >/dev/null || fail "baseline-only fixture should pass"

case_root="$tmp_root/unmarked"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new unmarked migration should fail"

case_root="$tmp_root/same-prefix-after-baseline"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/026_book_cover_generation_patch.sql" <<'EOF'
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "migration sorting after baseline with same numeric prefix should fail"

case_root="$tmp_root/injected-025"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/025_identity.sql" <<'EOF'
CREATE TABLE identities (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new migration with pre-baseline prefix should fail"

case_root="$tmp_root/injected-026"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/026_accounts.sql" <<'EOF'
CREATE TABLE accounts (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new migration sorting before the baseline filename should fail"

case_root="$tmp_root/marker-variant"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable-but-not-really
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "portable marker variants should fail exact marker matching"

case_root="$tmp_root/portable-with-sqlite-syntax"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE users (id INTEGER PRIMARY KEY) STRICT;
EOF
expect_policy_fail "$case_root" "portable migration with SQLite-only syntax should fail"

case_root="$tmp_root/portable-with-insert-or-ignore"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
INSERT OR IGNORE INTO users (id) VALUES (1);
EOF
expect_policy_fail "$case_root" "portable migration with INSERT OR IGNORE should fail"

case_root="$tmp_root/portable-with-wrapped-insert-or-ignore"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
INSERT
OR
IGNORE INTO users (id) VALUES (1);
EOF
expect_policy_fail "$case_root" "portable migration with wrapped INSERT OR IGNORE should fail"

case_root="$tmp_root/portable-with-wrapped-virtual-table"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE
VIRTUAL
TABLE book_search USING fts5(title);
EOF
expect_policy_fail "$case_root" "portable migration with wrapped CREATE VIRTUAL TABLE should fail"

case_root="$tmp_root/portable-with-wrapped-without-rowid"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE users (id INTEGER PRIMARY KEY)
WITHOUT
ROWID;
EOF
expect_policy_fail "$case_root" "portable migration with wrapped WITHOUT ROWID should fail"

case_root="$tmp_root/portable-with-wrapped-collate-nocase"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE users (
  name TEXT COLLATE
  NOCASE
);
EOF
expect_policy_fail "$case_root" "portable migration with wrapped COLLATE NOCASE should fail"

case_root="$tmp_root/portable-with-replace-into"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
REPLACE INTO users (id) VALUES (1);
EOF
expect_policy_fail "$case_root" "portable migration with REPLACE INTO should fail"

case_root="$tmp_root/portable-with-last-insert-rowid"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
SELECT last_insert_rowid();
EOF
expect_policy_fail "$case_root" "portable migration with last_insert_rowid() should fail"

case_root="$tmp_root/portable-with-changes"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
SELECT changes();
EOF
expect_policy_fail "$case_root" "portable migration with changes() should fail"

case_root="$tmp_root/grep-error"
write_minimal_repo "$case_root"
ln -s "$case_root/internal/db/migrations/missing.sql" "$case_root/internal/db/migrations/027_broken.sql"
if run_policy "$case_root" >"$case_root/output.txt" 2>&1; then
    fail "grep errors should fail closed"
fi
if ! grep -Fq "grep error scanning portability marker" "$case_root/output.txt"; then
    fail "grep error failure should report the scan error"
fi

case_root="$tmp_root/sqlite-approved-blank-rationale"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres:
CREATE TABLE users (id INTEGER PRIMARY KEY) STRICT;
EOF
expect_policy_fail "$case_root" "SQLite-only migration with blank Postgres rationale should fail"

case_root="$tmp_root/sqlite-approved"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: deferred until the dual-dialect migration layout exists.
CREATE TABLE users (id INTEGER PRIMARY KEY) STRICT;
EOF
run_policy "$case_root" >/dev/null || fail "SQLite-only migration with ADR and Postgres rationale should pass"

run_policy "$REPO_ROOT" >/dev/null || fail "repository policy should pass"

echo "PASS: database portability policy checker self-test passed"
