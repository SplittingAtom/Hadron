-- Log entry kinds (Hadron v0.2, A6).
--
-- kind says what sort of note a log entry is: 'info', 'warning', 'decision',
-- 'queue_drop' or 'flake'. It is separate from event_type, which says what
-- happened in the ticket's lifecycle (claimed, progress, completed, ...).
-- Every existing entry becomes 'info'; the column default does that, and it is
-- also what an export from an older schema gets on import.
ALTER TABLE execution_log
    ADD COLUMN kind VARCHAR(20) NOT NULL DEFAULT 'info',
    ADD CONSTRAINT execution_log_kind_check
        CHECK (kind IN ('info', 'warning', 'decision', 'queue_drop', 'flake'));

CREATE INDEX idx_exec_log_ticket_kind ON execution_log(ticket_id, kind, timestamp DESC);
