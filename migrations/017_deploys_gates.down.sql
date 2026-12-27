-- Drops what 017 created and nothing else. Deploys, gates and gate items
-- recorded since are lost. Lanes stay, without the gate each required, since
-- that gate is gone: the column goes back to holding no reference, as 015
-- left it. Waves, tickets and the lane log are untouched.
DROP TRIGGER IF EXISTS trg_lanes_check_requires_gate ON lanes;
DROP FUNCTION IF EXISTS lanes_check_requires_gate();
DROP INDEX IF EXISTS idx_lanes_requires_gate;
ALTER TABLE lanes DROP CONSTRAINT IF EXISTS lanes_requires_gate_id_fkey;
UPDATE lanes SET requires_gate_id = NULL WHERE requires_gate_id IS NOT NULL;

DROP TABLE IF EXISTS deploys;
DROP TABLE IF EXISTS gate_items;
DROP TABLE IF EXISTS gates;
