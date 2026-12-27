-- The totals stay; only the record of what was measured and what was
-- estimated is dropped.
ALTER TABLE tickets DISABLE TRIGGER trg_tickets_updated_at;
UPDATE tickets
   SET cost = cost - 'measured' - 'estimated'
 WHERE jsonb_typeof(cost) = 'object';
ALTER TABLE tickets ENABLE TRIGGER trg_tickets_updated_at;
