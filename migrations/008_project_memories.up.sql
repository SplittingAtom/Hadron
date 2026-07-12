-- Durable project memory records (beads-inspired): insights, decisions,
-- and conventions agents should carry between sessions.
CREATE TABLE project_memories (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    body       TEXT NOT NULL,
    author     VARCHAR(255),
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_project_memories_project ON project_memories(project_id, created_at DESC);
