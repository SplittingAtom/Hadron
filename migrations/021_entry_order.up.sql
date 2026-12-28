-- Entries keep the order they were written in (HDN-129).
--
-- The MCP tools write several entries in one transaction, and NOW() is the
-- time the transaction began: the same for all of them. seq says which came
-- first. It breaks a tie between equal times and means nothing else: an
-- import carries it over, so two entries of different projects can share one.
ALTER TABLE execution_log ADD COLUMN seq BIGSERIAL;
ALTER TABLE lane_log      ADD COLUMN seq BIGSERIAL;
ALTER TABLE gate_items    ADD COLUMN seq BIGSERIAL;
