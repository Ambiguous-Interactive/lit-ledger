---
name: "library-data-model-migrations"
description: "Reference for every table added by library migrations 002-011: seeded categories, backup history, Calibre integration tables, LLM embeddings and recommendations, ebook sync configs/events, mega backup, notifications, ratings/reviews/reading status, personal recommendations, recommendation cache, and push/device registrations. Use when touching any post-001 table or writing migrations that extend them."
metadata:
  trigger: "migration 002, seed categories, backup_history, calibre_libraries, calibre_sync_log, calibre_book_mappings, book_embeddings, recommendations, ebook_sync, mega_backup, notifications, user_ratings, user_reviews, reading_status, personal_recommendations, recommendation_cache, push_subscriptions, device_registrations"
  category: "feature"
---

# Skill: Library Data Model — Migrations 002-011

Child of [library-data-model](../library-data-model/SKILL.md); the schema conventions and
the 001 core tables live in the parent and in
[library-data-model-core-tables](../library-data-model-core-tables/SKILL.md).

## Additional Tables (Migrations 002-011)

### 002: Seed Categories

Eight system-seeded top-level categories: Book, Comic, Graphic Novel, Zine, Manga, Art Book, Magazine, Audiobook. Users add sub-categories via `parent_id`.

### 003: Backup History

`backup_history` tracks DB backup operations (filename, size, status, timing).

### 004: Calibre Integration

| Table                   | Purpose                                      |
| ----------------------- | -------------------------------------------- |
| `calibre_libraries`     | Configured Calibre library paths             |
| `calibre_sync_log`      | Per-sync run stats (added/updated/skipped)   |
| `calibre_book_mappings` | Maps calibre_book_id <-> book_id per library |

### 005: LLM Embeddings

| Table             | Purpose                                                     |
| ----------------- | ----------------------------------------------------------- |
| `book_embeddings` | Vector embeddings stored as BLOB, keyed by (book_id, model) |
| `recommendations` | LLM-generated book recommendations with confidence scores   |

### 006: Ebook Sync

| Table                | Purpose                                               |
| -------------------- | ----------------------------------------------------- |
| `ebook_sync_configs` | Folder-watch or webhook ingestion configs             |
| `ebook_sync_events`  | Individual file ingestion events with status tracking |

### 007: Mega Library Backup

| Table                  | Purpose                                        |
| ---------------------- | ---------------------------------------------- |
| `mega_backup_history`  | Full library backup runs with file/byte counts |
| `mega_backup_manifest` | Per-file manifest entries with SHA-256 hashes  |

### 008-011: Notifications and Push

| Table                      | Purpose                                            |
| -------------------------- | -------------------------------------------------- |
| `notifications`            | In-app notifications (type, category, read status) |
| `user_ratings`             | 1-5 star ratings per book (UNIQUE book_id)         |
| `user_reviews`             | Written reviews with spoiler flag                  |
| `reading_status`           | want_to_read / reading / read / abandoned          |
| `personal_recommendations` | User-to-contact book recommendations               |
| `recommendation_cache`     | Cached external recommendation results             |
| `push_subscriptions`       | Web Push (VAPID) browser subscriptions             |
| `device_registrations`     | Mobile push via AWS SNS (android/ios)              |

## Related Skills

- [library-data-model](../library-data-model/SKILL.md) — parent skill: conventions and
  repository patterns.
- [library-data-model-core-tables](../library-data-model-core-tables/SKILL.md) —
  the 001 schema and the FTS5 setup.
- [go-sqlite-operations](../go-sqlite-operations/SKILL.md) — schema,
  types, indexing, backups.
