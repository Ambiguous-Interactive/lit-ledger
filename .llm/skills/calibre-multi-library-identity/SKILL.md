---
name: "calibre-multi-library-identity"
description: "Calibre multi-library identity rules: SHA-256 file_hash version identity (canonical lowercase hex, migration 013 triggers), book identity via validated ISBN/digest/source coordinates, registered-source binding, owner publication lock, representative digests, source asset/cover ownership, and SafeRelativeLibraryPath path safety. Use when touching file_hash, mappings, imports, or any code hashing Calibre files."
metadata:
  trigger: "file-hash, SHA-256, IsCanonicalSHA256Hex, ISBN identity, book identity, source binding, cover ownership, SafeRelativeLibraryPath, migration 013, digital_files"
  category: "feature"
---

# Skill: Calibre Multi-Library — Identity & Paths

Child of [calibre-multi-library](../calibre-multi-library/SKILL.md); the layered-identity
overview, do-not-regress checklist, and sibling topics live in the
parent.

## Identity Rules

Two layered identities. Do not collapse them.

1. **Version identity — SHA-256 of file bytes.**
   - Canonical form: lowercase 64 hex chars. No `0x` prefix. No uppercase.
   - Stored in `digital_files.file_hash` (`NULL` allowed). The partial unique
     index applies to unscoped legacy rows. Distinct source copies can share a digest.
   - On write, validate with `db.IsCanonicalSHA256Hex` or rely on the
     migration 013 BEFORE INSERT/UPDATE triggers (equivalent to CHECK;
     SQLite cannot add a CHECK to an existing column, see the migration
     header for why triggers were used). Never bypass both.
   - Two files with the same hash are the same exact bytes — therefore
     the same version.
2. **Book identity — validated ISBN, file digest, or source coordinates.**
   - Keep established mappings on repeat sync. For a new mapping, a validated
     ISBN or an unambiguous verified file digest can identify the catalog
     book within the owner library when known publication years are compatible.
     A first evidence match can fill missing author and tag links. An
     unreadable identifier lookup leaves file and source evidence available.
   - Bind each imported source to its book independently of work-key matching.
     Hash the registered root, source row ID, and source UUID. When the UUID
     is missing, include the observed title, credits, and publication date.
   - Retain trusted UUID bindings when removing a registration. Reconnecting
     a source restores its mapping and downloads while preserving catalog
     metadata and reader state. Digest keys group identical files across roots,
     and verified digests from completed observations can identify copies imported under older keys.
   - Keep the owner publication lock through the terminal sync-log write.
     New file reservations become cross-registration evidence only with a
     completed log. A retry must participate even when its source is mapped.
     Within a run, an existing mapping can supply a digest when its source
     UUID matches or its legacy source has a reservation for those bytes.
   - Keep the representative digest in version history. Store the digests
     eligible for matching in the per-observation format table, including
     the representative. A raw observation from an older release needs
     corroboration from an independently recorded source file. A retained
     UUID-less source key recovers its mapping. Check each restored
     download against independently stored bytes before using its new path.
3. **Never** store uppercase, `0x`-prefixed, or non-hex values in
   `file_hash`. Migration 013 enforces this; tests assert rejection.

## Source Asset Locations

- Scope format paths by Calibre mapping and format. Each resolved path carries
  the root that supplied it.
- Keep source identity and catalog cover ownership when a file becomes
  unavailable. Withdraw a source if its UUID changes. Normal sync requires a
  previously observed digest to bind a legacy mapping that lacks a UUID.
- An operator can recover a legacy cover with independent UUID evidence.
  Recovery selects a mapping because two libraries may share a relative
  path. Metadata-only writes leave the cover columns alone so they preserve
  a selection even when a sync moves the cover after the metadata was read.
- Publish a moved cover, format path and digest in the same transaction as
  any title change for that mapping.

## File Path Safety

- When constructing a filesystem path to hash or read, always pass
  Calibre's `path` column through `calibre.SafeRelativeLibraryPath`.
  It rejects:
  - Absolute paths (`/etc/passwd`)
  - `..` traversal
  - Symlink escape from the library root
- Never trust the raw `path` column. Calibre can produce entries that
  are valid for its own sandbox but unsafe for our process.

## Related Skills

- [calibre-multi-library](../calibre-multi-library/SKILL.md) — parent skill: overview and
  do-not-regress checklist.
- [library-data-model](../library-data-model/SKILL.md) — `digital_files` schema.
