-- People, their sessions and the audit log (HDN-137).
--
-- Empty while sign-in is off. None of these tables belongs to a project, so
-- none moves with one: a person's id belongs to one Catalyst.

-- id is Catalyst's principal id. The name and email are copies, brought up to
-- date whenever Catalyst is asked about the person.
CREATE TABLE users (
    id           UUID PRIMARY KEY,
    email        TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- A sign-in that was started and has not come back. The row is deleted when it
-- does, so a state is good once.
CREATE TABLE sign_in_requests (
    state_hash BYTEA PRIMARY KEY,
    verifier   BYTEA NOT NULL,       -- encrypted
    return_to  TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- token_hash is the SHA-256 of the cookie's value. Catalyst's tokens are
-- encrypted with HADRON_SESSION_KEY.
CREATE TABLE sessions (
    id                UUID PRIMARY KEY,
    token_hash        BYTEA NOT NULL UNIQUE,
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    access_token      BYTEA NOT NULL,
    refresh_token     BYTEA NOT NULL,
    access_expires_at TIMESTAMPTZ NOT NULL,
    group_ids         TEXT[] NOT NULL DEFAULT '{}',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- When Catalyst last vouched for the person, and until when one server is
    -- asking it again.
    checked_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    checking_until    TIMESTAMPTZ
);

CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_created ON sessions(created_at);

-- Who did what that is not in a record of its own. actor and project are kept
-- as they were and refer to nothing, so an entry outlives both.
CREATE TABLE audit_log (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    action       TEXT NOT NULL,
    user_id      UUID,
    actor        TEXT NOT NULL DEFAULT '',
    project_id   UUID,
    project_slug TEXT NOT NULL DEFAULT '',
    detail       JSONB NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_audit_log_project ON audit_log(project_id, id DESC) WHERE project_id IS NOT NULL;
CREATE INDEX idx_audit_log_user ON audit_log(user_id, id DESC) WHERE user_id IS NOT NULL;

-- An entry is never changed. Old ones are deleted by age.
CREATE FUNCTION refuse_audit_change() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'an audit entry cannot be changed';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_audit_log_unchanged
    BEFORE UPDATE ON audit_log FOR EACH ROW EXECUTE FUNCTION refuse_audit_change();
