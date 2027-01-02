-- Drops the flags and every decision about a benchmark, which an older schema
-- has no place for. Tickets that were filed from a flag stay.
DELETE FROM decisions WHERE benchmark_id IS NOT NULL;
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
