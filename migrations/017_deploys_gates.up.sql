-- Deploy records, lane gates and their checklist items (Hadron v0.2, section
-- 3.6), and the foreign key behind lanes.requires_gate_id.
--
-- Three new tables. Nothing existing changes shape, so a project that never
-- records a deploy or opens a gate is untouched. Enumerated columns are
-- VARCHAR with a check constraint, as in migration 015.
--
-- Project settings (merged_means_done, the stale and overdue thresholds, the
-- default agent cap) are not here: they live in projects.settings, which is
-- JSONB and needs no migration.

-- A gate is where a lane ends: the owner approves it, which closes the lane,
-- or rejects it, which returns the lane to active. Its display id is
-- <lane display id>-G<seq>, built when it is read.
--
-- A rejected gate is submitted again as the same row. round counts the
-- submissions; decided_by, decided_at and decision_notes hold the most recent
-- decision, and on a gate submitted again after a rejection they still
-- describe that rejection until the next decision replaces them. Every
-- submission and decision is also an entry in the lane's log, which is the
-- full history.
CREATE TABLE gates (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id     UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    lane_id        UUID NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    seq            INTEGER NOT NULL,
    title          VARCHAR(255) NOT NULL,
    status         VARCHAR(20) NOT NULL DEFAULT 'open',
    -- Markdown: what the owner is asked to look at.
    evidence       TEXT NOT NULL DEFAULT '',
    round          INTEGER NOT NULL DEFAULT 0,
    created_by     VARCHAR(255) NOT NULL DEFAULT '',
    submitted_by   VARCHAR(255),
    submitted_at   TIMESTAMPTZ,
    decided_by     VARCHAR(255),
    decided_at     TIMESTAMPTZ,
    decision_notes TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT gates_lane_seq_key UNIQUE (lane_id, seq),
    CONSTRAINT gates_status_check
        CHECK (status IN ('open', 'submitted', 'approved', 'rejected')),
    -- A gate that was never submitted has no submission; every other gate has
    -- a whole one.
    CONSTRAINT gates_submission_check CHECK (
        (status = 'open' AND round = 0 AND submitted_by IS NULL AND submitted_at IS NULL)
        OR (status <> 'open' AND round >= 1 AND submitted_by IS NOT NULL AND submitted_at IS NOT NULL)
    ),
    -- A decision is whole or absent, a decided gate has one and a gate that
    -- was never submitted has none.
    CONSTRAINT gates_decision_check CHECK (
        num_nonnulls(decided_by, decided_at) IN (0, 2)
        AND (status NOT IN ('approved', 'rejected') OR decided_at IS NOT NULL)
        AND (status <> 'open' OR decided_at IS NULL)
    )
);

-- A lane has one gate at a time: a second can exist only once the first is
-- approved, which closes the lane, so in practice a lane has one gate.
CREATE UNIQUE INDEX idx_gates_one_unapproved_per_lane ON gates(lane_id) WHERE status <> 'approved';
-- Gates awaiting the owner, per project and across them.
CREATE INDEX idx_gates_project_status ON gates(project_id, status);

CREATE TRIGGER trg_gates_updated_at
    BEFORE UPDATE ON gates FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- A checklist item on a gate. Any ticket may add one. A gate cannot be
-- submitted while an item is open: each is done, or waived with a note.
CREATE TABLE gate_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    gate_id          UUID NOT NULL REFERENCES gates(id) ON DELETE CASCADE,
    text             TEXT NOT NULL,
    -- The ticket the item came from. The item outlives it.
    source_ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
    kind             VARCHAR(20) NOT NULL DEFAULT 'check',
    state            VARCHAR(20) NOT NULL DEFAULT 'open',
    waive_note       TEXT NOT NULL DEFAULT '',
    created_by       VARCHAR(255) NOT NULL DEFAULT '',
    -- Who marked the item done or waived, and when.
    resolved_by      VARCHAR(255),
    resolved_at      TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT gate_items_text_check CHECK (btrim(text) <> ''),
    CONSTRAINT gate_items_kind_check CHECK (kind IN ('check', 'decision', 'deploy_step')),
    CONSTRAINT gate_items_state_check CHECK (state IN ('open', 'done', 'waived')),
    -- Waiving says why, and only a waived item carries a note.
    CONSTRAINT gate_items_waive_note_check CHECK ((state = 'waived') = (btrim(waive_note) <> '')),
    CONSTRAINT gate_items_resolved_check CHECK (
        (state = 'open' AND resolved_by IS NULL AND resolved_at IS NULL)
        OR (state <> 'open' AND resolved_by IS NOT NULL AND resolved_at IS NOT NULL)
    )
);

