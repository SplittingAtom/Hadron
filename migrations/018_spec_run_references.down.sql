-- Drops the numbers and nothing else: specs and runs stay, addressed by UUID.
DROP TRIGGER IF EXISTS trg_agent_runs_set_number ON agent_runs;
DROP FUNCTION IF EXISTS agent_runs_set_number();
DROP TRIGGER IF EXISTS trg_specs_set_number ON specs;
DROP FUNCTION IF EXISTS specs_set_number();
ALTER TABLE agent_runs DROP COLUMN IF EXISTS number;
ALTER TABLE specs DROP COLUMN IF EXISTS number;
ALTER TABLE projects DROP COLUMN IF EXISTS run_seq;
ALTER TABLE projects DROP COLUMN IF EXISTS spec_seq;
