DROP TABLE IF EXISTS gate_acceptance_marks;
DROP TABLE IF EXISTS gate_acceptance_items;
ALTER TABLE gates DROP COLUMN IF EXISTS submission;
