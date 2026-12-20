-- 074_storage_assets_s3_provider_validate.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: nothing to do — 069_storage_assets_s3_provider.sql rebuilt the
-- table with the widened CHECK already enforced on every row.
-- Validates, in its own committed transaction, the provider CHECK that 073
-- added NOT VALID. The validation scan takes only a SHARE UPDATE EXCLUSIVE
-- lock, so reads and writes on an established install keep flowing, and the
-- scan runs against rows that only ever hold 'local' or 's3'.

ALTER TABLE storage_assets VALIDATE CONSTRAINT storage_assets_provider_check;
