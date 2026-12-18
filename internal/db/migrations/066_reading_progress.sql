-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent migration uses BIGSERIAL-like identity ids and
-- DOUBLE PRECISION for the percentage column.

-- Session-authenticated reading progress (Phase 9 client-neutral progress
-- API): one row per (user_id, book_id) carrying the fraction through the
-- work, the published asset version the position was recorded against, and
-- the reporting device. Separate from koreader_positions, which keys on the
-- device protocol's asset alias; convergence is a later item.
CREATE TABLE reading_progress (
    id INTEGER PRIMARY KEY,
    book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    asset_id TEXT CHECK (asset_id IS NULL OR length(asset_id) = 36),
    locator TEXT CHECK (locator IS NULL OR length(locator) BETWEEN 1 AND 4096),
    percentage REAL NOT NULL CHECK (percentage >= 0 AND percentage <= 1),
    device TEXT NOT NULL DEFAULT 'unknown' CHECK (length(device) BETWEEN 1 AND 255),
    device_id TEXT NOT NULL DEFAULT 'unknown' CHECK (length(device_id) BETWEEN 1 AND 255),
    updated_at INTEGER NOT NULL,
    UNIQUE (user_id, book_id)
) STRICT;

CREATE INDEX idx_reading_progress_user ON reading_progress(user_id);
CREATE INDEX idx_reading_progress_book ON reading_progress(book_id);
