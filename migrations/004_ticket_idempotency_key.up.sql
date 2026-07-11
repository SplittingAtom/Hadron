ALTER TABLE tickets ADD COLUMN idempotency_key VARCHAR(255);

CREATE UNIQUE INDEX idx_tickets_idempotency_key
    ON tickets(project_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
