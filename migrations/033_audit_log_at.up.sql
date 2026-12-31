-- The audit log by date (HDN-153): for reading a span of days, and for removing
-- entries past their age.
CREATE INDEX idx_audit_log_at ON audit_log(at);
