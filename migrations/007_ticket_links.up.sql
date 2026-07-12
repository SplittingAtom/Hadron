-- Typed ticket links (beads-inspired): duplicates, supersedes, related.
-- Blocking relationships stay in ticket_dependencies.
CREATE TABLE ticket_links (
    source_id  UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    target_id  UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    link_type  VARCHAR(20) NOT NULL CHECK (link_type IN ('duplicates', 'supersedes', 'related')),
    created_at TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (source_id, target_id, link_type),
    CONSTRAINT no_self_link CHECK (source_id != target_id)
);

CREATE INDEX idx_ticket_links_target ON ticket_links(target_id);
