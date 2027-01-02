-- Drops every benchmark with its runs, results, baselines and changes. Nothing
-- older is touched.
DROP TABLE IF EXISTS benchmark_changes;
DROP TABLE IF EXISTS benchmark_baselines;
DROP TABLE IF EXISTS benchmark_results;
DROP TABLE IF EXISTS benchmark_runs;
DROP TABLE IF EXISTS benchmarks;
ALTER TABLE projects DROP COLUMN IF EXISTS benchmark_seq;
