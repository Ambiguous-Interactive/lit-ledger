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
    mkdir -p "$root/docs/adr" "$root/internal/db/migrations" "$root/.llm/skills/platform-invariants"
    cat > "$root/docs/adr/0003-database-portability-strategy.md" <<'EOF'
# 0003 - Database portability strategy

Baseline migration boundary: 026_book_cover_generation.sql.

Markers:

```sql
-- lit-ledger:db-portability portable
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- lit-ledger:db-portability postgres-only-approved ADR-0003
```
EOF
    cat > "$root/.llm/skills/platform-invariants/SKILL.md" <<'EOF'
---
name: "platform-invariants"
description: "Cross-cutting security, privacy, operations, design, and positioning rules for the platform"
metadata:
  trigger: "invariant, authorization, privacy, operations, positioning, cross-cutting, must-not"
  category: "core"
---

## Database Portability

The database portability strategy is
[ADR 0003](../../../docs/adr/0003-database-portability-strategy.md): every
migration after the baseline declares a `lit-ledger:db-portability` marker.
EOF
    cat > "$root/internal/db/migrations/026_book_cover_generation.sql" <<'EOF'
ALTER TABLE books ADD COLUMN cover_generated_at INTEGER;
EOF
}

run_policy() {
    local root="$1"
    DB_PORTABILITY_REPO_ROOT="$root" bash "$CHECK_SCRIPT"
}

expect_policy_pass() {
    local root="$1"
    local description="$2"
    local output rc
    output="$(run_policy "$root" 2>&1)" && rc=0 || rc=$?
    if (( rc != 0 )); then
        printf 'Policy checker output for failed pass case (%s):\n%s\n' "$description" "$output" >&2
        fail "$description"
    fi
}

expect_policy_fail() {
    local root="$1"
    local description="$2"
    local output rc
    output="$(run_policy "$root" 2>&1)" && rc=0 || rc=$?
    if (( rc == 0 )); then
        printf 'Policy checker output for unexpectedly passing fail case (%s):\n%s\n' "$description" "$output" >&2
        fail "$description"
    fi
}

case_root="$tmp_root/pass"
write_minimal_repo "$case_root"
expect_policy_pass "$case_root" "baseline-only fixture should pass"

case_root="$tmp_root/unmarked"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new unmarked migration should fail"

