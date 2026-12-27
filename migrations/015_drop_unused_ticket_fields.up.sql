-- review_status, tests_passed and git_issue_url were created with the tickets
-- table and never written by the API: every row holds the column default
-- ('pending', NULL, NULL). Review verdicts are carried by the review event.
--
-- Whatever these columns hold is lost here. Before applying this to a
-- database that anything other than Hadron has written to, check that they
-- are unused:
--   SELECT count(*) FROM tickets
--    WHERE git_issue_url IS NOT NULL OR tests_passed IS NOT NULL
--       OR review_status IS DISTINCT FROM 'pending';
ALTER TABLE tickets DROP COLUMN IF EXISTS git_issue_url;
ALTER TABLE tickets DROP COLUMN IF EXISTS tests_passed;
ALTER TABLE tickets DROP COLUMN IF EXISTS review_status;

DROP TYPE IF EXISTS review_status;
