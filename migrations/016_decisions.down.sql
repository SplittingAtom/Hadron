-- Drops the decisions table and the lane log's link to it. Decisions recorded
-- since are lost; the lane log keeps its entries, without the decision each
-- named, since that record is gone. Tickets, specs and lanes are untouched.
DROP INDEX IF EXISTS idx_lane_log_decision;
ALTER TABLE lane_log DROP CONSTRAINT IF EXISTS lane_log_decision_id_fkey;
UPDATE lane_log SET decision_id = NULL WHERE decision_id IS NOT NULL;
DROP TABLE IF EXISTS decisions;
