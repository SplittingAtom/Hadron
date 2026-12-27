-- Lanes, waves, agent runs and milestone events (Hadron v0.2, section 3.4).
--
-- Six new tables and one new column on projects. Nothing existing changes
-- shape, so a project that never creates a lane is untouched.
--
-- Enumerated columns are VARCHAR with a check constraint, as execution_log.kind
-- is (migration 013): a value can be added or removed in a later migration,
-- which a Postgres enum type does not allow in reverse.

-- Lane numbers are allocated per project from this counter, the way ticket
-- numbers are allocated from ticket_seq.
ALTER TABLE projects ADD COLUMN lane_seq INTEGER NOT NULL DEFAULT 0;

-- A lane is a planned stretch of work that ends at a gate or a deploy. Its
-- display id is <project code>-L<number>, built when it is read.
CREATE TABLE lanes (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    number            INTEGER NOT NULL,
    name              VARCHAR(255) NOT NULL,
    goal              TEXT NOT NULL DEFAULT '',
    spec_id           UUID REFERENCES specs(id) ON DELETE SET NULL,
    status            VARCHAR(20) NOT NULL DEFAULT 'planned',
    agent_cap         INTEGER NOT NULL DEFAULT 2,
    next              TEXT NOT NULL DEFAULT '',
    next_updated_at   TIMESTAMPTZ,
    coordinator       VARCHAR(255) NOT NULL DEFAULT '',
    last_heartbeat_at TIMESTAMPTZ,
    -- The gate that must be approved before this lane starts. Gates arrive in
    -- a later migration, which adds the foreign key.
    requires_gate_id  UUID,
    started_at        TIMESTAMPTZ,
    -- Set when the lane enters closed or abandoned.
    closed_at         TIMESTAMPTZ,
    -- Wave numbers within the lane are allocated from this counter.
    wave_seq          INTEGER NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT lanes_project_number_key UNIQUE (project_id, number),
    CONSTRAINT lanes_status_check
        CHECK (status IN ('planned', 'active', 'at_gate', 'closed', 'abandoned')),
    CONSTRAINT lanes_agent_cap_check CHECK (agent_cap >= 0)
);

CREATE INDEX idx_lanes_project_status ON lanes(project_id, status);

CREATE TRIGGER trg_lanes_updated_at
    BEFORE UPDATE ON lanes FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- A wave is a batch of tickets that runs in parallel and deploys together.
-- Its display id is <lane display id>-W<seq>.
CREATE TABLE waves (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    lane_id     UUID NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    seq         INTEGER NOT NULL,
    name        VARCHAR(255) NOT NULL DEFAULT '',
    status      VARCHAR(20) NOT NULL DEFAULT 'planned',
    started_at  TIMESTAMPTZ,
    merged_at   TIMESTAMPTZ,
    deployed_at TIMESTAMPTZ,
    -- Set when the wave enters closed or cancelled.
    closed_at   TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT waves_lane_seq_key UNIQUE (lane_id, seq),
    CONSTRAINT waves_status_check
        CHECK (status IN ('planned', 'active', 'merged', 'deployed', 'closed', 'cancelled'))
);

CREATE TRIGGER trg_waves_updated_at
    BEFORE UPDATE ON waves FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- Which tickets a wave holds, in rank order. A row stays when its wave is
-- closed or cancelled, as the record of what the wave held.
CREATE TABLE wave_tickets (
    wave_id   UUID NOT NULL REFERENCES waves(id) ON DELETE CASCADE,
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL DEFAULT 0,
    added_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Whether the wave is still open (neither closed nor cancelled). It is a
    -- copy of what waves.status says, kept by the two triggers below, and it
    -- exists only so that the index after it can say "one open wave per
    -- ticket": an index cannot look at another table.
    wave_open BOOLEAN NOT NULL DEFAULT TRUE,
    PRIMARY KEY (wave_id, ticket_id)
);

-- A ticket is in at most one open wave.
CREATE UNIQUE INDEX idx_wave_tickets_one_open_wave ON wave_tickets(ticket_id) WHERE wave_open;
CREATE INDEX idx_wave_tickets_ticket ON wave_tickets(ticket_id);
CREATE INDEX idx_wave_tickets_wave_position ON wave_tickets(wave_id, position);

