DROP INDEX IF EXISTS idx_tickets_closed_at;
ALTER TABLE tickets DROP COLUMN IF EXISTS closed_by;
ALTER TABLE tickets DROP COLUMN IF EXISTS closed_at;

-- The older schema has no state for work that will not be done; such tickets
-- sat in the backlog, so that is where cancelled ones return. Postgres cannot
-- drop a value from an enum, so the type is rebuilt without it.
ALTER TABLE tickets DISABLE TRIGGER trg_tickets_updated_at;
UPDATE tickets SET status = 'backlog' WHERE status = 'cancelled';
ALTER TABLE tickets ENABLE TRIGGER trg_tickets_updated_at;

ALTER TYPE ticket_status RENAME TO ticket_status_with_cancelled;
CREATE TYPE ticket_status AS ENUM (
    'backlog', 'ready', 'assigned', 'in_progress',
    'in_review', 'done', 'blocked', 'changes_requested'
);
ALTER TABLE tickets ALTER COLUMN status DROP DEFAULT;
ALTER TABLE tickets ALTER COLUMN status TYPE ticket_status USING status::text::ticket_status;
ALTER TABLE tickets ALTER COLUMN status SET DEFAULT 'backlog';
DROP TYPE ticket_status_with_cancelled;
