---
type: product-spec
date: 2026-03-01
status: draft
tags:
  - hadron
  - skunkwerks
  - ai-agents
  - work-management
  - go
  - react
  - postgresql
related:
  - "[[AI Agent Work Management - Emerging Category Analysis]]"
---

# Hadron - Product Specification

AI Agent Work Management System

SplittingAtom | Skunkwerks
March 2026 | Version 0.1
*DRAFT*

---

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [Core Concepts](#2-core-concepts)
3. [Data Model](#3-data-model)
4. [Spec-Driven Workflow](#4-spec-driven-workflow)
5. [API Design](#5-api-design)
6. [Claude Code Integration](#6-claude-code-integration)
7. [React Frontend](#7-react-frontend)
8. [Architecture](#8-architecture)
9. [Port Allocation & Deployment](#9-port-allocation--deployment)
10. [Implementation Phases](#10-implementation-phases)
11. [Success Metrics](#11-success-metrics)

---

## 1. Executive Summary

### What Hadron Is

Hadron is an AI Agent Work Management system -- Jira reimagined for AI coding agents. It manages the full lifecycle of software work from specification through implementation when the implementer is an AI agent (primarily Claude Code). Traditional issue trackers were designed for human workflows: sprint planning, story points, daily standups. AI agents need something different: machine-readable task specifications, structured acceptance criteria, cost tracking, execution logs, and automated quality gates.

### Why Hadron Exists

Research across 30+ tools in the AI agent work management space ([[AI Agent Work Management - Emerging Category Analysis]]) reveals that no single tool owns the full stack from specification to merge. The dominant pattern is "Issue Assignment" -- assign a ticket to an agent, agent works in a sandboxed environment, produces a PR, human reviews. But the tooling between these steps is fragmented: one tool for tracking, another for orchestration, another for validation. Meanwhile, the industry sees a **67% AI-generated PR rejection rate** because specifications lack sufficient context and acceptance criteria are vague.

Hadron addresses this by making **specs first-class entities**. A spec is not just a ticket description -- it is a living document that captures architecture decisions, constraints, design rationale, and success criteria. When a spec spawns tickets, each ticket inherits that context. When an agent picks up a ticket, it reads the full spec. This dramatically reduces the context gap that causes the high rejection rate.

### Design Principles

1. **Spec-Driven Development**: Specs are the unit of planning. Tickets are the unit of execution. Both are first-class.
2. **API-First**: Every feature accessible via REST API. The UI is a client of the API, not the source of truth.
3. **Agent-Native**: Designed for AI agents as primary consumers. Machine-readable fields, structured acceptance criteria, cost tracking.
4. **Human Oversight**: Humans write specs, approve architecture, review PRs. Agents implement bounded, well-specified tasks.
5. **Standalone**: Zero shared dependencies with other projects. Single binary + PostgreSQL.
6. **Observable**: Every agent action is logged. Cost per ticket. Time per ticket. Success rate per agent.

### Technology Choices

| Component | Technology | Rationale |
|-----------|-----------|-----------|
| Backend | Go | Fast compilation, single binary deployment, excellent concurrency, strong typing |
| API Framework | chi v5 | Lightweight, idiomatic Go, middleware-friendly |
| Database | PostgreSQL 16 | JSONB for flexible fields, proven reliability, rich indexing |
| Frontend | React 18 + TypeScript | Component model, ecosystem, TypeScript for safety |
| UI Framework | Tailwind + shadcn/ui | Consistent design system, rapid development |
| Agent Integration | MCP Server + CLI + REST | Multiple integration paths for different agent capabilities |

---

## 2. Core Concepts

### Concept Hierarchy

```
┌─────────────────────────────────────────────────────────────────────┐
│                           Organization                               │
│                                                                      │
│   ┌──────────────────────────────────────────────────────────────┐  │
│   │                        Project                                │  │
│   │   (repository, API key, settings, members)                    │  │
│   │                                                               │  │
│   │   ┌────────────────────────────────────────────────────────┐ │  │
│   │   │                   Sub-Project                           │ │  │
│   │   │   (module, service, or logical grouping)                │ │  │
│   │   └────────────────────────────────────────────────────────┘ │  │
│   │                                                               │  │
│   │   ┌────────────────────┐    ┌────────────────────────────┐  │  │
│   │   │       Spec         │    │       Spec                  │  │  │
│   │   │  (feature design)  │    │  (architecture decision)    │  │  │
│   │   │                    │    │                             │  │  │
│   │   │  ┌──────────────┐ │    │  ┌──────────────┐          │  │  │
│   │   │  │   Ticket     │ │    │  │   Ticket     │          │  │  │
│   │   │  │   Ticket     │ │    │  │   Ticket     │          │  │  │
│   │   │  │   Ticket     │ │    │  │   Ticket     │          │  │  │
│   │   │  └──────────────┘ │    │  └──────────────┘          │  │  │
│   │   └────────────────────┘    └────────────────────────────┘  │  │
│   │                                                               │  │
│   └──────────────────────────────────────────────────────────────┘  │
│                                                                      │
└─────────────────────────────────────────────────────────────────────┘
```

### Project

A **Project** represents a single codebase or repository. Each project has its own API key for agent authentication, its own configuration, and its own member list.

| Field | Description |
|-------|-------------|
| Name | Human-readable project name |
| Slug | URL-safe identifier (e.g., `catalyst-platform`) |
| Repository | Git repository URL |
| Default Branch | Target branch for PRs (e.g., `main`) |
| API Key | Unique key for agent access (`hdn_proj_...`) |
| Settings | JSONB configuration (labels, custom fields, defaults) |

### Sub-Project

A **Sub-Project** is an optional organizational unit within a project. It might represent a microservice, a module, a frontend app, or any logical grouping. Sub-projects help organize large monorepos or multi-service projects.

### Spec

A **Spec** (specification) is a first-class entity that describes a feature, enhancement, architecture decision, or body of work at a higher level than individual tickets. Specs have their own lifecycle and serve as the authoritative context source for all tickets spawned from them.

| Field | Description |
|-------|-------------|
| Title | Descriptive title |
| Description | Markdown body with full context |
| Goals | Bullet list of what success looks like |
| Architecture | Markdown section with ASCII diagrams, design decisions, constraints |
| Acceptance Criteria | Structured checklist (spec-level, not ticket-level) |
| Status | draft / review / approved / in_progress / complete |
| Author | Who wrote the spec |
| Reviewers | Who should review |
| Approved By | Who approved (with timestamp) |
| Linked Tickets | Tickets spawned from this spec |

### Ticket

A **Ticket** is the atomic unit of work that an agent (or human) executes. Tickets are always concrete, implementable tasks with clear acceptance criteria.

### Ticket Types

| Type | Description | Typical Agent Use |
|------|-------------|-------------------|
| `feature` | New capability or behavior | Implement from spec with tests |
| `enhancement` | Improve existing functionality | Modify existing code, maintain backward compat |
| `optimization` | Performance, efficiency, cleanup | Refactor with benchmarks |
| `bug` | Defect fix | Reproduce, fix, add regression test |

### Ticket Status Workflow

```
                    ┌──────────┐
                    │ backlog  │
                    └────┬─────┘
                         │
                         ▼
                    ┌──────────┐
                    │  ready   │ ◄── Acceptance criteria defined,
                    └────┬─────┘     spec approved (if linked)
                         │
                         ▼
                    ┌──────────┐
            ┌──────│ assigned │ ◄── Agent or human assigned
            │      └────┬─────┘
            │           │
            │           ▼
            │      ┌────────────┐
            │      │in_progress │──────────────┐
            │      └────┬───────┘              │
            │           │                      │
            │           ▼                      ▼
            │      ┌────────────┐        ┌───────────────────┐
            │      │ in_review  │        │     blocked       │
            │      └────┬───────┘        │ (waiting on deps) │
            │           │                └───────────────────┘
            │      ┌────┴────┐
            │      │         │
            │      ▼         ▼
            │  ┌──────┐  ┌───────────────────┐
            │  │ done │  │changes_requested  │
            │  └──────┘  │  (back to agent)  │
            │            └───────────────────┘
            │
            └────► (timeout/failure returns to ready)
```

### API Keys

Each project gets a unique API key with the format:

```
Format:  hdn_proj_{random}_{checksum}
Example: hdn_proj_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6_x7

Components:
- Prefix:   hdn_proj_
- Random:   32 characters (256 bits entropy, URL-safe base64)
- Checksum: 2 character CRC-8 for format validation
```

API keys are stored as bcrypt hashes. The plaintext is shown exactly once at creation time.

---

## 3. Data Model

### Go Structs

```go
// ============================================================================
// CORE ENTITIES
// ============================================================================

package models

import (
    "time"
    "github.com/google/uuid"
)

// Project represents a codebase or repository managed by Hadron.
type Project struct {
    ID            uuid.UUID         `json:"id" db:"id"`
    Name          string            `json:"name" db:"name"`
    Slug          string            `json:"slug" db:"slug"`
    Description   string            `json:"description,omitempty" db:"description"`
    Repository    string            `json:"repository,omitempty" db:"repository"`
    DefaultBranch string            `json:"default_branch" db:"default_branch"`
    KeyPrefix     string            `json:"-" db:"key_prefix"`
    KeyHash       string            `json:"-" db:"key_hash"`
    Settings      *ProjectSettings  `json:"settings,omitempty" db:"settings"`
    CreatedAt     time.Time         `json:"created_at" db:"created_at"`
    UpdatedAt     time.Time         `json:"updated_at" db:"updated_at"`
}

type ProjectSettings struct {
    Labels         []string       `json:"labels,omitempty"`
    DefaultBranch  string         `json:"default_branch,omitempty"`
    AgentDefaults  *AgentDefaults `json:"agent_defaults,omitempty"`
}

type AgentDefaults struct {
    Provider       string `json:"provider,omitempty"`       // e.g., "claude-code"
    MaxAttempts    int    `json:"max_attempts,omitempty"`   // default retry limit
    TimeoutMinutes int    `json:"timeout_minutes,omitempty"`
}

// SubProject is an optional organizational unit within a project.
type SubProject struct {
    ID          uuid.UUID `json:"id" db:"id"`
    ProjectID   uuid.UUID `json:"project_id" db:"project_id"`
    Name        string    `json:"name" db:"name"`
    Slug        string    `json:"slug" db:"slug"`
    Description string    `json:"description,omitempty" db:"description"`
    Path        string    `json:"path,omitempty" db:"path"` // directory path in repo
    CreatedAt   time.Time `json:"created_at" db:"created_at"`
    UpdatedAt   time.Time `json:"updated_at" db:"updated_at"`
}

// ============================================================================
// SPECS
// ============================================================================

type SpecStatus string

const (
    SpecStatusDraft      SpecStatus = "draft"
    SpecStatusReview     SpecStatus = "review"
    SpecStatusApproved   SpecStatus = "approved"
    SpecStatusInProgress SpecStatus = "in_progress"
    SpecStatusComplete   SpecStatus = "complete"
)

// Spec represents a feature specification or design document.
type Spec struct {
    ID                 uuid.UUID            `json:"id" db:"id"`
    ProjectID          uuid.UUID            `json:"project_id" db:"project_id"`
    SubProjectID       *uuid.UUID           `json:"sub_project_id,omitempty" db:"sub_project_id"`
    Title              string               `json:"title" db:"title"`
    Description        string               `json:"description" db:"description"`
    Goals              []string             `json:"goals" db:"goals"`
    Architecture       string               `json:"architecture" db:"architecture"`
    Constraints        []string             `json:"constraints,omitempty" db:"constraints"`
    AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria" db:"acceptance_criteria"`
    Status             SpecStatus           `json:"status" db:"status"`
    Author             string               `json:"author" db:"author"`
    Reviewers          []string             `json:"reviewers,omitempty" db:"reviewers"`
    ApprovedBy         string               `json:"approved_by,omitempty" db:"approved_by"`
    ApprovedAt         *time.Time           `json:"approved_at,omitempty" db:"approved_at"`
    CreatedAt          time.Time            `json:"created_at" db:"created_at"`
    UpdatedAt          time.Time            `json:"updated_at" db:"updated_at"`
}

type AcceptanceCriterion struct {
    ID          string `json:"id"`
    Description string `json:"description"`
    Passed      *bool  `json:"passed,omitempty"` // nil = not evaluated
}

// ============================================================================
// TICKETS
// ============================================================================

type TicketStatus string

const (
    TicketStatusBacklog          TicketStatus = "backlog"
    TicketStatusReady            TicketStatus = "ready"
    TicketStatusAssigned         TicketStatus = "assigned"
    TicketStatusInProgress       TicketStatus = "in_progress"
    TicketStatusInReview         TicketStatus = "in_review"
    TicketStatusDone             TicketStatus = "done"
    TicketStatusBlocked          TicketStatus = "blocked"
    TicketStatusChangesRequested TicketStatus = "changes_requested"
)

type TicketType string

const (
    TicketTypeFeature      TicketType = "feature"
    TicketTypeEnhancement  TicketType = "enhancement"
    TicketTypeOptimization TicketType = "optimization"
    TicketTypeBug          TicketType = "bug"
)

type Priority string

const (
    PriorityCritical Priority = "critical"
    PriorityHigh     Priority = "high"
    PriorityMedium   Priority = "medium"
    PriorityLow      Priority = "low"
)

type Effort string

const (
    EffortTrivial Effort = "trivial"
    EffortSmall   Effort = "small"
    EffortMedium  Effort = "medium"
    EffortLarge   Effort = "large"
    EffortEpic    Effort = "epic"
)

type ReviewStatus string

const (
    ReviewPending  ReviewStatus = "pending"
    ReviewApproved ReviewStatus = "approved"
    ReviewRejected ReviewStatus = "rejected"
)

// Ticket is the atomic unit of work.
type Ticket struct {
    ID           uuid.UUID    `json:"id" db:"id"`
    ProjectID    uuid.UUID    `json:"project_id" db:"project_id"`
    SubProjectID *uuid.UUID   `json:"sub_project_id,omitempty" db:"sub_project_id"`
    SpecID       *uuid.UUID   `json:"spec_id,omitempty" db:"spec_id"`
    ParentID     *uuid.UUID   `json:"parent_ticket_id,omitempty" db:"parent_ticket_id"`

    // Core fields (human-provided)
    Title              string               `json:"title" db:"title"`
    Description        string               `json:"description" db:"description"`
    AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria" db:"acceptance_criteria"`
    TicketType         TicketType            `json:"ticket_type" db:"ticket_type"`
    Priority           Priority              `json:"priority" db:"priority"`
    Effort             Effort                `json:"effort,omitempty" db:"effort"`
    Labels             []string              `json:"labels,omitempty" db:"labels"`

    // Git integration
    GitIssueURL    string `json:"git_issue_url,omitempty" db:"git_issue_url"`
    Branch         string `json:"branch,omitempty" db:"branch"`
    PullRequestURL string `json:"pull_request_url,omitempty" db:"pull_request_url"`
    TargetBranch   string `json:"target_branch,omitempty" db:"target_branch"`
    Repository     string `json:"repository,omitempty" db:"repository"`

    // Agent execution
    Status        TicketStatus `json:"status" db:"status"`
    AssignedTo    string       `json:"assigned_to,omitempty" db:"assigned_to"`
    AgentProvider string       `json:"agent_provider,omitempty" db:"agent_provider"`
    StartedAt     *time.Time   `json:"started_at,omitempty" db:"started_at"`
    CompletedAt   *time.Time   `json:"completed_at,omitempty" db:"completed_at"`
    AgentNotes    string       `json:"agent_notes,omitempty" db:"agent_notes"`
    Attempts      int          `json:"attempts" db:"attempts"`
    Cost          *AgentCost   `json:"cost,omitempty" db:"cost"`

    // Quality
    CriteriaResults []CriterionResult `json:"criteria_results,omitempty" db:"criteria_results"`
    TestsPassed     *bool             `json:"tests_passed,omitempty" db:"tests_passed"`
    ReviewStatus    ReviewStatus      `json:"review_status,omitempty" db:"review_status"`
    Reviewer        string            `json:"reviewer,omitempty" db:"reviewer"`
    ReviewNotes     string            `json:"review_notes,omitempty" db:"review_notes"`

    // Relationships (populated on read, not stored directly)
    Blocks    []uuid.UUID `json:"blocks,omitempty" db:"-"`
    BlockedBy []uuid.UUID `json:"blocked_by,omitempty" db:"-"`

    // Timestamps
    CreatedAt time.Time `json:"created_at" db:"created_at"`
    UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

type AgentCost struct {
    TokensIn  int64   `json:"tokens_in"`
    TokensOut int64   `json:"tokens_out"`
    Dollars   float64 `json:"dollars"`
    Model     string  `json:"model,omitempty"`
}

type CriterionResult struct {
    CriterionID string `json:"criterion_id"`
    Passed      bool   `json:"passed"`
    Notes       string `json:"notes,omitempty"`
}

// ============================================================================
// EXECUTION LOG
// ============================================================================

type ExecutionLogEntry struct {
    ID        uuid.UUID `json:"id" db:"id"`
    TicketID  uuid.UUID `json:"ticket_id" db:"ticket_id"`
    Attempt   int       `json:"attempt" db:"attempt"`
    Timestamp time.Time `json:"timestamp" db:"timestamp"`
    EventType string    `json:"event_type" db:"event_type"` // started, progress, thought, error, completed
    Message   string    `json:"message" db:"message"`
    Metadata  any       `json:"metadata,omitempty" db:"metadata"` // JSONB
}
```

### PostgreSQL DDL

```sql
-- ============================================================================
-- HADRON DATABASE SCHEMA
-- PostgreSQL 16+ on port 18880
-- ============================================================================

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- ============================================================================
-- PROJECTS
-- ============================================================================

CREATE TABLE projects (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name           VARCHAR(255) NOT NULL,
    slug           VARCHAR(100) NOT NULL UNIQUE,
    description    TEXT,
    repository     VARCHAR(500),
    default_branch VARCHAR(100) DEFAULT 'main',
    key_prefix     VARCHAR(30) NOT NULL UNIQUE,  -- first 8 chars of key for lookup
    key_hash       VARCHAR(255) NOT NULL,         -- bcrypt hash of full key
    settings       JSONB DEFAULT '{}',
    created_at     TIMESTAMPTZ DEFAULT NOW(),
    updated_at     TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_projects_slug ON projects(slug);

-- ============================================================================
-- SUB-PROJECTS
-- ============================================================================

CREATE TABLE sub_projects (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        VARCHAR(255) NOT NULL,
    slug        VARCHAR(100) NOT NULL,
    description TEXT,
    path        VARCHAR(500),  -- directory path in repo
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW(),

    UNIQUE(project_id, slug)
);

CREATE INDEX idx_sub_projects_project ON sub_projects(project_id);

-- ============================================================================
-- SPECS
-- ============================================================================

CREATE TYPE spec_status AS ENUM (
    'draft', 'review', 'approved', 'in_progress', 'complete'
);

CREATE TABLE specs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sub_project_id     UUID REFERENCES sub_projects(id) ON DELETE SET NULL,
    title              VARCHAR(500) NOT NULL,
    description        TEXT NOT NULL,                -- Markdown
    goals              JSONB DEFAULT '[]',           -- string array
    architecture       TEXT,                         -- Markdown
    constraints        JSONB DEFAULT '[]',           -- string array
    acceptance_criteria JSONB DEFAULT '[]',          -- AcceptanceCriterion array
    status             spec_status NOT NULL DEFAULT 'draft',
    author             VARCHAR(255) NOT NULL,
    reviewers          JSONB DEFAULT '[]',           -- string array
    approved_by        VARCHAR(255),
    approved_at        TIMESTAMPTZ,
    created_at         TIMESTAMPTZ DEFAULT NOW(),
    updated_at         TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_specs_project ON specs(project_id);
CREATE INDEX idx_specs_status ON specs(status);
CREATE INDEX idx_specs_sub_project ON specs(sub_project_id) WHERE sub_project_id IS NOT NULL;

-- ============================================================================
-- TICKETS
-- ============================================================================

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

    -- Core fields
    title              VARCHAR(500) NOT NULL,
    description        TEXT NOT NULL,
    acceptance_criteria JSONB DEFAULT '[]',
    ticket_type        ticket_type NOT NULL DEFAULT 'feature',
    priority           priority_level NOT NULL DEFAULT 'medium',
    effort             effort_level,
    labels             JSONB DEFAULT '[]',

    -- Git integration
    git_issue_url    VARCHAR(500),
    branch           VARCHAR(255),
    pull_request_url VARCHAR(500),
    target_branch    VARCHAR(100),
    repository       VARCHAR(500),

    -- Agent execution
    status         ticket_status NOT NULL DEFAULT 'backlog',
    assigned_to    VARCHAR(255),
    agent_provider VARCHAR(100),
    started_at     TIMESTAMPTZ,
    completed_at   TIMESTAMPTZ,
    agent_notes    TEXT,
    attempts       INTEGER DEFAULT 0,
    cost           JSONB,          -- AgentCost object

    -- Quality
    criteria_results JSONB DEFAULT '[]',
    tests_passed     BOOLEAN,
    review_status    review_status DEFAULT 'pending',
    reviewer         VARCHAR(255),
    review_notes     TEXT,

    -- Timestamps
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

-- ============================================================================
-- TICKET DEPENDENCIES (blocks / blocked_by)
-- ============================================================================

CREATE TABLE ticket_dependencies (
    blocker_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    blocked_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    PRIMARY KEY (blocker_id, blocked_id),
    CONSTRAINT no_self_block CHECK (blocker_id != blocked_id)
);

CREATE INDEX idx_deps_blocker ON ticket_dependencies(blocker_id);
CREATE INDEX idx_deps_blocked ON ticket_dependencies(blocked_id);

-- ============================================================================
-- EXECUTION LOG
-- ============================================================================

CREATE TABLE execution_log (
    id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    attempt   INTEGER NOT NULL DEFAULT 1,
    timestamp TIMESTAMPTZ DEFAULT NOW(),
    event_type VARCHAR(50) NOT NULL,  -- started, progress, thought, error, completed
    message   TEXT NOT NULL,
    metadata  JSONB
);

CREATE INDEX idx_exec_log_ticket ON execution_log(ticket_id, timestamp DESC);
CREATE INDEX idx_exec_log_type ON execution_log(event_type);

-- ============================================================================
-- UPDATED_AT TRIGGER
-- ============================================================================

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
```

---

## 4. Spec-Driven Workflow

### Lifecycle

```
                          ┌─────────────────────────────────────┐
                          │         SPEC LIFECYCLE               │
                          └─────────────────────────────────────┘

  Author writes spec          Team reviews           PM/lead approves
        │                         │                       │
        ▼                         ▼                       ▼
   ┌─────────┐            ┌────────────┐          ┌─────────────┐
   │  draft   │───────────▶│   review   │─────────▶│  approved   │
   └─────────┘            └────────────┘          └──────┬──────┘
                                │                        │
                                │ (rejected)             │ Spawn tickets
                                ▼                        │ (manual or agent-assisted)
                           ┌─────────┐                   │
                           │  draft   │ ◄── revise       ▼
                           └─────────┘            ┌─────────────┐
                                                  │ in_progress │
                                                  │             │
                                                  │ Tickets are │
                                                  │ being worked│
                                                  └──────┬──────┘
                                                         │
                                                         │ All tickets done
                                                         ▼
                                                  ┌─────────────┐
                                                  │  complete   │
                                                  └─────────────┘
```

### How Specs Spawn Tickets

When a spec reaches `approved` status, tickets can be created in two ways:

**Manual Decomposition**: A human reads the spec and creates tickets, linking each to the spec via `spec_id`. Each ticket inherits the project and optionally the sub-project from the spec.

**Agent-Assisted Decomposition**: An agent reads the spec content and proposes a set of tickets. The API endpoint `POST /projects/{slug}/specs/{id}/decompose` returns suggested tickets that a human can review, modify, and approve before creation.

### How Agents Consume Specs

When an agent picks up a ticket that has a `spec_id`, it should:

1. **Read the spec**: `GET /projects/{slug}/specs/{spec_id}` -- returns the full spec including architecture, constraints, goals, and acceptance criteria.
2. **Read sibling tickets**: `GET /projects/{slug}/specs/{spec_id}/tickets` -- returns all tickets linked to this spec, showing what has been done, what is in progress, and what remains. This prevents duplicate work and reveals dependencies.
3. **Read the ticket**: `GET /projects/{slug}/tickets/{id}` -- returns the specific ticket with its acceptance criteria, effort estimate, and any agent notes from previous attempts.

This three-level context (spec > sibling tickets > this ticket) gives the agent far more context than a standalone ticket description.

### Spec Content Structure

A well-formed spec uses this structure in the `description` and `architecture` fields:

```markdown
## Overview
What this feature is and why it matters.

## Goals
- Goal 1: ...
- Goal 2: ...

## Architecture

### Design
[ASCII diagrams, data flow, component interaction]

### Constraints
- Must maintain backward compatibility with...
- Must not exceed...
- Must integrate with...

### Decisions Made
| Decision | Rationale |
|----------|-----------|
| Use X over Y | Because... |

## Acceptance Criteria
1. [ ] When X happens, Y should result
2. [ ] Performance: response under 200ms for...
3. [ ] Tests: unit tests for all new functions
```

---

## 5. API Design

### Authentication

All API requests require a project API key in the `X-API-Key` header:

```
X-API-Key: hdn_proj_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6_x7
```

The API key scopes all operations to the associated project. An agent cannot access tickets from a different project.

### Base URL

```
http://localhost:18881/api/v1
```

### Response Format

All responses follow a consistent envelope:

```json
{
    "data": { ... },
    "meta": {
        "request_id": "req_abc123",
        "timestamp": "2026-03-01T12:00:00Z"
    }
}
```

Error responses:

```json
{
    "error": {
        "code": "NOT_FOUND",
        "message": "Ticket not found",
        "details": {}
    },
    "meta": {
        "request_id": "req_abc123",
        "timestamp": "2026-03-01T12:00:00Z"
    }
}
```

### Endpoints

#### Project Management

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/projects` | Create project (returns API key once) |
| GET | `/projects` | List all projects |
| GET | `/projects/{slug}` | Get project details |
| PATCH | `/projects/{slug}` | Update project |
| POST | `/projects/{slug}/rotate-key` | Rotate API key |
| DELETE | `/projects/{slug}` | Archive project |

#### Sub-Projects

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/projects/{slug}/sub-projects` | Create sub-project |
| GET | `/projects/{slug}/sub-projects` | List sub-projects |
| GET | `/projects/{slug}/sub-projects/{sub_slug}` | Get sub-project |
| PATCH | `/projects/{slug}/sub-projects/{sub_slug}` | Update sub-project |
| DELETE | `/projects/{slug}/sub-projects/{sub_slug}` | Delete sub-project |

#### Specs

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/projects/{slug}/specs` | Create spec |
| GET | `/projects/{slug}/specs` | List specs (filterable by status) |
| GET | `/projects/{slug}/specs/{id}` | Get spec with full content |
| PATCH | `/projects/{slug}/specs/{id}` | Update spec |
| POST | `/projects/{slug}/specs/{id}/transition` | Change spec status |
| GET | `/projects/{slug}/specs/{id}/tickets` | List tickets linked to spec |
| POST | `/projects/{slug}/specs/{id}/decompose` | Agent-assisted ticket decomposition |
| DELETE | `/projects/{slug}/specs/{id}` | Archive spec |

#### Tickets

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/projects/{slug}/tickets` | Create ticket |
| GET | `/projects/{slug}/tickets` | List tickets (filterable) |
| GET | `/projects/{slug}/tickets/{id}` | Get ticket with full detail |
| PATCH | `/projects/{slug}/tickets/{id}` | Update ticket fields |
| POST | `/projects/{slug}/tickets/{id}/transition` | Change ticket status |
| DELETE | `/projects/{slug}/tickets/{id}` | Archive ticket |

#### Agent-Specific Endpoints

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/projects/{slug}/tickets/next` | Get next ready ticket for agent |
| POST | `/projects/{slug}/tickets/{id}/claim` | Agent claims a ticket |
| POST | `/projects/{slug}/tickets/{id}/notes` | Agent posts execution notes |
| POST | `/projects/{slug}/tickets/{id}/cost` | Agent reports cost |
| POST | `/projects/{slug}/tickets/{id}/criteria/{cid}` | Agent reports criterion pass/fail |
| POST | `/projects/{slug}/tickets/{id}/complete` | Agent marks ticket complete |

#### Execution Log

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/projects/{slug}/tickets/{id}/log` | Get execution log for ticket |
| POST | `/projects/{slug}/tickets/{id}/log` | Append log entry |

#### Analytics

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | `/projects/{slug}/analytics/overview` | Project overview stats |
| GET | `/projects/{slug}/analytics/agents` | Agent performance stats |
| GET | `/projects/{slug}/analytics/costs` | Cost breakdown |
| GET | `/projects/{slug}/analytics/velocity` | Ticket velocity over time |

### Request/Response Examples

**Create a Ticket:**

```bash
POST /api/v1/projects/catalyst-platform/tickets
X-API-Key: hdn_proj_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6_x7
Content-Type: application/json
```

```json
{
    "title": "Add pagination to /api/tables endpoint",
    "description": "The /api/tables endpoint currently returns all tables without pagination. Add cursor-based pagination with configurable page size.",
    "acceptance_criteria": [
        {"id": "ac-1", "description": "GET /api/tables accepts ?page=N&per_page=N"},
        {"id": "ac-2", "description": "Response includes pagination metadata (total, page, per_page, pages)"},
        {"id": "ac-3", "description": "Default page size is 50, max is 200"},
        {"id": "ac-4", "description": "Unit tests cover pagination edge cases (empty, last page, over max)"}
    ],
    "ticket_type": "enhancement",
    "priority": "medium",
    "effort": "small",
    "spec_id": "550e8400-e29b-41d4-a716-446655440000",
    "labels": ["api", "pagination"]
}
```

**Response:**

```json
{
    "data": {
        "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
        "project_id": "...",
        "title": "Add pagination to /api/tables endpoint",
        "status": "backlog",
        "ticket_type": "enhancement",
        "priority": "medium",
        "effort": "small",
        "acceptance_criteria": [
            {"id": "ac-1", "description": "GET /api/tables accepts ?page=N&per_page=N", "passed": null},
            {"id": "ac-2", "description": "Response includes pagination metadata", "passed": null},
            {"id": "ac-3", "description": "Default page size is 50, max is 200", "passed": null},
            {"id": "ac-4", "description": "Unit tests cover pagination edge cases", "passed": null}
        ],
        "attempts": 0,
        "created_at": "2026-03-01T12:00:00Z",
        "updated_at": "2026-03-01T12:00:00Z"
    },
    "meta": {"request_id": "req_abc123", "timestamp": "2026-03-01T12:00:00Z"}
}
```

**Agent Claims a Ticket:**

```bash
POST /api/v1/projects/catalyst-platform/tickets/7c9e6679.../claim
X-API-Key: hdn_proj_...
Content-Type: application/json
```

```json
{
    "agent_id": "claude-code-session-abc",
    "agent_provider": "claude-code"
}
```

**Agent Reports Cost:**

```bash
POST /api/v1/projects/catalyst-platform/tickets/7c9e6679.../cost
X-API-Key: hdn_proj_...
Content-Type: application/json
```

```json
{
    "tokens_in": 45000,
    "tokens_out": 12000,
    "dollars": 0.87,
    "model": "claude-sonnet-4-20250514"
}
```

**Agent Reports Criterion Result:**

```bash
POST /api/v1/projects/catalyst-platform/tickets/7c9e6679.../criteria/ac-1
X-API-Key: hdn_proj_...
Content-Type: application/json
```

```json
{
    "passed": true,
    "notes": "Implemented page and per_page query params with validation"
}
```

**Get Next Ready Ticket:**

```bash
GET /api/v1/projects/catalyst-platform/tickets/next?type=enhancement&priority=high
X-API-Key: hdn_proj_...
```

Returns the highest-priority ticket in `ready` status, optionally filtered by type.

**Query Filters for Ticket List:**

```
GET /api/v1/projects/catalyst-platform/tickets?
    status=ready,assigned&
    ticket_type=feature,bug&
    priority=critical,high&
    spec_id=550e8400...&
    assigned_to=claude-code&
    labels=api&
    sort=priority&
    order=desc&
    page=1&
    per_page=50
```

---

## 6. Claude Code Integration

### Integration Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                          Claude Code Session                                 │
│                                                                              │
│  ┌──────────────────┐  ┌──────────────────┐  ┌──────────────────────────┐  │
│  │  CLAUDE.md        │  │  MCP Server      │  │  hadron CLI              │  │
│  │  (conventions)    │  │  (tool calls)    │  │  (shell commands)        │  │
│  │                   │  │                   │  │                          │  │
│  │  - Project slug   │  │  - hadron_claim  │  │  $ hadron next           │  │
│  │  - Ticket format  │  │  - hadron_status │  │  $ hadron claim <id>     │  │
│  │  - Spec reading   │  │  - hadron_note   │  │  $ hadron spec <id>      │  │
│  │  - Completion     │  │  - hadron_cost   │  │  $ hadron done <id>      │  │
│  │    workflow        │  │  - hadron_done   │  │  $ hadron log <msg>      │  │
│  └──────────────────┘  └────────┬─────────┘  └────────────┬─────────────┘  │
│                                  │                          │                │
└──────────────────────────────────┼──────────────────────────┼────────────────┘
                                   │                          │
                                   └────────────┬─────────────┘
                                                │
                                                ▼
                                   ┌──────────────────────┐
                                   │  Hadron API Server   │
                                   │  :18881              │
                                   │                      │
                                   │  REST API            │
                                   │  (authenticated via  │
                                   │   project API key)   │
                                   └──────────────────────┘
```

### Integration Path 1: MCP Server

The primary integration for Claude Code is an MCP server that exposes Hadron operations as tools Claude Code can call natively.

**MCP Server Configuration** (`.claude/mcp.json`):

```json
{
    "mcpServers": {
        "hadron": {
            "command": "hadron",
            "args": ["mcp-server"],
            "env": {
                "HADRON_API_URL": "http://localhost:18881",
                "HADRON_API_KEY": "hdn_proj_..."
            }
        }
    }
}
```

**MCP Tools Exposed:**

| Tool | Description | Parameters |
|------|-------------|------------|
| `hadron_list_tickets` | List tickets with filters | status, type, priority, spec_id |
| `hadron_next_ticket` | Get next ready ticket | type (optional), priority (optional) |
| `hadron_get_ticket` | Get full ticket details | ticket_id |
| `hadron_get_spec` | Get spec with full content | spec_id |
| `hadron_claim_ticket` | Claim a ticket and set to in_progress | ticket_id |
| `hadron_update_status` | Update ticket status | ticket_id, status |
| `hadron_post_notes` | Post agent notes to ticket | ticket_id, notes (markdown) |
| `hadron_report_cost` | Report token usage and cost | ticket_id, tokens_in, tokens_out, dollars, model |
| `hadron_report_criterion` | Report pass/fail on acceptance criterion | ticket_id, criterion_id, passed, notes |
| `hadron_complete_ticket` | Mark ticket as done with summary | ticket_id, summary, branch, pr_url |
| `hadron_log` | Append execution log entry | ticket_id, event_type, message |

### Integration Path 2: CLI Tool

The `hadron` binary doubles as both the API server and a CLI client. This allows shell-based interaction for agents that prefer command execution.

```bash
# Configure
export HADRON_API_URL=http://localhost:18881
export HADRON_API_KEY=hdn_proj_...

# Get next ticket
hadron next --type=feature --priority=high

# Claim a ticket
hadron claim 7c9e6679-7425-40de-944b-e07fc1f90ae7

# Read the linked spec
hadron spec 550e8400-e29b-41d4-a716-446655440000

# Post progress notes
hadron note 7c9e6679... "Implemented pagination. Working on tests."

# Report a criterion passed
hadron criterion 7c9e6679... ac-1 pass "Query params working"

# Report cost
hadron cost 7c9e6679... --tokens-in=45000 --tokens-out=12000 --dollars=0.87

# Mark complete
hadron done 7c9e6679... --branch=feat/pagination --pr="https://github.com/..."

# Append log entry
hadron log 7c9e6679... "Running test suite -- 42 tests passed, 0 failed"
```

### Integration Path 3: CLAUDE.md Conventions

The project's `CLAUDE.md` file instructs Claude Code how to interact with Hadron:

```markdown
## Hadron Integration

This project uses Hadron for work management. The Hadron MCP server is configured.

### Workflow
1. At session start, check for assigned tickets: use `hadron_list_tickets` with status=assigned
2. If no assigned tickets, get next ready ticket: use `hadron_next_ticket`
3. Before starting work, read the linked spec: use `hadron_get_spec`
4. Claim the ticket: use `hadron_claim_ticket`
5. Post progress notes as you work: use `hadron_post_notes`
6. Report each acceptance criterion as you verify it: use `hadron_report_criterion`
7. When done, mark complete with branch and PR: use `hadron_complete_ticket`
8. Always report cost at the end: use `hadron_report_cost`

### Ticket Format
- Read the full ticket description and all acceptance criteria before coding
- Each acceptance criterion must be individually verified and reported
- Agent notes should include: approach taken, files modified, decisions made
- If blocked, update status to blocked with a note explaining why
```

### Agent Workflow Sequence

```
┌───────────────┐     ┌─────────────────┐     ┌──────────────────────┐
│  Agent Start  │     │  Hadron API     │     │  Git Repository      │
└───────┬───────┘     └────────┬────────┘     └──────────┬───────────┘
        │                      │                          │
        │  GET /tickets/next   │                          │
        │─────────────────────▶│                          │
        │  {ticket + spec_id}  │                          │
        │◀─────────────────────│                          │
        │                      │                          │
        │  GET /specs/{id}     │                          │
        │─────────────────────▶│                          │
        │  {full spec context} │                          │
        │◀─────────────────────│                          │
        │                      │                          │
        │  POST /tickets/claim │                          │
        │─────────────────────▶│                          │
        │  {status: assigned}  │                          │
        │◀─────────────────────│                          │
        │                      │                          │
        │  git checkout -b feature/...                    │
        │─────────────────────────────────────────────────▶│
        │                      │                          │
        │  [writes code, runs tests]                      │
        │                      │                          │
        │  POST /tickets/log   │                          │
        │─────────────────────▶│                          │
        │                      │                          │
        │  POST /criteria/ac-1 │                          │
        │─────────────────────▶│  {passed: true}          │
        │                      │                          │
        │  POST /criteria/ac-2 │                          │
        │─────────────────────▶│  {passed: true}          │
        │                      │                          │
        │  git push origin feature/...                    │
        │─────────────────────────────────────────────────▶│
        │                      │                          │
        │  POST /tickets/complete                         │
        │─────────────────────▶│                          │
        │  {branch, pr_url}    │                          │
        │                      │                          │
        │  POST /tickets/cost  │                          │
        │─────────────────────▶│                          │
        │  {tokens, dollars}   │                          │
        │◀─────────────────────│                          │
        │                      │                          │
```

---

## 7. React Frontend

### Key Views

```
┌─────────────────────────────────────────────────────────────────────────┐
│  Hadron                                                    [Settings]   │
│  ┌───────────────────────────────────────────────────────────────────┐ │
│  │  [Projects ▼]  Dashboard  Specs  Board  Activity  Analytics       │ │
│  └───────────────────────────────────────────────────────────────────┘ │
│                                                                         │
│  ┌─────────────────────────────────────────────────────────────────┐   │
│  │                     CONTENT AREA                                 │   │
│  │                     (varies by selected tab)                     │   │
│  └─────────────────────────────────────────────────────────────────┘   │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### View 1: Project Dashboard

```
┌─────────────────────────────────────────────────────────────────────────┐
│  Dashboard: Catalyst Platform                                           │
│                                                                         │
│  ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────────┐│
│  │ Tickets  │ │   Specs  │ │  Active  │ │  Total   │ │  Spend       ││
│  │ Open: 24 │ │ Active: 3│ │ Agents: 2│ │ Cost:$47 │ │  This Week   ││
│  │ Done: 156│ │ Draft: 5 │ │          │ │          │ │  $12.40      ││
│  └──────────┘ └──────────┘ └──────────┘ └──────────┘ └──────────────┘│
│                                                                         │
│  ┌──────────────────────────────┐  ┌────────────────────────────────┐  │
│  │  Ticket Velocity (30 days)   │  │  Agent Activity Feed           │  │
│  │  ┌──────────────────────┐   │  │                                │  │
│  │  │  [sparkline chart]   │   │  │  12:04  claude-code claimed    │  │
│  │  │  Avg: 3.2 tickets/day│   │  │         ticket HDN-47          │  │
│  │  └──────────────────────┘   │  │  12:01  claude-code completed  │  │
│  │                              │  │         ticket HDN-45 ($0.87)  │  │
│  └──────────────────────────────┘  │  11:45  Spec "API Pagination" │  │
│                                     │         approved by Chris     │  │
│  ┌──────────────────────────────┐  │  11:30  claude-code criterion │  │
│  │  Cost by Ticket Type         │  │         ac-2 PASSED on HDN-45 │  │
│  │  feature: $28.40             │  └────────────────────────────────┘  │
│  │  bug: $12.10                 │                                      │
│  │  enhancement: $6.50          │                                      │
│  └──────────────────────────────┘                                      │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### View 2: Spec Editor

Split-pane editor: Markdown editor (CodeMirror) on the left, live preview on the right.

```
┌─────────────────────────────────────────────────────────────────────────┐
│  Spec: API Pagination Strategy         [draft] [Review] [Approve]       │
│                                                                         │
│  ┌────────────────────────────┬────────────────────────────────────┐   │
│  │  EDITOR (Markdown)         │  PREVIEW                           │   │
│  │                            │                                    │   │
│  │  ## Overview               │  Overview                          │   │
│  │  Add pagination to all     │  Add pagination to all list        │   │
│  │  list endpoints...         │  endpoints...                      │   │
│  │                            │                                    │   │
│  │  ## Architecture           │  Architecture                      │   │
│  │  ```                       │  ┌──────┐  ┌──────┐              │   │
│  │  [diagram]                 │  │Client│─▶│ API  │              │   │
│  │  ```                       │  └──────┘  └──────┘              │   │
│  │                            │                                    │   │
│  │  ## Acceptance Criteria    │  Acceptance Criteria                │   │
│  │  - [ ] Page param works    │  □ Page param works                │   │
│  │  - [ ] Metadata in resp    │  □ Metadata in response            │   │
│  └────────────────────────────┴────────────────────────────────────┘   │
│                                                                         │
│  ┌─────────────────────────────────────────────────────────────────┐   │
│  │  Linked Tickets (3)   |  [+ Create Ticket]  [Decompose with AI]│   │
│  │  HDN-45  Add pagination to /tables    enhancement  done  $0.87 │   │
│  │  HDN-47  Add pagination to /queries   enhancement  assigned     │   │
│  │  HDN-48  Pagination component (UI)    feature      ready        │   │
│  └─────────────────────────────────────────────────────────────────┘   │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### View 3: Ticket Board (Kanban)

Columns match the ticket status workflow. Cards show type badge, priority, and agent assignment.

```
┌─────────────────────────────────────────────────────────────────────────┐
│  Board: Catalyst Platform    [Filter: All ▼]  [Group: None ▼]          │
│                                                                         │
│  Backlog(8)  Ready(5)  Assigned(2)  In Progress(2)  Review(1)  Done    │
│  ┌────────┐  ┌────────┐  ┌────────┐  ┌────────────┐  ┌────────┐      │
│  │HDN-52  │  │HDN-48  │  │HDN-47  │  │HDN-46      │  │HDN-44  │      │
│  │feat    │  │feat    │  │enhance │  │bug          │  │enhance │      │
│  │●●●○ hi │  │●●○○ med│  │●●○○ med│  │●●●● crit   │  │●○○○ low│      │
│  │        │  │        │  │claude- │  │claude-code  │  │        │      │
│  │        │  │        │  │code    │  │$0.32 so far │  │awaiting│      │
│  └────────┘  └────────┘  └────────┘  └────────────┘  │review  │      │
│  ┌────────┐  ┌────────┐                               └────────┘      │
│  │HDN-51  │  │HDN-49  │                                               │
│  │opt     │  │bug     │                                               │
│  │●○○○ low│  │●●●○ hi │                                               │
│  └────────┘  └────────┘                                               │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### View 4: Ticket Detail

Full ticket view with all fields, acceptance criteria with pass/fail, execution log, and cost.

```
┌─────────────────────────────────────────────────────────────────────────┐
│  HDN-46: Fix null pointer in catalog refresh       [bug] [critical]     │
│  Status: in_progress  |  Agent: claude-code  |  Attempt: 1             │
│  Spec: [[Catalog Reliability Improvements]]   |  Cost: $0.32           │
│                                                                         │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  Description                                                      │  │
│  │  When catalog refresh runs on an empty namespace, the system      │  │
│  │  panics with a nil pointer dereference at catalog.go:247...       │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                                                                         │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  Acceptance Criteria                                              │  │
│  │  ✅ ac-1: Null check added before namespace iteration            │  │
│  │  ⬜ ac-2: Regression test for empty namespace case               │  │
│  │  ⬜ ac-3: No other nil dereference paths in catalog.go           │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                                                                         │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  Agent Notes                                                      │  │
│  │  Found the issue at catalog.go:247. The `namespaces` slice is    │  │
│  │  nil when the catalog has no namespaces. Added nil check and      │  │
│  │  early return. Working on regression test now.                    │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                                                                         │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  Execution Log                                                    │  │
│  │  12:04:32  started    Agent claimed ticket                        │  │
│  │  12:04:45  thought    Reading spec for context...                 │  │
│  │  12:05:12  progress   Found nil dereference at catalog.go:247     │  │
│  │  12:06:01  progress   Added nil check, criterion ac-1 passed      │  │
│  │  12:06:30  progress   Writing regression test...                  │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                                                                         │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │  Git     Branch: fix/catalog-nil-ptr                              │  │
│  │          PR: (not yet created)                                    │  │
│  │          Target: main                                             │  │
│  └──────────────────────────────────────────────────────────────────┘  │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### View 5: Agent Activity Feed

Real-time feed of all agent actions across the project. Filterable by agent, ticket, and event type.

### View 6: Analytics Dashboard

| Chart | Description |
|-------|-------------|
| Ticket Velocity | Line chart: tickets completed per day/week |
| Cost Over Time | Stacked area: cost per ticket type over time |
| Agent Performance | Table: success rate, avg cost, avg time per agent |
| Spec Progress | Progress bars: % tickets done per active spec |
| Acceptance Rate | Ratio: tickets done on first attempt vs requiring changes |
| Cost Distribution | Histogram: cost per ticket distribution |
| Effort Accuracy | Scatter: estimated effort vs actual cost/time |

### React Component Architecture

```
src/
├── app/
│   ├── layout.tsx                # Root layout, navigation
│   ├── projects/
│   │   ├── page.tsx              # Project list
│   │   └── [slug]/
│   │       ├── layout.tsx        # Project layout with tabs
│   │       ├── page.tsx          # Dashboard
│   │       ├── specs/
│   │       │   ├── page.tsx      # Spec list
│   │       │   ├── new/page.tsx  # Create spec
│   │       │   └── [id]/page.tsx # Spec detail/editor
│   │       ├── board/page.tsx    # Kanban board
│   │       ├── tickets/
│   │       │   └── [id]/page.tsx # Ticket detail
│   │       ├── activity/page.tsx # Agent activity feed
│   │       └── analytics/page.tsx# Analytics dashboard
├── components/
│   ├── specs/
│   │   ├── spec-editor.tsx       # Split-pane Markdown editor
│   │   ├── spec-status-badge.tsx
│   │   └── spec-ticket-list.tsx
│   ├── tickets/
│   │   ├── ticket-card.tsx       # Kanban card
│   │   ├── ticket-detail.tsx     # Full ticket view
│   │   ├── ticket-form.tsx       # Create/edit form
│   │   ├── criteria-checklist.tsx# Acceptance criteria with status
│   │   └── execution-log.tsx     # Scrolling log viewer
│   ├── board/
│   │   ├── kanban-board.tsx      # DnD Kanban
│   │   └── kanban-column.tsx
│   ├── activity/
│   │   └── activity-feed.tsx     # Real-time feed
│   ├── analytics/
│   │   ├── velocity-chart.tsx
│   │   ├── cost-chart.tsx
│   │   └── agent-table.tsx
│   └── shared/
│       ├── markdown-editor.tsx   # CodeMirror wrapper
│       ├── markdown-preview.tsx
│       ├── status-badge.tsx
│       ├── priority-indicator.tsx
│       └── cost-display.tsx
├── lib/
│   ├── api.ts                    # API client
│   └── types.ts                  # TypeScript types matching Go structs
└── hooks/
    ├── use-tickets.ts            # Ticket CRUD hooks
    ├── use-specs.ts              # Spec CRUD hooks
    └── use-activity.ts           # Real-time activity subscription
```

---

## 8. Architecture

### System Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                              AI AGENTS                                       │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐                      │
│  │ Claude Code  │  │  Codex       │  │  Other Agent │                      │
│  │              │  │              │  │              │                      │
│  │ MCP Server   │  │ REST API     │  │ REST API     │                      │
│  │ CLI Tool     │  │ CLI Tool     │  │              │                      │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘                      │
│         │                 │                 │                                │
└─────────┼─────────────────┼─────────────────┼────────────────────────────────┘
          │                 │                 │
          └─────────────────┼─────────────────┘
                            │
                     X-API-Key auth
                            │
                            ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                         HADRON APPLICATION                                   │
│                                                                              │
│  ┌───────────────────────────────────────────────────────────────────────┐  │
│  │                    Go API Server (:18881)                              │  │
│  │                                                                       │  │
│  │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐               │  │
│  │  │  chi Router  │  │  Middleware   │  │  Static File │               │  │
│  │  │              │  │              │  │  Server      │               │  │
│  │  │  /api/v1/*   │  │  - Auth      │  │  (React SPA │               │  │
│  │  │              │  │  - Logging   │  │   in prod)   │               │  │
│  │  │              │  │  - CORS      │  │              │               │  │
│  │  │              │  │  - RequestID │  │              │               │  │
│  │  └──────┬───────┘  └──────────────┘  └──────────────┘               │  │
│  │         │                                                             │  │
│  │  ┌──────┴───────────────────────────────────────────────────────┐    │  │
│  │  │                    Service Layer                              │    │  │
│  │  │  ┌────────────┐  ┌────────────┐  ┌────────────┐            │    │  │
│  │  │  │  Project   │  │   Spec     │  │   Ticket   │            │    │  │
│  │  │  │  Service   │  │  Service   │  │  Service   │            │    │  │
│  │  │  └────────────┘  └────────────┘  └────────────┘            │    │  │
│  │  │  ┌────────────┐  ┌────────────┐  ┌────────────┐            │    │  │
│  │  │  │ Analytics  │  │   Agent    │  │  Execution │            │    │  │
│  │  │  │  Service   │  │  Service   │  │  Log Svc   │            │    │  │
│  │  │  └────────────┘  └────────────┘  └────────────┘            │    │  │
│  │  └──────────────────────────────────────────────────────────────┘    │  │
│  │                              │                                        │  │
│  │  ┌───────────────────────────┴──────────────────────────────────┐    │  │
│  │  │                    Repository Layer                           │    │  │
│  │  │  ┌────────────┐  ┌────────────┐  ┌────────────┐            │    │  │
│  │  │  │  Project   │  │   Spec     │  │   Ticket   │            │    │  │
│  │  │  │   Repo     │  │   Repo     │  │   Repo     │            │    │  │
│  │  │  └────────────┘  └────────────┘  └────────────┘            │    │  │
│  │  └──────────────────────────┬───────────────────────────────────┘    │  │
│  │                              │                                        │  │
│  └──────────────────────────────┼────────────────────────────────────────┘  │
│                                 │                                            │
│                                 ▼                                            │
│  ┌───────────────────────────────────────────────────────────────────────┐  │
│  │                    PostgreSQL (:18880)                                 │  │
│  │  projects | sub_projects | specs | tickets | ticket_dependencies     │  │
│  │  execution_log                                                        │  │
│  └───────────────────────────────────────────────────────────────────────┘  │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│                          HUMAN USERS                                         │
│  ┌──────────────┐  ┌──────────────┐                                        │
│  │  Browser      │  │  Browser      │                                        │
│  │  (React SPA)  │  │  (React SPA)  │                                        │
│  │  :18882 (dev) │  │  :18881 (prod)│ ◄── served by Go in production        │
│  └──────────────┘  └──────────────┘                                        │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Go Project Structure

```
hadron/
├── cmd/
│   └── hadron/
│       └── main.go              # Entry point (server + CLI)
├── internal/
│   ├── api/
│   │   ├── router.go            # chi router setup
│   │   ├── middleware/
│   │   │   ├── auth.go          # API key validation
│   │   │   ├── logging.go       # Request logging
│   │   │   ├── cors.go          # CORS configuration
│   │   │   └── request_id.go    # Request ID injection
│   │   └── handlers/
│   │       ├── projects.go      # Project CRUD handlers
│   │       ├── sub_projects.go  # Sub-project handlers
│   │       ├── specs.go         # Spec CRUD + transition handlers
│   │       ├── tickets.go       # Ticket CRUD + agent endpoints
│   │       ├── agent.go         # Agent-specific handlers (claim, complete, cost)
│   │       └── analytics.go     # Analytics endpoints
│   ├── service/
│   │   ├── project.go           # Project business logic
│   │   ├── spec.go              # Spec lifecycle logic
│   │   ├── ticket.go            # Ticket workflow logic
│   │   ├── agent.go             # Agent interaction logic
│   │   └── analytics.go         # Analytics computation
│   ├── repository/
│   │   ├── project.go           # Project SQL queries
│   │   ├── spec.go              # Spec SQL queries
│   │   ├── ticket.go            # Ticket SQL queries
│   │   └── execution_log.go     # Log SQL queries
│   ├── models/
│   │   ├── project.go           # Project structs
│   │   ├── spec.go              # Spec structs
│   │   ├── ticket.go            # Ticket structs
│   │   └── common.go            # Shared types (pagination, errors)
│   ├── mcp/
│   │   └── server.go            # MCP server implementation
│   └── cli/
│       └── commands.go          # CLI client commands
├── migrations/
│   └── 001_initial_schema.sql   # Database migration
├── web/                         # React app (embedded in binary for prod)
│   └── dist/                    # Built React app
├── go.mod
├── go.sum
├── Dockerfile
├── docker-compose.yml
└── Makefile
```

### Key Architecture Decisions

| Decision | Rationale |
|----------|-----------|
| Single binary (server + CLI + MCP) | Simplifies deployment and agent setup. One `hadron` binary does everything. |
| Embed React SPA in Go binary | Production deployment is a single binary + PostgreSQL. No separate frontend server. |
| chi v5 for routing | Lightweight, idiomatic Go, strong middleware support. No heavy framework. |
| PostgreSQL JSONB for flexible fields | Acceptance criteria, labels, cost, settings vary per ticket. JSONB avoids schema sprawl. |
| No Redis/cache layer (v1) | Keep it simple. PostgreSQL handles the expected load. Add caching if needed later. |
| API key per project (not per user) | Agents operate at project scope. Simplifies auth model. Human auth added later if needed. |

---

## 9. Port Allocation & Deployment

### Port Allocation

| Port | Service | Description |
|------|---------|-------------|
| 18880 | PostgreSQL | Hadron database |
| 18881 | Go API Server | REST API + static file server (React SPA in production) |
| 18882 | React Dev Server | Vite dev server (development only) |
| 18883 | Reserved | Future: WebSocket server for real-time updates |
| 18884-18888 | Reserved | Future services |

### Development Setup

```bash
# Start PostgreSQL on port 18880
docker run -d \
    --name hadron-postgres \
    -e POSTGRES_DB=hadron \
    -e POSTGRES_USER=hadron \
    -e POSTGRES_PASSWORD=hadron_dev \
    -p 18880:5432 \
    postgres:16

# Run migrations
hadron migrate up

# Start API server (development mode)
hadron serve --dev --port 18881

# Start React dev server (separate terminal)
cd web && npm run dev -- --port 18882
```

### Production Deployment

```bash
# Single binary serves both API and React SPA
hadron serve --port 18881

# Or via Docker
docker run -d \
    --name hadron \
    -e DATABASE_URL=postgres://hadron:secret@db:5432/hadron \
    -p 18881:18881 \
    ghcr.io/splittingatom/hadron:latest
```

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `DATABASE_URL` | `postgres://hadron:hadron_dev@localhost:18880/hadron` | PostgreSQL connection string |
| `PORT` | `18881` | API server port |
| `ENV` | `development` | Environment (development/production) |
| `LOG_LEVEL` | `info` | Log level (debug/info/warn/error) |
| `CORS_ORIGINS` | `http://localhost:18882` | Allowed CORS origins |
| `WEB_DIR` | `./web/dist` | Path to React build (production) |

### Docker Compose (Development)

```yaml
version: "3.9"

services:
  postgres:
    image: postgres:16
    container_name: hadron-postgres
    environment:
      POSTGRES_DB: hadron
      POSTGRES_USER: hadron
      POSTGRES_PASSWORD: hadron_dev
    ports:
      - "18880:5432"
    volumes:
      - hadron_pgdata:/var/lib/postgresql/data

  api:
    build: .
    container_name: hadron-api
    environment:
      DATABASE_URL: postgres://hadron:hadron_dev@postgres:5432/hadron
      PORT: "18881"
      ENV: development
      CORS_ORIGINS: "http://localhost:18882"
    ports:
      - "18881:18881"
    depends_on:
      - postgres

volumes:
  hadron_pgdata:
```

---

## 10. Implementation Phases

### Phase 1: Foundation (MVP)

**Goal**: API server with core CRUD operations, PostgreSQL schema, project API key auth

**Tasks:**
- [ ] Go project scaffolding (cmd, internal, models, migrations)
- [ ] PostgreSQL schema migration (all tables)
- [ ] Project CRUD with API key generation and bcrypt hashing
- [ ] Sub-project CRUD
- [ ] Spec CRUD with status transitions
- [ ] Ticket CRUD with status transitions
- [ ] Ticket dependency management (blocks/blocked_by)
- [ ] API key authentication middleware
- [ ] Request logging and error handling middleware
- [ ] Basic query filters (status, type, priority, spec_id, labels)
- [ ] Pagination on all list endpoints
- [ ] Docker Compose for development

**Deliverables:**
- Working API server on :18881 with all CRUD endpoints
- PostgreSQL schema on :18880
- Automated migration tool (`hadron migrate up/down`)
- Integration tests for all endpoints

### Phase 2: Agent Integration

**Goal**: Agent-specific endpoints, MCP server, CLI client

**Tasks:**
- [ ] Agent claim endpoint (`POST /tickets/{id}/claim`)
- [ ] Agent notes endpoint (`POST /tickets/{id}/notes`)
- [ ] Agent cost endpoint (`POST /tickets/{id}/cost`)
- [ ] Agent criterion reporting (`POST /tickets/{id}/criteria/{cid}`)
- [ ] Agent completion endpoint (`POST /tickets/{id}/complete`)
- [ ] Next-ticket endpoint (`GET /tickets/next`)
- [ ] Execution log endpoints (append + read)
- [ ] MCP server implementation (all tools from Section 6)
- [ ] CLI client commands (next, claim, spec, note, criterion, cost, done, log)
- [ ] Single binary: `hadron serve`, `hadron mcp-server`, `hadron next`, etc.

**Deliverables:**
- `hadron` binary with server, MCP server, and CLI modes
- MCP server configuration documentation
- CLAUDE.md template for Hadron-managed projects
- End-to-end test: Claude Code picks up ticket, reads spec, completes work

### Phase 3: React Frontend

**Goal**: Full React SPA with all views

**Tasks:**
- [ ] React project setup (Vite + TypeScript + Tailwind + shadcn/ui)
- [ ] API client library with TypeScript types
- [ ] Project list and creation
- [ ] Project dashboard with summary cards
- [ ] Spec list with status filtering
- [ ] Spec editor (split-pane Markdown with CodeMirror)
- [ ] Spec status transitions (draft → review → approved)
- [ ] Kanban board with drag-and-drop (dnd-kit)
- [ ] Ticket detail view with acceptance criteria status
- [ ] Ticket creation form
- [ ] Execution log viewer
- [ ] Agent activity feed
- [ ] Embed React build in Go binary for production serving

**Deliverables:**
- Working React SPA on :18882 (dev) and :18881 (prod)
- All six views from Section 7
- Responsive layout for desktop

### Phase 4: Analytics & Polish

**Goal**: Analytics dashboard, cost tracking, quality metrics

**Tasks:**
- [ ] Analytics API endpoints (overview, agents, costs, velocity)
- [ ] Ticket velocity chart (line chart over time)
- [ ] Cost breakdown charts (by type, by agent, over time)
- [ ] Agent performance table (success rate, avg cost, avg time)
- [ ] Spec progress visualization
- [ ] Acceptance rate tracking (first-attempt success)
- [ ] Cost alerts (configurable threshold per project)
- [ ] Export: CSV export of ticket data
- [ ] Polish: loading states, error handling, empty states

**Deliverables:**
- Analytics dashboard with all charts from Section 7
- Cost tracking with per-ticket and per-project aggregation
- CSV export of analytics data

### Phase 5: Advanced Features (Future)

**Planned:**
- [ ] Agent-assisted spec decomposition (LLM-powered ticket generation from spec)
- [ ] WebSocket real-time updates (activity feed, board changes)
- [ ] GitHub/GitLab integration (auto-create issues, link PRs)
- [ ] Multi-user auth with roles (admin, member, agent)
- [ ] Webhook notifications (ticket completed, cost threshold exceeded)
- [ ] Spec templates (pre-built spec structures for common patterns)
- [ ] Agent performance benchmarking (compare agents on similar tasks)
- [ ] Cost-aware routing (route trivial tickets to cheaper models)
- [ ] Audit log for compliance

---

## 11. Success Metrics

### Primary Metrics

| Metric | Target | Measurement |
|--------|--------|-------------|
| First-attempt acceptance rate | >50% (vs industry 33%) | Tickets marked `done` without `changes_requested` |
| Avg cost per ticket | <$2.00 for `small`, <$5.00 for `medium` | Aggregated from agent cost reports |
| Spec-to-completion time | <4 hours for approved spec with 3-5 tickets | Time from spec `approved` to all linked tickets `done` |
| Agent context satisfaction | Qualitative | Agent notes indicate whether spec context was sufficient |
| API response time | p95 <100ms | Server-side latency measurement |

### Secondary Metrics

| Metric | Target | Why It Matters |
|--------|--------|----------------|
| Tickets per day (velocity) | 5-10 for a solo developer + agents | Throughput of the human-agent team |
| Cost per project per week | Tracked, no target | Budget visibility |
| Criterion coverage | >90% of tickets have criteria | Quality depends on clear acceptance criteria |
| Spec approval time | <24 hours | Specs should not bottleneck ticket creation |
| Agent retry rate | <20% | High retries indicate poor specs or acceptance criteria |

### Quality Indicators

Based on the research finding that **67% of AI-generated PRs are rejected**, Hadron's hypothesis is that spec-driven development with structured acceptance criteria can significantly improve this rate. The key indicators:

1. **Rejection rate by spec quality**: Do tickets linked to well-formed specs (goals, architecture, constraints, criteria) have a higher first-attempt success rate?
2. **Cost correlation with effort**: Does the `effort` field (trivial/small/medium/large/epic) accurately predict actual cost?
3. **Context completeness**: When agents request more information (via agent notes), what information was missing? This feeds back into spec templates.

---

## Revision History

| Version | Date | Changes | Author |
|---------|------|---------|--------|
| 0.1 | 2026-03-01 | Initial specification | Chris + Claude |
