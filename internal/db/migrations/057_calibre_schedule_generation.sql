-- lit-ledger:db-portability portable
-- Existing schedules share the legacy marker. The scheduler compares it with
-- the row ID. Repository inserts assign a new generation on every creation.
ALTER TABLE calibre_schedules ADD COLUMN generation TEXT NOT NULL DEFAULT 'legacy';
