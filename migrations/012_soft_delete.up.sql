-- Soft delete (F6): deleting a ticket or a spec marks the row and leaves it
-- in the table, so its id and display id stay taken and it can still be read
-- by id. deleted_at is the marker; NULL means the record is live.
ALTER TABLE tickets ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE tickets ADD COLUMN deleted_by VARCHAR(255);

ALTER TABLE specs ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE specs ADD COLUMN deleted_by VARCHAR(255);
