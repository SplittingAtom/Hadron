DROP INDEX IF EXISTS idx_lane_log_decision;
ALTER TABLE lane_log DROP CONSTRAINT IF EXISTS lane_log_decision_id_fkey;
DROP TABLE IF EXISTS decisions;
