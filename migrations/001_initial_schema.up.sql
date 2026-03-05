-- Hadron Database Schema
-- PostgreSQL 16+

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- Projects
CREATE TABLE projects (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name           VARCHAR(255) NOT NULL,
    slug           VARCHAR(100) NOT NULL UNIQUE,
    description    TEXT,
    repository     VARCHAR(500),
    default_branch VARCHAR(100) DEFAULT 'main',
    key_prefix     VARCHAR(30) NOT NULL UNIQUE,
    key_hash       VARCHAR(255) NOT NULL,
    settings       JSONB DEFAULT '{}',
    created_at     TIMESTAMPTZ DEFAULT NOW(),
    updated_at     TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_projects_slug ON projects(slug);

-- Sub-Projects
CREATE TABLE sub_projects (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        VARCHAR(255) NOT NULL,
    slug        VARCHAR(100) NOT NULL,
    description TEXT,
    path        VARCHAR(500),
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(project_id, slug)
);

CREATE INDEX idx_sub_projects_project ON sub_projects(project_id);

-- Specs
CREATE TYPE spec_status AS ENUM (
    'draft', 'review', 'approved', 'in_progress', 'complete'
);

CREATE TABLE specs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id          UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sub_project_id      UUID REFERENCES sub_projects(id) ON DELETE SET NULL,
    title               VARCHAR(500) NOT NULL,
    description         TEXT NOT NULL,
    goals               JSONB DEFAULT '[]',
    architecture        TEXT,
    constraints         JSONB DEFAULT '[]',
    acceptance_criteria JSONB DEFAULT '[]',
    status              spec_status NOT NULL DEFAULT 'draft',
    author              VARCHAR(255) NOT NULL,
    reviewers           JSONB DEFAULT '[]',
    approved_by         VARCHAR(255),
    approved_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ DEFAULT NOW(),
    updated_at          TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_specs_project ON specs(project_id);
CREATE INDEX idx_specs_status ON specs(status);
CREATE INDEX idx_specs_sub_project ON specs(sub_project_id) WHERE sub_project_id IS NOT NULL;

-- Tickets
CREATE TYPE ticket_status AS ENUM (
    'backlog', 'ready', 'assigned', 'in_progress',
    'in_review', 'done', 'blocked', 'changes_requested'
);

CREATE TYPE ticket_type AS ENUM (
    'feature', 'enhancement', 'optimization', 'bug'
);

CREATE TYPE priority_level AS ENUM (
    'critical', 'high', 'medium', 'low'
);

CREATE TYPE effort_level AS ENUM (
    'trivial', 'small', 'medium', 'large', 'epic'
);

CREATE TYPE review_status AS ENUM (
    'pending', 'approved', 'rejected'
);

CREATE TABLE tickets (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sub_project_id   UUID REFERENCES sub_projects(id) ON DELETE SET NULL,
    spec_id          UUID REFERENCES specs(id) ON DELETE SET NULL,
    parent_ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,

    title              VARCHAR(500) NOT NULL,
    description        TEXT NOT NULL,
    acceptance_criteria JSONB DEFAULT '[]',
    ticket_type        ticket_type NOT NULL DEFAULT 'feature',
    priority           priority_level NOT NULL DEFAULT 'medium',
    effort             effort_level,
    labels             JSONB DEFAULT '[]',

    git_issue_url    VARCHAR(500),
    branch           VARCHAR(255),
    pull_request_url VARCHAR(500),
    target_branch    VARCHAR(100),
    repository       VARCHAR(500),

    status         ticket_status NOT NULL DEFAULT 'backlog',
    assigned_to    VARCHAR(255),
    agent_provider VARCHAR(100),
    started_at     TIMESTAMPTZ,
    completed_at   TIMESTAMPTZ,
    agent_notes    TEXT,
    attempts       INTEGER DEFAULT 0,
    cost           JSONB,

    criteria_results JSONB DEFAULT '[]',
    tests_passed     BOOLEAN,
    review_status    review_status DEFAULT 'pending',
    reviewer         VARCHAR(255),
    review_notes     TEXT,

    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_tickets_project ON tickets(project_id);
CREATE INDEX idx_tickets_status ON tickets(status);
CREATE INDEX idx_tickets_spec ON tickets(spec_id) WHERE spec_id IS NOT NULL;
CREATE INDEX idx_tickets_assigned ON tickets(assigned_to) WHERE assigned_to IS NOT NULL;
CREATE INDEX idx_tickets_type ON tickets(ticket_type);
CREATE INDEX idx_tickets_priority ON tickets(priority);
CREATE INDEX idx_tickets_parent ON tickets(parent_ticket_id) WHERE parent_ticket_id IS NOT NULL;

-- Ticket Dependencies
CREATE TABLE ticket_dependencies (
    blocker_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    blocked_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (blocker_id, blocked_id),
    CONSTRAINT no_self_block CHECK (blocker_id != blocked_id)
);

CREATE INDEX idx_deps_blocker ON ticket_dependencies(blocker_id);
CREATE INDEX idx_deps_blocked ON ticket_dependencies(blocked_id);

-- Execution Log
CREATE TABLE execution_log (
    id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    attempt   INTEGER NOT NULL DEFAULT 1,
    timestamp TIMESTAMPTZ DEFAULT NOW(),
    event_type VARCHAR(50) NOT NULL,
    message   TEXT NOT NULL,
    metadata  JSONB
);

CREATE INDEX idx_exec_log_ticket ON execution_log(ticket_id, timestamp DESC);
CREATE INDEX idx_exec_log_type ON execution_log(event_type);

-- Updated_at triggers
CREATE OR REPLACE FUNCTION update_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_projects_updated_at
    BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER trg_sub_projects_updated_at
    BEFORE UPDATE ON sub_projects FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER trg_specs_updated_at
    BEFORE UPDATE ON specs FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER trg_tickets_updated_at
    BEFORE UPDATE ON tickets FOR EACH ROW EXECUTE FUNCTION update_updated_at();