CREATE INDEX idx_gate_items_gate ON gate_items(gate_id, created_at);
CREATE INDEX idx_gate_items_gate_open ON gate_items(gate_id) WHERE state = 'open';
CREATE INDEX idx_gate_items_source_ticket ON gate_items(source_ticket_id) WHERE source_ticket_id IS NOT NULL;

CREATE TRIGGER trg_gate_items_updated_at
    BEFORE UPDATE ON gate_items FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- One row per deploy of a wave to an environment. A deploy is running until
-- it is finished as succeeded, failed or rolled back; a succeeded one may be
-- rolled back later.
CREATE TABLE deploys (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id     UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    wave_id        UUID NOT NULL REFERENCES waves(id) ON DELETE CASCADE,
    environment    VARCHAR(100) NOT NULL DEFAULT '',
    version        VARCHAR(255) NOT NULL DEFAULT '',
    commit_sha     VARCHAR(64) NOT NULL DEFAULT '',
    status         VARCHAR(20) NOT NULL DEFAULT 'running',
    -- Browser checks run against the deploy: how many passed and failed.
    browser_passed INTEGER NOT NULL DEFAULT 0,
    browser_failed INTEGER NOT NULL DEFAULT 0,
    notes          TEXT NOT NULL DEFAULT '',
    started_by     VARCHAR(255) NOT NULL DEFAULT '',
    started_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT deploys_status_check
        CHECK (status IN ('running', 'succeeded', 'failed', 'rolled_back')),
    CONSTRAINT deploys_browser_check CHECK (browser_passed >= 0 AND browser_failed >= 0),
    CONSTRAINT deploys_finished_check CHECK ((status = 'running') = (finished_at IS NULL))
);

-- One deploy of a wave to an environment runs at a time, so "the running
-- deploy of this wave" names one row.
CREATE UNIQUE INDEX idx_deploys_one_running ON deploys(wave_id, environment) WHERE status = 'running';
-- A wave's and a lane's deploy history, and merged-to-deployed durations.
CREATE INDEX idx_deploys_wave_started ON deploys(wave_id, started_at DESC);
CREATE INDEX idx_deploys_project_started ON deploys(project_id, started_at DESC);

CREATE TRIGGER trg_deploys_updated_at
    BEFORE UPDATE ON deploys FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- lanes.requires_gate_id names the gate that must be approved before the lane
-- starts. Migration 015 created the column; the table it points at exists
-- only now. There are no gates yet, so a value already in the column names
-- nothing and is cleared, or the foreign key could not be added.
--
-- No ON DELETE action: a gate another lane waits on cannot be deleted from
-- under it, which would lift the requirement without anyone approving
-- anything. Deleting the whole project still works, since the check runs when
-- the statement ends and both lanes are gone by then.
--
-- The constraint is deferrable for the project importer alone: it inserts
-- lanes before gates, and a lane may name a gate of another lane.
UPDATE lanes SET requires_gate_id = NULL WHERE requires_gate_id IS NOT NULL;
ALTER TABLE lanes
    ADD CONSTRAINT lanes_requires_gate_id_fkey FOREIGN KEY (requires_gate_id) REFERENCES gates(id)
    DEFERRABLE INITIALLY IMMEDIATE;
CREATE INDEX idx_lanes_requires_gate ON lanes(requires_gate_id) WHERE requires_gate_id IS NOT NULL;

-- The required gate belongs to another lane of the same project. A gate that
-- does not exist is left to the foreign key.
CREATE FUNCTION lanes_check_requires_gate() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.requires_gate_id IS NOT NULL AND EXISTS (
        SELECT 1 FROM gates g
         WHERE g.id = NEW.requires_gate_id
           AND (g.lane_id = NEW.id OR g.project_id <> NEW.project_id)
    ) THEN
        RAISE EXCEPTION 'a lane requires a gate of another lane of its own project'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'lanes_requires_gate_check';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_lanes_check_requires_gate
    BEFORE INSERT OR UPDATE OF requires_gate_id ON lanes
    FOR EACH ROW EXECUTE FUNCTION lanes_check_requires_gate();
