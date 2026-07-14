-- Multiple named API keys per project. Previously each project had a single
-- key_prefix/key_hash pair inline on the projects row; now a project can hold
-- up to 10 named keys so each agent can use its own credential.
CREATE TABLE project_api_keys (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name         VARCHAR(100) NOT NULL,
    key_prefix   VARCHAR(30) NOT NULL UNIQUE,
    key_hash     VARCHAR(255) NOT NULL,
    last_used_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (project_id, name)
);

CREATE INDEX idx_project_api_keys_project ON project_api_keys(project_id, created_at);

-- Carry each project's existing single key over as its "default" key so no
-- agent loses access across the migration.
INSERT INTO project_api_keys (project_id, name, key_prefix, key_hash, created_at)
SELECT id, 'default', key_prefix, key_hash, created_at FROM projects;

ALTER TABLE projects DROP COLUMN key_prefix;
ALTER TABLE projects DROP COLUMN key_hash;
