-- An archived project is read-only and left out of lists (HDN-146). NULL: it
-- is not archived.
ALTER TABLE projects ADD COLUMN archived_at TIMESTAMPTZ;
