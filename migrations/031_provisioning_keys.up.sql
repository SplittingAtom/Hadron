-- Provisioning keys (HDN-151): a key of no project, which creates projects and
-- revokes the keys it made. Kept apart from project_api_keys, so that nothing
-- that looks up a project's key can find one.
CREATE TABLE provisioning_keys (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         TEXT NOT NULL,
    key_prefix   TEXT NOT NULL,
    key_hash     TEXT NOT NULL,
    created_by   UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT provisioning_keys_name_key UNIQUE (name),
    CONSTRAINT provisioning_keys_key_prefix_key UNIQUE (key_prefix)
);

-- The provisioning key that made a project's key and may revoke it. A key that
-- was made otherwise has none, and one outlives the provisioning key.
ALTER TABLE project_api_keys
    ADD COLUMN provisioned_by UUID REFERENCES provisioning_keys(id) ON DELETE SET NULL;
CREATE INDEX idx_project_api_keys_provisioned_by ON project_api_keys(provisioned_by) WHERE provisioned_by IS NOT NULL;
