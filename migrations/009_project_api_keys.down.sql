-- Restore the single inline key on projects, backfilling from each project's
-- oldest key, then drop the multi-key table.
ALTER TABLE projects ADD COLUMN key_prefix VARCHAR(30);
ALTER TABLE projects ADD COLUMN key_hash VARCHAR(255);

UPDATE projects p SET key_prefix = k.key_prefix, key_hash = k.key_hash
FROM (
    SELECT DISTINCT ON (project_id) project_id, key_prefix, key_hash
    FROM project_api_keys
    ORDER BY project_id, created_at ASC
) k
WHERE p.id = k.project_id;

ALTER TABLE projects ALTER COLUMN key_prefix SET NOT NULL;
ALTER TABLE projects ALTER COLUMN key_hash SET NOT NULL;
ALTER TABLE projects ADD CONSTRAINT projects_key_prefix_key UNIQUE (key_prefix);

DROP TABLE project_api_keys;
