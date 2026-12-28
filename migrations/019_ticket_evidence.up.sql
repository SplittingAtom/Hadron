-- Evidence of more kinds than a pull request (HDN-116).
--
-- A list of items on the ticket, beside the summary, commit, pull request
-- and verification of a completion. Each is a text: a URL, or Markdown such
-- as a table of figures or a statement of what was checked.
ALTER TABLE tickets ADD COLUMN evidence JSONB NOT NULL DEFAULT '[]';
