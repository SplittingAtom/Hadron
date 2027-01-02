-- Flags on benchmarks, the decisions about them, and what gates look at
-- (HDN-199).
--
-- A flag is open while a benchmark is worse or over target in an environment:
-- one for each benchmark and environment at most. Whoever decides answers the
-- flag's decision. ticket_id is the ticket an answer asked for. accepted_until
-- is the last day an acceptance counts and accepted_value the result that was
-- accepted, with accepted_run_id the run it is of; whether it still counts is worked out when it is read, and the next
-- run or change asks again once it does not. asked_again says why that was.
CREATE TABLE benchmark_flags (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    benchmark_id   UUID NOT NULL REFERENCES benchmarks(id) ON DELETE CASCADE,
    environment    VARCHAR(100) NOT NULL,
    opened_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at      TIMESTAMPTZ,
    closed_reason  TEXT,
    ticket_id      UUID REFERENCES tickets(id) ON DELETE SET NULL,
    accepted_until DATE,
    accepted_value DOUBLE PRECISION,
    accepted_by    VARCHAR(255),
    accepted_run_id UUID REFERENCES benchmark_runs(id) ON DELETE SET NULL,
    asked_again    TEXT NOT NULL DEFAULT '',
    CHECK (num_nonnulls(accepted_until, accepted_value, accepted_by) IN (0, 3)),
    CHECK ((closed_at IS NULL) = (closed_reason IS NULL))
);
CREATE UNIQUE INDEX idx_benchmark_flags_open ON benchmark_flags(benchmark_id, environment) WHERE closed_at IS NULL;
CREATE INDEX idx_benchmark_flags_ticket ON benchmark_flags(ticket_id) WHERE ticket_id IS NOT NULL;

-- A decision can be about a benchmark too. benchmark_flag_id is set on the ones
-- Hadron asks about a flag, and benchmark_proposal on those that propose a
-- number: {"field": "target", "value": 120}. Hadron carries out the answer to
-- both.
ALTER TABLE decisions
    ADD COLUMN benchmark_id          UUID REFERENCES benchmarks(id) ON DELETE CASCADE,
    ADD COLUMN benchmark_environment VARCHAR(100),
    ADD COLUMN benchmark_flag_id     UUID REFERENCES benchmark_flags(id) ON DELETE CASCADE,
    ADD COLUMN benchmark_proposal    JSONB,
    DROP CONSTRAINT decisions_one_target,
    ADD CONSTRAINT decisions_one_target CHECK (num_nonnulls(ticket_id, spec_id, lane_id, benchmark_id) = 1),
    ADD CONSTRAINT decisions_benchmark CHECK (
        benchmark_id IS NOT NULL OR num_nonnulls(benchmark_environment, benchmark_flag_id, benchmark_proposal) = 0);
CREATE INDEX idx_decisions_benchmark ON decisions(benchmark_id) WHERE benchmark_id IS NOT NULL;
CREATE INDEX idx_decisions_benchmark_flag ON decisions(benchmark_flag_id) WHERE benchmark_flag_id IS NOT NULL;

-- version is what the gate approves, given at the submission for a lane with no
-- recorded deploy, or kept at the approval. approved_without_results is why the
-- owner approved it while benchmarks had no result for that version; decided_by
-- is who did.
ALTER TABLE gates
    ADD COLUMN version              VARCHAR(255),
    ADD COLUMN approved_without_results TEXT;
