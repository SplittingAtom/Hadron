-- API key role, agent label and expiry (Hadron v0.2, R8 and D12).
--
-- role:       'agent' or 'owner'. Every existing key becomes 'agent'; the
--             column default does that, and it is also what an export from an
--             older schema gets on import.
-- agent_id:   optional label naming the agent the key was issued to.
-- expires_at: optional moment after which the key is refused.
ALTER TABLE project_api_keys
    ADD COLUMN role       VARCHAR(20) NOT NULL DEFAULT 'agent',
    ADD COLUMN agent_id   VARCHAR(100),
    ADD COLUMN expires_at TIMESTAMPTZ,
    ADD CONSTRAINT project_api_keys_role_check CHECK (role IN ('agent', 'owner'));
