-- Ticket lifecycle (F4, R12): a `cancelled` status for work that will not be
-- done, and a record of when and by whom a ticket was closed.
ALTER TYPE ticket_status ADD VALUE IF NOT EXISTS 'cancelled';

ALTER TABLE tickets ADD COLUMN closed_at TIMESTAMPTZ;
ALTER TABLE tickets ADD COLUMN closed_by VARCHAR(255);

-- Tickets that are already done were closed at some point, but nothing
-- recorded when. updated_at is the closest value there is: the move to done is
-- normally the last change to a ticket. completed_at is not it: that is when
-- the agent handed the work over for review, which can be weeks earlier.
-- Nobody recorded who closed them, so closed_by stays empty.
--
-- The trigger is switched off for the backfill so that it does not stamp every
-- done ticket as updated now.
ALTER TABLE tickets DISABLE TRIGGER trg_tickets_updated_at;
UPDATE tickets
   SET closed_at = COALESCE(updated_at, completed_at, created_at)
 WHERE status = 'done' AND closed_at IS NULL;
ALTER TABLE tickets ENABLE TRIGGER trg_tickets_updated_at;

CREATE INDEX idx_tickets_closed_at ON tickets(project_id, closed_at) WHERE closed_at IS NOT NULL;
