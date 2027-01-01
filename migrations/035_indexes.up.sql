-- Indexes that every change of a ticket writes and no query needs (HDN-173).
-- Lists by type and priority are within one project, whose index finds them
-- about as fast; nothing reads the other two: a search tests each ticket of
-- its project, and no query looks for log entries of one type.
DROP INDEX IF EXISTS idx_tickets_description_trgm;
DROP INDEX IF EXISTS idx_tickets_type;
DROP INDEX IF EXISTS idx_tickets_priority;
DROP INDEX IF EXISTS idx_exec_log_type;

-- The activity feed reads the newest entries and events of all projects, the
-- briefing the last event of a run, and deleting a run clears it from its events.
CREATE INDEX idx_exec_log_timestamp ON execution_log("timestamp" DESC);
CREATE INDEX idx_ticket_events_created_at ON ticket_events(created_at DESC);
CREATE INDEX idx_ticket_events_run ON ticket_events(run_id) WHERE run_id IS NOT NULL;
