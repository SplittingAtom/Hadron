-- Short references for specs and agent runs (HDN-114).
--
-- Both were addressed by UUID only. Each now has a number, counted per
-- project like a ticket's and a lane's, and a display id built from it when
-- it is read: <project code>-S<number> for a spec, <project code>-R<number>
-- for a run. Existing ones are numbered in the order they were created.
ALTER TABLE projects ADD COLUMN spec_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN run_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE specs ADD COLUMN number INTEGER;
ALTER TABLE agent_runs ADD COLUMN number INTEGER;

-- The triggers are switched off so that numbering does not stamp every row
-- as updated now.
ALTER TABLE specs DISABLE TRIGGER trg_specs_updated_at;
ALTER TABLE agent_runs DISABLE TRIGGER trg_agent_runs_updated_at;
ALTER TABLE projects DISABLE TRIGGER trg_projects_updated_at;

UPDATE specs s SET number = n.number
  FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY created_at, id) AS number FROM specs) n
 WHERE n.id = s.id;
UPDATE agent_runs r SET number = n.number
  FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY created_at, id) AS number FROM agent_runs) n
 WHERE n.id = r.id;
UPDATE projects p
   SET spec_seq = (SELECT COUNT(*) FROM specs s WHERE s.project_id = p.id),
       run_seq = (SELECT COUNT(*) FROM agent_runs r WHERE r.project_id = p.id);

ALTER TABLE specs ENABLE TRIGGER trg_specs_updated_at;
ALTER TABLE agent_runs ENABLE TRIGGER trg_agent_runs_updated_at;
ALTER TABLE projects ENABLE TRIGGER trg_projects_updated_at;

ALTER TABLE specs ALTER COLUMN number SET NOT NULL;
ALTER TABLE agent_runs ALTER COLUMN number SET NOT NULL;
ALTER TABLE specs ADD CONSTRAINT specs_project_number_key UNIQUE (project_id, number);
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_project_number_key UNIQUE (project_id, number);

-- A row inserted without a number takes the project's next one. The database
-- does it, not the caller, because during a rolling upgrade the API pods of
-- the version before this one go on inserting rows that name no number. The
-- update of the counter locks the project's row, so two inserts at once get
-- different numbers, and one that fails gives its number back.
CREATE FUNCTION specs_set_number() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.number IS NULL THEN
        UPDATE projects SET spec_seq = spec_seq + 1 WHERE id = NEW.project_id RETURNING spec_seq INTO NEW.number;
        -- No such project: leave the refusal to the foreign key.
        NEW.number := COALESCE(NEW.number, 0);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_specs_set_number
    BEFORE INSERT ON specs FOR EACH ROW EXECUTE FUNCTION specs_set_number();

CREATE FUNCTION agent_runs_set_number() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.number IS NULL THEN
        UPDATE projects SET run_seq = run_seq + 1 WHERE id = NEW.project_id RETURNING run_seq INTO NEW.number;
        -- No such project: leave the refusal to the foreign key.
        NEW.number := COALESCE(NEW.number, 0);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_agent_runs_set_number
    BEFORE INSERT ON agent_runs FOR EACH ROW EXECUTE FUNCTION agent_runs_set_number();
