-- Personal and project-owned API keys (HDN-147).
--
-- owner_id: whose key it is. NULL is a key of the project, which every existing
--           key becomes. A personal key goes with its person: were owner_id
--           cleared instead, the key would become the project's and outlive them.
-- access:   the most the key may do. An existing key may contribute.
ALTER TABLE project_api_keys
    ADD COLUMN owner_id UUID REFERENCES users(id) ON DELETE CASCADE,
    ADD COLUMN access   TEXT NOT NULL DEFAULT 'contributor',
    ADD CONSTRAINT project_api_keys_access_check CHECK (access IN ('viewer', 'contributor')),
    ADD CONSTRAINT project_api_keys_personal_check CHECK (owner_id IS NULL OR (role = 'agent' AND expires_at IS NOT NULL)),
    ADD CONSTRAINT project_api_keys_owner_check CHECK (role <> 'owner' OR access = 'contributor'),
    DROP CONSTRAINT project_api_keys_project_id_name_key;

-- A name is good once among the project's keys, and once among each person's.
CREATE UNIQUE INDEX project_api_keys_project_id_name_key ON project_api_keys(project_id, name) WHERE owner_id IS NULL;
CREATE UNIQUE INDEX project_api_keys_owner_name_key ON project_api_keys(project_id, owner_id, name) WHERE owner_id IS NOT NULL;
CREATE INDEX idx_project_api_keys_owner ON project_api_keys(owner_id) WHERE owner_id IS NOT NULL;

-- What Catalyst's directory last said about a person whose key was used, and
-- until when one server is asking again. NULL until it is first asked.
ALTER TABLE users
    ADD COLUMN active         BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN group_ids      TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN checked_at     TIMESTAMPTZ,
    ADD COLUMN checking_until TIMESTAMPTZ;
