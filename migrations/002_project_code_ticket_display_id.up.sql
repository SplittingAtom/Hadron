-- Add project code (short identifier like "CAT") and ticket sequence counter
ALTER TABLE projects ADD COLUMN code VARCHAR(10) UNIQUE;
ALTER TABLE projects ADD COLUMN ticket_seq INTEGER NOT NULL DEFAULT 0;

-- Add display_id to tickets (e.g. "CAT-1")
ALTER TABLE tickets ADD COLUMN display_id VARCHAR(20);
CREATE UNIQUE INDEX idx_tickets_display_id ON tickets(display_id) WHERE display_id IS NOT NULL;
