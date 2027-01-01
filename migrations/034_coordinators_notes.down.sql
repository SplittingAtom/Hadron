-- Keeps the text, author and date of every note, and drops the rest: titles,
-- types, statuses, pins, review dates, numbers and the history. A removed note
-- is an ordinary memory again. Erase one that must not come back first.
DROP TABLE project_memory_versions;
DROP TRIGGER trg_project_memories_set_note ON project_memories;
DROP FUNCTION project_memories_set_note();
ALTER TABLE project_memories
    DROP COLUMN number,
    DROP COLUMN title,
    DROP COLUMN type,
    DROP COLUMN status,
    DROP COLUMN pinned,
    DROP COLUMN review_on,
    DROP COLUMN removal_reason,
    DROP COLUMN version,
    DROP COLUMN change,
    DROP COLUMN changed_by,
    DROP COLUMN changed_by_id,
    DROP COLUMN changed_at,
    DROP COLUMN as_coordinator;
DROP FUNCTION note_title(TEXT);
ALTER TABLE projects DROP COLUMN note_seq;
