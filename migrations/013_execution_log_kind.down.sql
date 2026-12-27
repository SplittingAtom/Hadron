DROP INDEX IF EXISTS idx_exec_log_ticket_kind;
ALTER TABLE execution_log
    DROP CONSTRAINT IF EXISTS execution_log_kind_check,
    DROP COLUMN IF EXISTS kind;
