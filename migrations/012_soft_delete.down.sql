-- Dropping the marker makes records that were soft-deleted live again. They
-- are kept, not removed: the schema before this migration had no way to say
-- that a row is deleted, and losing rows on a rollback would be worse than
-- showing them.
ALTER TABLE specs DROP COLUMN IF EXISTS deleted_by;
ALTER TABLE specs DROP COLUMN IF EXISTS deleted_at;

ALTER TABLE tickets DROP COLUMN IF EXISTS deleted_by;
ALTER TABLE tickets DROP COLUMN IF EXISTS deleted_at;
