-- The set only says what an agent is shown. What a key may do is its access,
-- which stays.
UPDATE project_api_keys SET tool_set = 'core' WHERE tool_set = 'reader';

ALTER TABLE project_api_keys
    DROP CONSTRAINT project_api_keys_tool_set_check,
    ADD CONSTRAINT project_api_keys_tool_set_check CHECK (tool_set IN ('core', 'planner', 'coordinator'));
