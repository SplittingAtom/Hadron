-- Decision records (R7): a question put to the owner and, once it is answered,
-- the answer. A record with no chosen value is an open question.
--
-- A decision is about exactly one thing: a ticket, a spec or a lane.
--
-- Nothing is deleted or edited in place. Changing a decision writes a new
-- record whose supersedes_id names the old one, and marks the old one with
-- superseded_at, so the chain of records is the history. A key (CR-4) names
-- one current record per project; superseded records keep theirs.
--
-- asked_by is who created the record, recorded_by who entered the answer and
-- decided_by who made the decision: the owner usually answers in conversation
-- and an agent records it.
CREATE TABLE decisions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    key           VARCHAR(64) NOT NULL,
    question      TEXT NOT NULL,
    options       JSONB NOT NULL DEFAULT '[]',
    chosen        TEXT,
    note          TEXT,
    decided_by    VARCHAR(255),
    decided_at    TIMESTAMPTZ,
    asked_by      VARCHAR(255) NOT NULL,
    recorded_by   VARCHAR(255),
    ticket_id     UUID REFERENCES tickets(id) ON DELETE CASCADE,
    spec_id       UUID REFERENCES specs(id) ON DELETE CASCADE,
    lane_id       UUID REFERENCES lanes(id) ON DELETE CASCADE,
    supersedes_id UUID REFERENCES decisions(id) ON DELETE SET NULL,
    superseded_at TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT decisions_one_target CHECK (num_nonnulls(ticket_id, spec_id, lane_id) = 1),
    -- An answer is whole or absent: what was chosen, by whom, when, and who
    -- entered it.
    CONSTRAINT decisions_answer_whole CHECK (
        num_nonnulls(chosen, decided_by, decided_at, recorded_by) IN (0, 4)
    ),
    CONSTRAINT decisions_note_with_answer CHECK (note IS NULL OR chosen IS NOT NULL)
);

-- One current record per key in a project, whatever the case of the key.
CREATE UNIQUE INDEX idx_decisions_current_key ON decisions(project_id, lower(key)) WHERE superseded_at IS NULL;
-- A record is superseded by at most one other, so history is a line.
CREATE UNIQUE INDEX idx_decisions_supersedes ON decisions(supersedes_id) WHERE supersedes_id IS NOT NULL;
CREATE INDEX idx_decisions_project ON decisions(project_id, created_at DESC);
CREATE INDEX idx_decisions_ticket ON decisions(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX idx_decisions_spec ON decisions(spec_id) WHERE spec_id IS NOT NULL;
CREATE INDEX idx_decisions_lane ON decisions(lane_id) WHERE lane_id IS NOT NULL;

CREATE TRIGGER trg_decisions_updated_at
    BEFORE UPDATE ON decisions FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- A lane log entry of kind decision names its record. Migration 015 created
-- the column; the table it points at exists only now. There are no decisions
-- yet, so a value already in the column names nothing and is cleared, or the
-- foreign key could not be added.
UPDATE lane_log SET decision_id = NULL WHERE decision_id IS NOT NULL;
ALTER TABLE lane_log
    ADD CONSTRAINT lane_log_decision_id_fkey FOREIGN KEY (decision_id) REFERENCES decisions(id) ON DELETE SET NULL;
CREATE INDEX idx_lane_log_decision ON lane_log(decision_id) WHERE decision_id IS NOT NULL;
