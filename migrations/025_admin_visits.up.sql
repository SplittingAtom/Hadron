-- Which projects a Hadron Admin has opened in a session without being a member
-- (HDN-142), so that the audit log has each once. It goes with the session.
CREATE TABLE admin_visits (
    session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (session_id, project_id)
);
