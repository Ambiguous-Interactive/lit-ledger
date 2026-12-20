-- 073_storage_assets_s3_provider.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: the equivalent CHECK widening is migrations/069_storage_assets_s3_provider.sql.
-- Same schema change as the SQLite rebuild: widen the storage_assets provider
-- CHECK so an S3 deployment can record the backend that holds a published
-- copy. The constraint was created unnamed in 058, so PostgreSQL's
-- auto-generated storage_assets_provider_check name is the stable target.
-- The widening lands NOT VALID here and 074_storage_assets_s3_provider_validate.sql
-- validates it in its own committed transaction: this whole file runs in one
-- transaction, so a VALIDATE here would scan under the ACCESS EXCLUSIVE lock
-- this file's own ALTER TABLE statements took, blocking asset reads and
-- writes for the scan's duration. The widening cannot reject any row the old
-- constraint accepted, and old binaries only ever write 'local', which the
-- widened CHECK accepts whether or not it has been validated yet.

ALTER TABLE storage_assets DROP CONSTRAINT IF EXISTS storage_assets_provider_check;
ALTER TABLE storage_assets ADD CONSTRAINT storage_assets_provider_check
    CHECK (provider IN ('local', 's3')) NOT VALID;
