-- Benchmarks (HDN-198): the numbers a project watches, the runs that measured
-- them, and what each is compared with. A project measures itself and sends the
-- results; Hadron runs nothing. How a benchmark stands is worked out when it is
-- read (models.JudgeBenchmark) and is stored nowhere.
--
-- A *_by_id is a user's id without a foreign key: see migration 030.
ALTER TABLE projects ADD COLUMN benchmark_seq INTEGER NOT NULL DEFAULT 0;

-- key, unit, better and kind never change. A target counts once it has been
-- approved; until then it is a proposal. approved_target is the value that was
-- approved: target differs from it once somebody has made it stricter, and
-- target_tightened_by is then who did.
CREATE TABLE benchmarks (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    number             INTEGER NOT NULL,
    key                VARCHAR(100) NOT NULL,
    name               VARCHAR(200) NOT NULL,
    area               VARCHAR(100) NOT NULL,
    unit               VARCHAR(50) NOT NULL,
    better             VARCHAR(10) NOT NULL CHECK (better IN ('lower', 'higher')),
    kind               VARCHAR(10) NOT NULL CHECK (kind IN ('timed', 'exact', 'observed')),
    limit_percent      DOUBLE PRECISION NOT NULL CHECK (limit_percent >= 0),
    target             DOUBLE PRECISION CHECK (target >= 0),
    target_reason      TEXT NOT NULL DEFAULT '',
    target_approved_by VARCHAR(255),
    target_approved_at TIMESTAMPTZ,
    approved_target    DOUBLE PRECISION,
    target_tightened_by VARCHAR(255),
    target_tightened_at TIMESTAMPTZ,
    how                TEXT NOT NULL,
    method             INTEGER NOT NULL DEFAULT 1 CHECK (method > 0),
    active             BOOLEAN NOT NULL DEFAULT TRUE,
    created_by         VARCHAR(255) NOT NULL,
    created_by_id      UUID,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, number),
    UNIQUE (project_id, key)
);

-- run_key is the id of the job that measured, so that a run sent twice is
-- stored once. A run is never changed; a bad one is voided. void_approved_by is
-- who approved that, where it took approval, and voided_by who entered it.
CREATE TABLE benchmark_runs (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    run_key      VARCHAR(255) NOT NULL,
    environment  VARCHAR(100) NOT NULL,
    version      VARCHAR(255) NOT NULL,
    measured_at  TIMESTAMPTZ NOT NULL,
    note         TEXT NOT NULL DEFAULT '',
    history      BOOLEAN NOT NULL DEFAULT FALSE,
    sent_by      VARCHAR(255) NOT NULL,
    sent_by_id   UUID,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    voided_at    TIMESTAMPTZ,
    voided_by    VARCHAR(255),
    voided_by_id UUID,
    void_reason  TEXT,
    void_approved_by VARCHAR(255),
    UNIQUE (project_id, run_key)
);
CREATE INDEX idx_benchmark_runs_measured ON benchmark_runs(project_id, measured_at DESC);

-- What one run found for one benchmark: one or two measurements, or why there
-- is none. compared says whether it was fit to be compared when it arrived:
-- not history, not failed, and with enough samples.
CREATE TABLE benchmark_results (
    run_id         UUID NOT NULL REFERENCES benchmark_runs(id) ON DELETE CASCADE,
    benchmark_id   UUID NOT NULL REFERENCES benchmarks(id) ON DELETE CASCADE,
    method         INTEGER NOT NULL,
    first_value    DOUBLE PRECISION,
    first_samples  INTEGER,
    first_low      DOUBLE PRECISION,
    first_high     DOUBLE PRECISION,
    second_value   DOUBLE PRECISION,
    second_samples INTEGER,
    second_low     DOUBLE PRECISION,
    second_high    DOUBLE PRECISION,
    data_count     BIGINT,
    data_of        VARCHAR(100),
    error          TEXT,
    compared       BOOLEAN NOT NULL,
    PRIMARY KEY (run_id, benchmark_id),
    CHECK ((first_value IS NULL) = (error IS NOT NULL)),
    CHECK (NOT compared OR first_value IS NOT NULL)
);
CREATE INDEX idx_benchmark_results_benchmark ON benchmark_results(benchmark_id);

-- The number results are compared with, for one environment and method. The one
-- in force has no replaced_at; the earlier ones are kept. run_ids are the runs
-- it was taken from, none for a number given by hand.
CREATE TABLE benchmark_baselines (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    benchmark_id UUID NOT NULL REFERENCES benchmarks(id) ON DELETE CASCADE,
    environment  VARCHAR(100) NOT NULL,
    method       INTEGER NOT NULL,
    value        DOUBLE PRECISION NOT NULL,
    run_ids      UUID[] NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    replaced_at  TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_benchmark_baselines_in_force
    ON benchmark_baselines(benchmark_id, environment, method) WHERE replaced_at IS NULL;

-- Every change to what a benchmark is held to: who decided it (approved_by,
-- empty when nobody had to) and who entered it. environment is set for a
-- baseline. field is checked by the service and not here, so that a later kind
-- of change, such as an acceptance, needs no new constraint.
CREATE TABLE benchmark_changes (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    benchmark_id  UUID NOT NULL REFERENCES benchmarks(id) ON DELETE CASCADE,
    field         VARCHAR(20) NOT NULL,
    environment   VARCHAR(100),
    old_value     JSONB,
    new_value     JSONB,
    reason        TEXT NOT NULL,
    approved_by   VARCHAR(255),
    entered_by    VARCHAR(255) NOT NULL,
    entered_by_id UUID,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_benchmark_changes_benchmark ON benchmark_changes(benchmark_id, created_at);
