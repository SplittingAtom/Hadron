-- Drops the flags and every decision about a benchmark, which an older schema
-- has no place for. Tickets that were filed from a flag stay.
--
-- A question about a ticket, spec or lane that such a decision had replaced is
-- what counts again, or is replaced by what had replaced that decision. Its key
-- may have gone to another since: then it stays history.
CREATE TEMP TABLE replaced_by_benchmark AS
WITH RECURSIVE chain AS (
    SELECT o.id AS old, n.id AS next, true AS goes
      FROM decisions o JOIN decisions n ON n.supersedes_id = o.id
     WHERE o.benchmark_id IS NULL AND n.benchmark_id IS NOT NULL
    UNION ALL
    SELECT c.old, n.id, n.benchmark_id IS NOT NULL
      FROM chain c JOIN decisions n ON n.supersedes_id = c.next
     WHERE c.goes
)
SELECT old, max(next::text) FILTER (WHERE NOT goes)::uuid AS next FROM chain GROUP BY old;
DELETE FROM decisions WHERE benchmark_id IS NOT NULL;
UPDATE decisions d SET supersedes_id = r.old FROM replaced_by_benchmark r WHERE d.id = r.next;
UPDATE decisions d SET superseded_at = NULL FROM replaced_by_benchmark r
 WHERE d.id = r.old AND r.next IS NULL
   AND NOT EXISTS (SELECT 1 FROM replaced_by_benchmark r2 JOIN decisions o ON o.id = r2.old
                    WHERE r2.next IS NULL AND o.project_id = d.project_id AND lower(o.key) = lower(d.key)
                      AND (o.created_at, o.id) > (d.created_at, d.id))
   AND NOT EXISTS (SELECT 1 FROM decisions o WHERE o.project_id = d.project_id AND lower(o.key) = lower(d.key) AND o.superseded_at IS NULL);
DROP TABLE replaced_by_benchmark;
ALTER TABLE decisions
    DROP CONSTRAINT decisions_benchmark,
    DROP CONSTRAINT decisions_one_target,
    DROP COLUMN benchmark_proposal,
    DROP COLUMN benchmark_flag_id,
    DROP COLUMN benchmark_environment,
    DROP COLUMN benchmark_id,
    ADD CONSTRAINT decisions_one_target CHECK (num_nonnulls(ticket_id, spec_id, lane_id) = 1);
DROP TABLE IF EXISTS benchmark_flags;
ALTER TABLE gates
    DROP COLUMN approved_without_results,
    DROP COLUMN version;