-- wave_open is always taken from the wave, whatever the statement supplied.
-- The wave's row is locked FOR SHARE so that a membership written while the
-- wave is being closed waits for the close and then sees it.
CREATE FUNCTION wave_tickets_set_wave_open() RETURNS TRIGGER AS $$
BEGIN
    SELECT w.status NOT IN ('closed', 'cancelled') INTO NEW.wave_open
      FROM waves w WHERE w.id = NEW.wave_id FOR SHARE;
    -- No such wave: leave the refusal to the foreign key.
    NEW.wave_open := COALESCE(NEW.wave_open, TRUE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_wave_tickets_wave_open
    BEFORE INSERT OR UPDATE ON wave_tickets
    FOR EACH ROW EXECUTE FUNCTION wave_tickets_set_wave_open();

-- When a wave closes, is cancelled, or comes back, its memberships follow.
CREATE FUNCTION waves_sync_wave_open() RETURNS TRIGGER AS $$
BEGIN
    UPDATE wave_tickets
       SET wave_open = NEW.status NOT IN ('closed', 'cancelled')
     WHERE wave_id = NEW.id
       AND wave_open IS DISTINCT FROM (NEW.status NOT IN ('closed', 'cancelled'));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_waves_sync_wave_open
    AFTER UPDATE OF status ON waves
    FOR EACH ROW EXECUTE FUNCTION waves_sync_wave_open();

-- The lane's log: notes, plan changes with their reason, the history of
-- `next`, status changes, decisions and agent-cap warnings.
CREATE TABLE lane_log (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    lane_id     UUID NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    wave_id     UUID REFERENCES waves(id) ON DELETE SET NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    kind        VARCHAR(20) NOT NULL DEFAULT 'note',
    message     TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    -- The decision record a `decision` entry is about. The decisions table
    -- arrives in the next migration, which adds the foreign key.
    decision_id UUID,
    metadata    JSONB NOT NULL DEFAULT '{}',
    CONSTRAINT lane_log_kind_check
        CHECK (kind IN ('note', 'plan_change', 'next', 'status', 'decision', 'cap_exceeded'))
);

CREATE INDEX idx_lane_log_lane_at ON lane_log(lane_id, at DESC);
CREATE INDEX idx_lane_log_lane_kind ON lane_log(lane_id, kind, at DESC);

-- One row per launch of a sub-agent. A ticket's cost is the sum of its runs.
-- tokens_in, tokens_out and dollars are the run's own figures; estimated says
-- which side of a total they count on, measured or estimated (R9). A figure
-- counts as estimated unless the report says it was measured.
CREATE TABLE agent_runs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    lane_id       UUID REFERENCES lanes(id) ON DELETE SET NULL,
    wave_id       UUID REFERENCES waves(id) ON DELETE SET NULL,
    ticket_id     UUID REFERENCES tickets(id) ON DELETE SET NULL,
    role          VARCHAR(20) NOT NULL DEFAULT 'implementer',
    model         VARCHAR(100) NOT NULL DEFAULT '',
    label         VARCHAR(255) NOT NULL DEFAULT '',
    parent_run_id UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    worktree      TEXT NOT NULL DEFAULT '',
    branch        VARCHAR(255) NOT NULL DEFAULT '',
    status        VARCHAR(20) NOT NULL DEFAULT 'running',
    outcome       TEXT NOT NULL DEFAULT '',
    resumed_from  UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    started_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at      TIMESTAMPTZ,
    tokens_in     BIGINT NOT NULL DEFAULT 0,
    tokens_out    BIGINT NOT NULL DEFAULT 0,
    dollars       NUMERIC(14, 6) NOT NULL DEFAULT 0,
    estimated     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT agent_runs_role_check
        CHECK (role IN ('implementer', 'reviewer', 'chore', 'other')),
    CONSTRAINT agent_runs_status_check
        CHECK (status IN ('running', 'succeeded', 'failed', 'abandoned')),
    CONSTRAINT agent_runs_cost_check
        CHECK (tokens_in >= 0 AND tokens_out >= 0 AND dollars >= 0)
);

CREATE INDEX idx_agent_runs_project_status ON agent_runs(project_id, status, started_at DESC);
CREATE INDEX idx_agent_runs_ticket ON agent_runs(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX idx_agent_runs_lane ON agent_runs(lane_id) WHERE lane_id IS NOT NULL;
CREATE INDEX idx_agent_runs_wave ON agent_runs(wave_id) WHERE wave_id IS NOT NULL;
CREATE INDEX idx_agent_runs_parent ON agent_runs(parent_run_id) WHERE parent_run_id IS NOT NULL;

CREATE TRIGGER trg_agent_runs_updated_at
    BEFORE UPDATE ON agent_runs FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- Typed milestone events on a ticket: the pipeline stages a ticket passes
-- through. They never change the ticket's status by themselves.
CREATE TABLE ticket_events (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    lane_id     UUID REFERENCES lanes(id) ON DELETE SET NULL,
    wave_id     UUID REFERENCES waves(id) ON DELETE SET NULL,
    run_id      UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    type        VARCHAR(20) NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    source      VARCHAR(20) NOT NULL DEFAULT 'coordinator',
    data        JSONB NOT NULL DEFAULT '{}',
    -- What makes this event the same event as another of its type on the same
    -- ticket, for example "pr:41". NULL for an event that is never a
    -- duplicate. The API derives it from type and data.
    dedupe_key  VARCHAR(100),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ticket_events_type_check
        CHECK (type IN ('pr_opened', 'ci', 'review', 'fix_round', 'merge_queued',
                        'merge_dropped', 'merged', 'flaky_test', 'deployed')),
    CONSTRAINT ticket_events_source_check
        CHECK (source IN ('coordinator', 'github_sync'))
);

-- The same event reported by the coordinator and by the GitHub sync is stored
-- once: the second insert meets this index and is ignored.
CREATE UNIQUE INDEX idx_ticket_events_dedupe ON ticket_events(ticket_id, type, dedupe_key)
    WHERE dedupe_key IS NOT NULL;
CREATE INDEX idx_ticket_events_ticket ON ticket_events(ticket_id, occurred_at);
CREATE INDEX idx_ticket_events_wave ON ticket_events(wave_id) WHERE wave_id IS NOT NULL;
CREATE INDEX idx_ticket_events_lane_type ON ticket_events(lane_id, type) WHERE lane_id IS NOT NULL;
