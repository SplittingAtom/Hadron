-- Trigram search support for duplicate-aware ticket search
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_tickets_title_trgm
    ON tickets USING GIN (title gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_tickets_description_trgm
    ON tickets USING GIN (description gin_trgm_ops);
