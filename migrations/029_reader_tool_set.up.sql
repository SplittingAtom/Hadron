-- A fourth set of MCP tools, reader: brief, read and find (HDN-149).
--
-- It is the set of every read-only key. Any other key may have it too.
ALTER TABLE project_api_keys
    DROP CONSTRAINT project_api_keys_tool_set_check,
    ADD CONSTRAINT project_api_keys_tool_set_check CHECK (tool_set IN ('reader', 'core', 'planner', 'coordinator'));

UPDATE project_api_keys SET tool_set = 'reader' WHERE access = 'viewer';
