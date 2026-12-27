-- Restore the single inline key on projects, then drop the multi-key table.
--
-- The schema this returns to keeps exactly one key on every project
-- (key_prefix and key_hash are NOT NULL). Two kinds of project do not fit it:
--
--   * A project with no key (one created in the web UI and never given a key,
--     or one whose keys were all deleted). It cannot be stored without
--     inventing a credential, which this file will not do: it refuses, before
--     it changes anything, and names the projects. Create a key for each or
--     delete them, then run it again. `hadron migrate down` makes the same
--     check before it reverses anything at all.
--   * A project with several keys. It keeps its oldest (by created_at, then
--     id). The others are dropped with the table and stop working; migrating
--     up again does not bring them back.
DO $$
DECLARE
    keyless_count INTEGER;
    keyless_slugs TEXT;
BEGIN
    SELECT count(*), string_agg(slug, ', ' ORDER BY slug)
      INTO keyless_count, keyless_slugs
      FROM projects p
     WHERE NOT EXISTS (SELECT 1 FROM project_api_keys k WHERE k.project_id = p.id);
    IF keyless_count > 0 THEN
        RAISE EXCEPTION 'cannot reverse 009_project_api_keys: % project(s) have no API key (%). The schema before this migration keeps exactly one key on every project, and none will be invented. Migrate up again, create a key for each of them or delete them, and then reverse.',
            keyless_count, keyless_slugs;
    END IF;
END $$;

ALTER TABLE projects ADD COLUMN key_prefix VARCHAR(30);
ALTER TABLE projects ADD COLUMN key_hash VARCHAR(255);

UPDATE projects p SET key_prefix = k.key_prefix, key_hash = k.key_hash
FROM (
    SELECT DISTINCT ON (project_id) project_id, key_prefix, key_hash
    FROM project_api_keys
    ORDER BY project_id, created_at ASC, id ASC
) k
WHERE p.id = k.project_id;

ALTER TABLE projects ALTER COLUMN key_prefix SET NOT NULL;
ALTER TABLE projects ALTER COLUMN key_hash SET NOT NULL;
ALTER TABLE projects ADD CONSTRAINT projects_key_prefix_key UNIQUE (key_prefix);

DROP TABLE project_api_keys;
