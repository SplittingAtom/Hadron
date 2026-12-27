ALTER TABLE project_api_keys
    DROP CONSTRAINT IF EXISTS project_api_keys_role_check,
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS agent_id,
    DROP COLUMN IF EXISTS role;
