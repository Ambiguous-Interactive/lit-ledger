-- 073_storage_assets_s3_provider.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: the equivalent CHECK widening is migrations/069_storage_assets_s3_provider.sql.
-- Same schema change as the SQLite rebuild: widen the storage_assets provider
-- CHECK so an S3 deployment can record the backend that holds a published
-- copy. The constraint was created unnamed in 058, so PostgreSQL's
-- auto-generated storage_assets_provider_check name is the stable target.
-- The widening is NOT VALID + VALIDATE: the validation scan takes only a
-- SHARE UPDATE EXCLUSIVE lock (writes keep flowing on an established
-- install), and the widening cannot reject any row the old constraint
-- accepted. The provider-filtered partial indexes keep their 'local'
-- predicates until cover indexing follows the asset store onto the provider
-- boundary.

ALTER TABLE storage_assets DROP CONSTRAINT IF EXISTS storage_assets_provider_check;
ALTER TABLE storage_assets ADD CONSTRAINT storage_assets_provider_check
    CHECK (provider IN ('local', 's3')) NOT VALID;
ALTER TABLE storage_assets VALIDATE CONSTRAINT storage_assets_provider_check;