case_root="$tmp_root/unmarked-postgres-substream"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
CREATE TABLE users (id BIGSERIAL PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new unmarked Postgres substream migration should fail"

case_root="$tmp_root/postgres-substream-baseline-spoof"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/026_book_cover_generation.sql" <<'EOF'
CREATE TABLE users (id BIGSERIAL PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "Postgres substream migration with baseline filename should fail"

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

case_root="$tmp_root/marked-injected-025"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/025_identity.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE identities (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "marked migration with pre-baseline prefix should fail"

case_root="$tmp_root/injected-026"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/026_accounts.sql" <<'EOF'
CREATE TABLE accounts (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "new migration sorting before the baseline filename should fail"

case_root="$tmp_root/marked-injected-026"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/026_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE accounts (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "marked migration with baseline prefix but different filename should fail"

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

case_root="$tmp_root/portable-with-bigserial"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE users (id BIGSERIAL PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "portable migration with BIGSERIAL should fail"

case_root="$tmp_root/portable-with-concurrent-index"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE INDEX CONCURRENTLY idx_users_name ON users (name);
EOF
expect_policy_fail "$case_root" "portable migration with CREATE INDEX CONCURRENTLY should fail"

case_root="$tmp_root/portable-with-postgres-cast"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
UPDATE users SET name = id::text;
EOF
expect_policy_fail "$case_root" "portable migration with Postgres cast syntax should fail"

case_root="$tmp_root/portable-with-now"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
UPDATE users SET updated_at = now();
EOF
expect_policy_fail "$case_root" "portable migration with now() should fail"

case_root="$tmp_root/invalid-transaction-directive"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
-- lit-ledger:migration-transaction maybe
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "unknown migration transaction directive should fail"

case_root="$tmp_root/malformed-transaction-directive"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
-- lit-ledger:migration-transaction
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "missing migration transaction mode should fail"

case_root="$tmp_root/duplicate-transaction-directive"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
-- lit-ledger:migration-transaction none
-- lit-ledger:migration-transaction none
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "duplicate migration transaction directives should fail"

case_root="$tmp_root/transaction-directive-outside-postgres"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
-- lit-ledger:migration-transaction none
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "migration transaction directive outside Postgres stream should fail"

case_root="$tmp_root/transaction-directive-after-sql"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: no equivalent; use a normal CREATE INDEX in the SQLite stream if needed.
CREATE INDEX CONCURRENTLY idx_users_name ON users (name);
-- lit-ledger:migration-transaction none
EOF
expect_policy_fail "$case_root" "migration transaction directive after SQL should fail"

case_root="$tmp_root/transaction-directive-extra-comment-space"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: no equivalent; use a normal CREATE INDEX in the SQLite stream if needed.
--  lit-ledger:migration-transaction none
CREATE INDEX CONCURRENTLY idx_users_name ON users (name);
EOF
expect_policy_fail "$case_root" "migration transaction directive with extra comment whitespace should fail"

case_root="$tmp_root/transaction-directive-tab-whitespace"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
printf '%s\n%s\n%s\n%s\n' \
    '-- lit-ledger:db-portability postgres-only-approved ADR-0003' \
    '-- SQLite: no equivalent; use a normal CREATE INDEX in the SQLite stream if needed.' \
    $'-- lit-ledger:migration-transaction\tnone' \
    'CREATE INDEX CONCURRENTLY idx_users_name ON users (name);' \
    > "$case_root/internal/db/migrations/postgres/027_accounts.sql"
expect_policy_fail "$case_root" "migration transaction directive with tab whitespace should fail"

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
expect_policy_pass "$case_root" "SQLite-only migration with ADR and Postgres rationale should pass"

case_root="$tmp_root/sqlite-approved-in-postgres-substream"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: not a valid marker in the Postgres stream.
CREATE TABLE users (id INTEGER PRIMARY KEY) STRICT;
EOF
expect_policy_fail "$case_root" "SQLite-only approval in Postgres substream should fail"

case_root="$tmp_root/marked-postgres-substream"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability portable
CREATE TABLE users (id INTEGER PRIMARY KEY);
EOF
expect_policy_pass "$case_root" "marked Postgres substream migration should pass"

case_root="$tmp_root/postgres-only-outside-postgres-substream"
write_minimal_repo "$case_root"
cat > "$case_root/internal/db/migrations/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: not available outside the Postgres stream.
CREATE TABLE users (id BIGSERIAL PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "Postgres-only approval outside Postgres stream should fail"

case_root="$tmp_root/postgres-only-blank-rationale"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite:
CREATE TABLE users (id BIGSERIAL PRIMARY KEY);
EOF
expect_policy_fail "$case_root" "Postgres-only approval with blank SQLite rationale should fail"

case_root="$tmp_root/postgres-only-with-transaction-directive"
write_minimal_repo "$case_root"
mkdir -p "$case_root/internal/db/migrations/postgres"
cat > "$case_root/internal/db/migrations/postgres/027_accounts.sql" <<'EOF'
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: no equivalent; use a normal CREATE INDEX in the SQLite stream if needed.
-- lit-ledger:migration-transaction none
CREATE INDEX CONCURRENTLY idx_users_name ON users (name);
EOF
expect_policy_pass "$case_root" "Postgres-only migration with transaction directive should pass"

case_root="$tmp_root/missing-invariants-file"
write_minimal_repo "$case_root"
rm -f "$case_root/.llm/skills/platform-invariants/SKILL.md"
expect_policy_fail "$case_root" "missing platform-invariants SKILL.md should fail"

case_root="$tmp_root/invariants-without-adr-pointer"
write_minimal_repo "$case_root"
cat > "$case_root/.llm/skills/platform-invariants/SKILL.md" <<'EOF'
---
name: "platform-invariants"
description: "Cross-cutting security, privacy, operations, design, and positioning rules for the platform"
metadata:
  trigger: "invariant, authorization, privacy, operations, positioning, cross-cutting, must-not"
  category: "core"
---

Migrations declare a `lit-ledger:db-portability` marker.
EOF
expect_policy_fail "$case_root" "invariants without the ADR 0003 pointer should fail"

case_root="$tmp_root/invariants-without-marker-rule"
write_minimal_repo "$case_root"
cat > "$case_root/.llm/skills/platform-invariants/SKILL.md" <<'EOF'
---
name: "platform-invariants"
description: "Cross-cutting security, privacy, operations, design, and positioning rules for the platform"
metadata:
  trigger: "invariant, authorization, privacy, operations, positioning, cross-cutting, must-not"
  category: "core"
---

See [ADR 0003](../../../docs/adr/0003-database-portability-strategy.md).
EOF
expect_policy_fail "$case_root" "invariants without the marker rule should fail"

expect_policy_pass "$REPO_ROOT" "repository policy should pass"

echo "PASS: database portability policy checker self-test passed"
