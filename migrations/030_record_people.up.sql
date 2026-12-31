-- The person behind a record, beside the name it keeps (HDN-150).
--
-- Each id belongs to the name in the column it is called after: the person who
-- was signed in, or the one whose personal key an agent used. NULL is a record
-- from before, or one with nobody known behind it. A log entry keeps who wrote
-- it in its message or metadata, so its id is person_id.
--
-- They are ids of users, without a foreign key, as in audit_log: a record
-- outlives the person, and moves to an instance that does not know them. The
-- name is what is shown.
ALTER TABLE specs
    ADD COLUMN author_id UUID,
    ADD COLUMN approved_by_id UUID,
    ADD COLUMN deleted_by_id UUID;
ALTER TABLE tickets
    ADD COLUMN assigned_to_id UUID,
    ADD COLUMN closed_by_id UUID,
    ADD COLUMN deleted_by_id UUID;
ALTER TABLE project_memories
    ADD COLUMN author_id UUID;
ALTER TABLE suggestions
    ADD COLUMN author_id UUID;
ALTER TABLE decisions
    ADD COLUMN asked_by_id UUID,
    ADD COLUMN recorded_by_id UUID,
    ADD COLUMN decided_by_id UUID;
ALTER TABLE gates
    ADD COLUMN created_by_id UUID,
    ADD COLUMN submitted_by_id UUID,
    ADD COLUMN decided_by_id UUID;
ALTER TABLE gate_items
    ADD COLUMN created_by_id UUID,
    ADD COLUMN resolved_by_id UUID;
ALTER TABLE gate_acceptance_items
    ADD COLUMN created_by_id UUID;
ALTER TABLE gate_acceptance_marks
    ADD COLUMN marked_by_id UUID;
ALTER TABLE deploys
    ADD COLUMN started_by_id UUID;
ALTER TABLE execution_log
    ADD COLUMN person_id UUID;
ALTER TABLE lane_log
    ADD COLUMN person_id UUID;
