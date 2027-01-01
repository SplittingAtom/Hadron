-- Coordinator's notes (HDN-168): a project's memories gain a number, a title, a
-- type, a status, a pin, a review date and a history. Whether a project uses
-- them is settings.coordinator_notes; the columns are kept either way, and a
-- project without the setting does not show them.
--
-- Deleting a memory marks it removed from here on, in every project, so that it
-- can be restored.
ALTER TABLE projects ADD COLUMN note_seq INTEGER NOT NULL DEFAULT 0;

-- The title of a note that was given none: the first line of its text.
CREATE FUNCTION note_title(body TEXT) RETURNS TEXT AS $$
    SELECT btrim(left(split_part(btrim(body, E' \t\r\n'), E'\n', 1), 120), E' \t\r')
$$ LANGUAGE sql IMMUTABLE;

-- version counts a note's changes. change, changed_by, changed_at and
-- as_coordinator say what made the version the row holds; for the first one the
-- name and the time are author and created_at, and the columns are NULL.
-- changed_by_id is a user's id without a foreign key: see migration 030.
ALTER TABLE project_memories
    ADD COLUMN number INTEGER,
    ADD COLUMN title TEXT,
    ADD COLUMN type VARCHAR(20) NOT NULL DEFAULT 'fact'
        CHECK (type IN ('fact', 'definition', 'convention', 'howto', 'warning', 'plan')),
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'unreviewed'
        CHECK (status IN ('unreviewed', 'accepted', 'removed')),
    ADD COLUMN pinned BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN review_on DATE,
    ADD COLUMN removal_reason VARCHAR(20)
        CHECK (removal_reason IN ('wrong', 'out_of_date', 'duplicate', 'other')),
    ADD COLUMN version INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN change VARCHAR(20) NOT NULL DEFAULT 'created',
    ADD COLUMN changed_by VARCHAR(255),
    ADD COLUMN changed_by_id UUID,
    ADD COLUMN changed_at TIMESTAMPTZ,
    ADD COLUMN as_coordinator BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT project_memories_pinned_accepted CHECK (NOT pinned OR status = 'accepted');

UPDATE project_memories m SET number = n.number, title = note_title(m.body)
  FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY created_at, id) AS number FROM project_memories) n
 WHERE n.id = m.id;

-- Numbering does not stamp a project as updated now.
ALTER TABLE projects DISABLE TRIGGER trg_projects_updated_at;
UPDATE projects p SET note_seq = (SELECT COUNT(*) FROM project_memories m WHERE m.project_id = p.id);
ALTER TABLE projects ENABLE TRIGGER trg_projects_updated_at;

ALTER TABLE project_memories ALTER COLUMN number SET NOT NULL;
ALTER TABLE project_memories ALTER COLUMN title SET NOT NULL;
ALTER TABLE project_memories ADD CONSTRAINT project_memories_project_number_key UNIQUE (project_id, number);

-- The database numbers and titles a new row, as it numbers a spec (migration
-- 018): during a rolling upgrade the version before this one names neither.
CREATE FUNCTION project_memories_set_note() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.number IS NULL THEN
        UPDATE projects SET note_seq = note_seq + 1 WHERE id = NEW.project_id RETURNING note_seq INTO NEW.number;
        -- No such project: leave the refusal to the foreign key.
        NEW.number := COALESCE(NEW.number, 0);
    END IF;
    NEW.title := COALESCE(NEW.title, note_title(NEW.body));
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_project_memories_set_note
    BEFORE INSERT ON project_memories FOR EACH ROW EXECUTE FUNCTION project_memories_set_note();

-- The versions of a note before the one in project_memories. They go with the
-- note when it is erased.
CREATE TABLE project_memory_versions (
    memory_id      UUID NOT NULL REFERENCES project_memories(id) ON DELETE CASCADE,
    version        INTEGER NOT NULL,
    change         VARCHAR(20) NOT NULL,
    title          TEXT NOT NULL,
    body           TEXT NOT NULL,
    type           VARCHAR(20) NOT NULL,
    status         VARCHAR(20) NOT NULL,
    pinned         BOOLEAN NOT NULL,
    review_on      DATE,
    removal_reason VARCHAR(20),
    changed_by     VARCHAR(255),
    changed_by_id  UUID,
    changed_at     TIMESTAMPTZ NOT NULL,
    as_coordinator BOOLEAN NOT NULL,
    PRIMARY KEY (memory_id, version)
);
