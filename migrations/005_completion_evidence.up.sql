ALTER TABLE tickets ADD COLUMN completion_summary TEXT;
ALTER TABLE tickets ADD COLUMN commit_sha VARCHAR(64);
ALTER TABLE tickets ADD COLUMN verification TEXT;
