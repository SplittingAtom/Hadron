DROP INDEX IF EXISTS idx_ticket_events_run;
DROP INDEX IF EXISTS idx_ticket_events_created_at;
DROP INDEX IF EXISTS idx_exec_log_timestamp;

CREATE INDEX idx_exec_log_type ON execution_log(event_type);
CREATE INDEX idx_tickets_priority ON tickets(priority);
CREATE INDEX idx_tickets_type ON tickets(ticket_type);
CREATE INDEX idx_tickets_description_trgm ON tickets USING GIN (description gin_trgm_ops);
