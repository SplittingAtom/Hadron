-- User acceptance on lane gates (HDN-160): what a person tries in the running
-- application before a gate is approved, and what came of it.

-- How often the gate was submitted. Unlike round it never goes down, so the
-- marks of a submission that was withdrawn are not taken for the next one's.
ALTER TABLE gates ADD COLUMN submission INTEGER NOT NULL DEFAULT 0;
ALTER TABLE gates DISABLE TRIGGER trg_gates_updated_at;
UPDATE gates SET submission = round WHERE round > 0;
ALTER TABLE gates ENABLE TRIGGER trg_gates_updated_at;

CREATE TABLE gate_acceptance_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    gate_id          UUID NOT NULL REFERENCES gates(id) ON DELETE CASCADE,
    seq              BIGSERIAL,
    -- What to do, and what should happen.
    step             TEXT NOT NULL,
    expect           TEXT NOT NULL,
    url              TEXT NOT NULL DEFAULT '',
    source_ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
    created_by       VARCHAR(255) NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT gate_acceptance_items_text_check CHECK (btrim(step) <> '' AND btrim(expect) <> '')
);

CREATE INDEX idx_gate_acceptance_items_gate ON gate_acceptance_items(gate_id, seq);
CREATE INDEX idx_gate_acceptance_items_source_ticket ON gate_acceptance_items(source_ticket_id) WHERE source_ticket_id IS NOT NULL;

CREATE TRIGGER trg_gate_acceptance_items_updated_at
    BEFORE UPDATE ON gate_acceptance_items FOR EACH ROW EXECUTE FUNCTION update_updated_at();

-- One mark for each item and submission. No row: not marked.
CREATE TABLE gate_acceptance_marks (
    item_id    UUID NOT NULL REFERENCES gate_acceptance_items(id) ON DELETE CASCADE,
    submission INTEGER NOT NULL,
    result     VARCHAR(20) NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    marked_by  VARCHAR(255) NOT NULL,
    marked_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (item_id, submission),
    CONSTRAINT gate_acceptance_marks_submission_check CHECK (submission >= 1),
    CONSTRAINT gate_acceptance_marks_result_check CHECK (result IN ('passed', 'failed', 'skipped')),
    CONSTRAINT gate_acceptance_marks_note_check CHECK (result = 'passed' OR btrim(note) <> '')
);
