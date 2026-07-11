DROP INDEX IF EXISTS idx_tickets_idempotency_key;

ALTER TABLE tickets DROP COLUMN IF EXISTS idempotency_key;
