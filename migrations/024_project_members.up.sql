-- Who may do what in a project (HDN-141, HDN-142).
--
-- A member is a person or a Catalyst group, named by Catalyst's id. The name
-- and email are copies for the Members page. Nothing refers to users: a person
-- can be given a role before they first sign in. A member is not exported with
-- the project, because the ids belong to one Catalyst.
CREATE TABLE project_members (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('person', 'group')),
    principal_id UUID NOT NULL,
    role         TEXT NOT NULL CHECK (role IN ('viewer', 'contributor', 'admin')),
    name         TEXT NOT NULL DEFAULT '',
    email        TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, kind, principal_id)
);

CREATE INDEX idx_project_members_principal ON project_members(principal_id);
