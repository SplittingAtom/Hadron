-- Which MCP tools a key sees (HDN-120).
--
-- core is the work of one task, planner adds filing and shaping work, and
-- coordinator adds running a lane. It says nothing about the REST API, where
-- a key's role decides. Every key there is starts with core.
ALTER TABLE project_api_keys
    ADD COLUMN tool_set TEXT NOT NULL DEFAULT 'core'
    CONSTRAINT project_api_keys_tool_set_check CHECK (tool_set IN ('core', 'planner', 'coordinator'));
