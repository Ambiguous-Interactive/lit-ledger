# Session 022 — Permanent Safeguards & Test Fixes

**Date**: 2026-04-07
**Scope**: Permanent Safeguards (PLAN.md), test fixes, PLAN.md cleanup

---

## Summary

Addressed the highest-priority remaining actionable items from the PLAN.md: broken tests from the Phase 13 Tier 3 migration addition, two missing LLM skill files from the Permanent Safeguards section, and a stale build order entry.

---

## Changes Made

### 1. Fix Migration Test Count (`internal/db/migrate_test.go`)

Migration `011_device_registrations.sql` was added in Phase 13 Tier 3 (session 021) but the migration test was not updated. Two tests (`TestRunMigrationsAppliesAllFiles`, `TestRunMigrationsRecordsMigrations`) hardcoded an expected count of 10.

- Updated expected count from 10 to 11
- Added `"011_device_registrations.sql"` to the `expectedMigrations` slice
- Updated comment from "ten" to "eleven"
- All tests pass with `go test -tags fts5 ./internal/db/...`

### 2. Create `library-data-model.md` Skill (`.llm/skills/library-data-model.md`)

New 208-line skill file documenting the library domain model. Covers:

- All 40 tables across 11 migrations with key columns and relationships
- STRICT table conventions, integer PKs, Unix millisecond timestamps
- ISBN-optional design (identifiers table with typed external IDs)
- Book -> Edition -> BookInstance/DigitalFile hierarchy
- Join table patterns (book_authors with role, book_series with position)
- FTS5 full-text search setup with content-sync triggers
- Lending model (contacts, loans with type constraints)
- Repository patterns (Reader/Writer pools, window-function pagination, sentinel errors)

### 3. Create `calibre-integration.md` Skill (`.llm/skills/calibre-integration.md`)

New 197-line skill file documenting Calibre integration patterns. Covers:

- Read-via-SQLite / write-via-CLI architecture split
- Reader DSN (read-only mode, 4-connection pool, multi-format timestamp parsing)
- Writer field whitelist validation and CLI safety checks
- Mapper conventions (timestamps, cover paths, identifier type mapping)
- Sync model (3 tables, mutex-guarded concurrent sync prevention, skip-on-error)
- Filesystem watcher with fsnotify and debouncing
- 7 API routes with handler → service → repository flow
- Common pitfalls and safety considerations

### 4. Update PLAN.md Build Order

Struck through Phase 7 in the build order list (line 1200) to match all other completed phases. Changed from plain text to `~~**Phase 7** (description)~~ COMPLETE` format.

### 5. Regenerate Skills Index

Regenerated `.llm/skills-index.md` — now includes both new skills in the Feature Skills table (33 total skills).

---

## Verification

- `go test -tags fts5 -count=1 ./...` — All tests pass (0 failures)
- `pwsh -NoProfile -File scripts/lint-skill-sizes.ps1` — All files within size limits
- `pwsh -NoProfile -File scripts/lint-llm-instructions.ps1` — Validation passed
- `pwsh -NoProfile -File scripts/generate-skills-index.ps1` — Index regenerated, 33 skills

---

## Adversarial Review

3 review rounds total:

1. **Round 1**: 1 actionable finding (missing `paperback` in edition format list), 14 informational
2. **Round 2 (recheck)**: Fix verified, 0 actionable findings
3. **Round 3 (validation)**: Fresh-eyes pass, 6 spot-checks all confirmed accurate, 0 actionable findings

**Consensus**: 2 consecutive clean adversarial rechecks with 0 actionable findings.

---

## Files Changed

| File | Change | Lines |
|---|---|---|
| `internal/db/migrate_test.go` | MODIFIED | Updated migration count 10→11, added 011 to list |
| `.llm/skills/library-data-model.md` | NEW | 208 lines — library domain model skill |
| `.llm/skills/calibre-integration.md` | NEW | 197 lines — Calibre integration skill |
| `.llm/skills-index.md` | REGENERATED | Added 2 new skills (33 total) |
| `PLAN.md` | MODIFIED | Struck through Phase 7 in build order |

---

## Remaining Actionable Items in PLAN.md

### Permanent Safeguards (still pending)

- Schema tests (Go tests verifying migration output matches expected table structure)
- API contract tests (from OpenAPI spec)
- Import round-trip tests (export, reimport, verify equality)
- CI enforcement of the above

### Deferred Items

- Phase 13 Tier 4: Companion React Native app (separate repo, pending architecture decision)
- Phase 14: LibraryThing API client (requires API access investigation)
