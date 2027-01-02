package handlers

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/models"
)

// OnboardingHandler serves the project onboarding guide.
type OnboardingHandler struct{}

func NewOnboardingHandler() *OnboardingHandler {
	return &OnboardingHandler{}
}

const onboardingMarkdown = `# Hadron — Project Onboarding Guide

## What is Hadron?

Hadron is an AI Agent Work Management system — Jira reimagined for AI coding agents. It manages the full lifecycle of software work from specification through implementation when the implementer is an AI agent (primarily Claude Code).

## Quick Start

### 1. Create a Project

The first project of an instance is created in the web UI (**New Project**), because no API
key exists yet. After that, a key of any project can create another:

` + "```" + `bash
curl -X POST http://localhost:18881/api/v1/projects \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $HADRON_API_KEY" \
  -d '{
    "name": "My Project",
    "slug": "my-project",
    "code": "MYP",
    "description": "Description of your project",
    "repository": "https://github.com/org/repo",
    "default_branch": "main"
  }'
` + "```" + `

**Save the API key from the response** — it is shown only once.

### 2. Set Your API Key

**In the web UI** there is nothing to set: it reads and writes without a key. (It asks for an
owner key only for the owner-only actions; see step 8.)

**For CLI/agents:** Set environment variables:
` + "```" + `bash
export HADRON_API_URL=http://localhost:18881
export HADRON_API_KEY=hdn_proj_...
export HADRON_PROJECT=my-project
` + "```" + `

### 3. Write a Specification

Specs are the unit of planning. Create one before creating tickets:

` + "```" + `bash
curl -X POST http://localhost:18881/api/v1/projects/my-project/specs \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $HADRON_API_KEY" \
  -d '{
    "title": "Add User Authentication",
    "description": "Implement OAuth2 login flow with Google and GitHub providers.",
    "goals": ["Users can sign in with Google", "Users can sign in with GitHub", "Sessions persist across browser restarts"],
    "architecture": "Use next-auth with JWT sessions stored in httpOnly cookies.",
    "acceptance_criteria": [
      {"id": "ac-1", "description": "Google OAuth login works end-to-end"},
      {"id": "ac-2", "description": "GitHub OAuth login works end-to-end"},
      {"id": "ac-3", "description": "Session persists after browser restart"}
    ],
    "author": "your-name"
  }'
` + "```" + `

Then transition it through the workflow: **draft → review → approved**.

### 4. Create Tickets from the Spec

Each ticket is an atomic unit of work for an agent:

` + "```" + `bash
curl -X POST http://localhost:18881/api/v1/projects/my-project/tickets \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $HADRON_API_KEY" \
  -d '{
    "title": "Implement Google OAuth provider",
    "description": "Add Google OAuth2 provider using next-auth. Configure client ID/secret from env vars.",
    "ticket_type": "feature",
    "priority": "high",
    "spec_id": "<spec-uuid>",
    "acceptance_criteria": [
      {"id": "ac-1", "description": "Google sign-in redirects correctly"},
      {"id": "ac-2", "description": "Callback creates user session"},
      {"id": "ac-3", "description": "Sign-out clears session"}
    ]
  }'
` + "```" + `

Set ticket status to **ready** when it is ready for an agent to pick up.

### 5. Configure Your Agent

**Fast path:** in the web UI, open **Project Settings** (gear icon) and copy
the **Agent Onboarding** block — the connection, the key
and workflow rules, ready to paste into your agent's prompt or CLAUDE.md.
Create or rotate a key in the same dialog first and that key is embedded in the
block; otherwise the block holds a placeholder for it.

The manual steps below cover the same ground:

#### Install the hadron binary

The CLI is a static, dependency-free HTTP client:

` + "```" + `bash
# From a clone of the repository (needs Go):
make build && cp bin/hadron ~/.local/bin/hadron

# Or download a release build:
curl -L https://github.com/SplittingAtom/Hadron/releases/latest/download/hadron-linux-amd64 \
  -o ~/.local/bin/hadron && chmod +x ~/.local/bin/hadron
` + "```" + `

#### Claude Code (MCP)

Hadron is an MCP server itself, at ` + "`" + `/mcp` + "`" + ` on the address of its API. There is
nothing to install; the project's key says which project it is about:

` + "`" + `` + "`" + `` + "`" + `bash
export HADRON_API_KEY=hdn_proj_...
claude mcp add --transport http hadron https://hadron.example.com/mcp \
  --header "Authorization: Bearer $HADRON_API_KEY"
` + "`" + `` + "`" + `` + "`" + `

To share the connection with everyone who works in a repository, put it in the
repository's ` + "`" + `.mcp.json` + "`" + ` instead. The key stays in each person's environment:

` + "`" + `` + "`" + `` + "`" + `json
{
  "mcpServers": {
    "hadron": {
      "type": "http",
      "url": "https://hadron.example.com/mcp",
      "headers": { "Authorization": "Bearer ${HADRON_API_KEY}" }
    }
  }
}
` + "`" + `` + "`" + `` + "`" + `

#### Cursor and other MCP clients

Any client that speaks MCP over Streamable HTTP connects with the same address
and header. For Cursor, in ` + "`" + `.cursor/mcp.json` + "`" + `:

` + "`" + `` + "`" + `` + "`" + `json
{
  "mcpServers": {
    "hadron": {
      "url": "https://hadron.example.com/mcp",
      "headers": { "Authorization": "Bearer ${env:HADRON_API_KEY}" }
    }
  }
}
` + "`" + `` + "`" + `` + "`" + `

Which tools the agent sees follows its key: ` + "`" + `core` + "`" + ` (the default) to work a task,
` + "`" + `planner` + "`" + ` to file and shape work as well, ` + "`" + `coordinator` + "`" + ` to run a lane of agents
as well. A read-only key has ` + "`" + `reader` + "`" + `, which finds and reads and changes nothing.
Choose it when you create the key, or change it later where
the web UI lists the key, with ` + "`" + `hadron keys set <name> --tools=coordinator` + "`" + ` or with
` + "`" + `PATCH /projects/{slug}/keys/{id}` + "`" + `.

A client that cannot send an ` + "`" + `Authorization` + "`" + ` header can send the key as
` + "`" + `X-API-Key` + "`" + `. The agent starts with ` + "`" + `hadron_brief` + "`" + `, takes work with
` + "`" + `hadron_take` + "`" + `, reports with ` + "`" + `hadron_report` + "`" + ` and finishes with
` + "`" + `hadron_complete` + "`" + `; the server tells it so when it connects.

#### Claude Code (CLI)

Add to your project's ` + "`" + `CLAUDE.md` + "`" + `:

` + "```" + `markdown
## Work Management

This project uses Hadron for work management.

1. Start every session with ` + "`" + `hadron ignite` + "`" + ` — it briefs you on remembered
   project notes, your in-progress work, and the ready queue
2. Run ` + "`" + `hadron next` + "`" + ` to get the next ready ticket: a ticket of an active
   wave first, then by priority, then the oldest (blocked tickets are skipped)
3. Run ` + "`" + `hadron claim <ticket-id>` + "`" + ` to claim it
4. Run ` + "`" + `hadron spec <spec-id>` + "`" + ` to read the full specification
5. Work on the ticket, reporting progress with ` + "`" + `hadron note <ticket-id> "message"` + "`" + `
6. Report acceptance criteria: ` + "`" + `hadron criterion <ticket-id> <criterion-id> pass "notes"` + "`" + `
7. When done: ` + "`" + `hadron done <ticket-id> --summary="what was done" --commit=SHA --verified="how it was checked"` + "`" + `
   — the summary is required; completion is an explicit, auditable claim
8. Report cost: ` + "`" + `hadron cost <ticket-id> --tokens-in=50000 --tokens-out=10000 --dollars=0.45` + "`" + `

Before filing new work, run ` + "`" + `hadron search "draft title"` + "`" + ` — if a similar
ticket exists, update or link it (` + "`" + `hadron link A duplicates B` + "`" + `) instead of
creating a duplicate. Learned something durable? ` + "`" + `hadron remember "insight"` + "`" + `.
` + "```" + `

#### REST only (lowest token overhead)

The MCP tools cost a session about 1,000 tokens of definitions. Agents that can
run shell commands can skip MCP entirely and drive the REST API with curl:
nothing is preloaded, and the compact curl-first reference is fetched only when
needed:

` + "```" + `bash
curl -s http://localhost:18881/api/v1/agent-api
` + "```" + `

The exact fields of every request and response are in the OpenAPI document,
which the server generates from its own code:

` + "```" + `bash
curl -s http://localhost:18881/api/v1/openapi.json
` + "```" + `

Add one line to your agent's prompt or ` + "`" + `CLAUDE.md` + "`" + `:

` + "```" + `markdown
This project tracks work in Hadron. Use the REST API with curl
(X-API-Key: $HADRON_API_KEY, endpoints under
$HADRON_API_URL/api/v1/projects/$HADRON_PROJECT). Reference:
curl -s $HADRON_API_URL/api/v1/agent-api
` + "```" + `

### 6. Agent Workflow

Once configured, an agent follows this flow:

` + "```" + `
1. GET  /ignite                → Session briefing (notes, your work, ready queue)
2. GET  /tickets/next          → Next ready ticket: active wave, then priority, then age (skips blocked)
3. POST /tickets/{id}/claim    → Claim the ticket (status → in_progress)
4. GET  /specs/{id}            → Read the full spec for context
5. POST /tickets/{id}/notes    → Report progress notes
6. POST /tickets/{id}/log      → Append execution log entries
7. POST /tickets/{id}/criteria/{cid} → Report pass/fail on acceptance criteria
8. POST /tickets/{id}/complete → Mark done with evidence (status → in_review)
9. POST /tickets/{id}/cost     → Report token usage and cost
` + "```" + `

Before creating tickets: ` + "`" + `GET /tickets/search?q=...` + "`" + ` for duplicates, then
` + "`" + `POST /tickets` + "`" + ` with an ` + "`" + `Idempotency-Key` + "`" + ` header so retries never double-file.

### 7. Coordinate a Lane (optional)

One agent working one ticket needs nothing more than the workflow above. When a coordinator
runs several sub-agents through a batch of tickets, Hadron also records the plan and the
pipeline:

- **Lane**: a planned stretch of work with a goal, an agent cap and a ` + "`" + `next` + "`" + ` line saying
  what the coordinator will do next. Display id ` + "`" + `MYP-L1` + "`" + `.
- **Wave**: a batch of a lane's tickets, in rank order, that is built and merged together.
  Display id ` + "`" + `MYP-L1-W1` + "`" + `. While a wave is active its tickets are handed out first by
  ` + "`" + `GET /tickets/next` + "`" + `.
- **Agent run**: one record for each sub-agent the coordinator starts: its role, model,
  ticket, worktree and branch, and when it ends its outcome and token usage. A ticket's
  cost includes its ended runs. Starting a run over the lane's agent cap is recorded with
  a warning, not refused. The cap is the owner's: a new lane gets the project's default
  agent cap (3 unless the owner changed it), and only an owner key changes either.
- **Milestone event**: a pipeline step a ticket passed: ` + "`" + `pr_opened` + "`" + `, ` + "`" + `ci` + "`" + `, ` + "`" + `review` + "`" + `,
  ` + "`" + `fix_round` + "`" + `, ` + "`" + `merge_queued` + "`" + `, ` + "`" + `merge_dropped` + "`" + `, ` + "`" + `merged` + "`" + `, ` + "`" + `flaky_test` + "`" + `, ` + "`" + `deployed` + "`" + `.
- **Stage**: where a ticket stands in the pipeline (` + "`" + `building` + "`" + `, ` + "`" + `in_ci` + "`" + `, ` + "`" + `in_review` + "`" + `,
  ` + "`" + `in_merge_queue` + "`" + `, ` + "`" + `merged` + "`" + `, ` + "`" + `deployed` + "`" + `, ` + "`" + `waiting_on_owner` + "`" + `). Nobody sets it: Hadron
  reads it off the ticket's latest event and its open decisions. It is separate from the
  status.
- **Decision**: a question for the owner and, once answered, the answer, kept as a record
  on a ticket, a spec or a lane. Answer it in the **Decisions** tab or through the API.
- **Deploy record**: one deploy of a merged wave, started when the deploy begins and finished
  as succeeded, failed or rolled back. A succeeded one moves the wave to ` + "`" + `deployed` + "`" + ` and writes
  a ` + "`" + `deployed` + "`" + ` event on each of its merged tickets.
- **Gate**: where a lane ends when the owner has to approve it. The coordinator opens the
  gate (` + "`" + `MYP-L1-G1` + "`" + `), resolves its checklist items and submits it with evidence; the lane
  waits as ` + "`" + `at_gate` + "`" + `; the owner approves, which closes the lane, or rejects with notes, which
  returns it to the coordinator. Only an owner key decides a gate. In a project with active
  benchmarks it needs their results for its version, and none that is worse and not accepted.
- **User acceptance**: a list on the gate of what a person tries in the running application
  before it is approved. Write one when the lane changes something people can see, before you
  submit: ` + "`" + `hadron gate accept add` + "`" + `, ` + "`" + `try` + "`" + ` of the MCP tool ` + "`" + `hadron_gate` + "`" + `, or
  ` + "`" + `POST /gates/{id}/acceptance` + "`" + `. One action and one visible result per item, in words a person
  who did not build it can follow, and never a password or a key. People mark the items; an
  agent cannot. After a rejection, read the gate: it shows what failed and why.

` + "```" + `bash
BASE=$HADRON_API_URL/api/v1/projects/my-project
curl -s -X POST -H "X-API-Key: $HADRON_API_KEY" -H "Content-Type: application/json" \
  $BASE/lanes -d '{"name": "Auth hardening", "goal": "Rate limits shipped"}'
curl -s -X POST -H "X-API-Key: $HADRON_API_KEY" -H "Content-Type: application/json" \
  $BASE/lanes/MYP-L1/waves -d '{"name": "Rate limits"}'
curl -s -X PUT -H "X-API-Key: $HADRON_API_KEY" -H "Content-Type: application/json" \
  $BASE/waves/MYP-L1-W1/tickets -d '{"tickets": ["MYP-1", "MYP-2"], "reason": "First batch"}'
` + "```" + `

The whole loop, call by call with every body (plan, start, runs, events, ` + "`" + `next` + "`" + `,
heartbeat, decisions, merged, deploy, close, and how a fresh session resumes from ` + "`" + `ignite` + "`" + `),
is the "Coordinating a lane" section of the agent API reference, with curl and with the
` + "`" + `hadron lane` + "`" + `, ` + "`" + `wave` + "`" + `, ` + "`" + `run` + "`" + `, ` + "`" + `event` + "`" + `, ` + "`" + `deploy` + "`" + `, ` + "`" + `hb` + "`" + ` and ` + "`" + `decision` + "`" + ` commands:
` + "`" + `curl -s $HADRON_API_URL/api/v1/agent-api` + "`" + `. Its "Lane gates" section has the gate, what each
refusal means and the way out of it, and "Keys and who may do what" says what only the owner
does.

**A person's keys and the project's.** Where people sign in to the web UI, everybody with a role in a
project makes personal keys for their own agents, under the key button in the project's header. A
personal key does what its person may at that moment and never a Project Admin's work, is suspended
(403 ` + "`" + `KEY_SUSPENDED` + "`" + `) while they have no access, and expires after 90 days unless another date is
chosen, 365 at most. A key of the project belongs to nobody in particular, such as a build job's: a
Project Admin makes it, and it keeps working when they leave. Either kind can be read-only. Records name
an agent with a personal key as its person's, "claude for Ada", and one with a key of the project by its
own name. Where
nobody signs in there are only the project's keys, under Project Settings.

**Owner keys.** A key is an agent key unless it was created as an owner key. Deciding a gate,
reopening a closed ticket, setting an agent cap and managing owner keys take an owner key;
everything else takes any key. A project's first owner key is created on the server
(` + "`" + `hadron keys create --project my-project --name owner --role owner` + "`" + `, run where
` + "`" + `DATABASE_URL` + "`" + ` is set), and it belongs to the person who owns the project. Never give one to
an agent or a coordinator: the gate is where the owner checks their work.

### 8. Monitor in the Web UI

Open **http://localhost:18881** in your browser:

- **Dashboard** — Summary cards, recent tickets, cost breakdown
- **Specs** — View and edit specifications; each spec card shows a color-coded status strip of its tickets
- **Board** — Kanban view of all tickets by status
- **Lanes** — Every lane with its waves, running agents, gate and telemetry; the gates that wait for the owner come first
- **Activity** — The project's most recently changed tickets; **Live** in the header is the feed of agent actions across projects
- **Decisions** — Open questions for the owner, and the decisions already made
- **Analytics** — Velocity charts, cost tracking, agent performance, spec progress

The owner approves or rejects a gate on the **Gate** tab of a lane's page, and can reopen a
closed ticket and change an agent cap, each after entering an owner key. The page holds the
key in memory only and forgets it on a reload.

### 9. Export Data

Export ticket data as CSV:

` + "```" + `bash
curl http://localhost:18881/api/v1/projects/my-project/analytics/export \
  -H "X-API-Key: $HADRON_API_KEY" \
  -o tickets.csv
` + "```" + `

## Concepts

| Concept | Description |
|---------|-------------|
| **Project** | A codebase or repository. Has its own API keys, each an agent key or an owner key; people can have personal ones beside them. |
| **Sub-Project** | Optional grouping within a project (module, service). |
| **Spec** | A feature design or architecture decision. The unit of planning. |
| **Ticket** | An atomic unit of work. The unit of execution. |
| **Execution Log** | Timestamped agent action log per ticket. |
| **Project Memory** | Durable insight/convention shown at the top of every ignite briefing. |
| **Coordinator's note** | What a memory is in a project with the setting ` + "`" + `coordinator_notes` + "`" + `: it has a reference (HDN-N12), a status and a history, and a coordinator or a person accepts, edits and pins it, in the web UI on the project's Notes page. Pinned notes open the briefing. |
| **Benchmark** | One number the project watches, such as the time to read one ticket (HDN-B3). A job measures it and sends runs; Hadron compares them with a fixed baseline and says whether it is steady, better or worse. When it is worse or misses its target, Hadron asks the owner what to do. |
| **Lane** | A planned stretch of work with a goal, made of waves. Run by a coordinator. |
| **Wave** | A batch of a lane's tickets, in rank order, built and merged together. |
| **Agent Run** | One launch of a sub-agent: role, model, ticket, outcome and token usage. |
| **Milestone Event** | A pipeline step a ticket passed (pull request opened, CI, review, merged, deployed). |
| **Stage** | Where a ticket stands in the pipeline, derived from its events and open decisions. |
| **Decision** | A question for the owner and its answer, on a ticket, spec, lane or benchmark. |
| **Deploy Record** | One deploy of a merged wave and how it ended. |
| **Gate** | A lane's checklist and evidence, submitted to the owner, who approves or rejects it with an owner key. |
| **Owner Key** | The key of the person who owns the project. Agents never hold one. |
| **Dependency** | Blocking relationship — a blocked ticket cannot be started by next, claim, transition or the board. |
| **Link** | Informational relationship: duplicates, supersedes, related. |
| **Completion Evidence** | Required summary + optional commit SHA and verification on completion. |

## Ticket Types

| Type | Description |
|------|-------------|
| ` + "`" + `feature` + "`" + ` | New capability or behavior |
| ` + "`" + `enhancement` + "`" + ` | Improve existing functionality |
| ` + "`" + `optimization` + "`" + ` | Performance, efficiency, cleanup |
| ` + "`" + `bug` + "`" + ` | Defect fix |

## Ticket Status Flow

` + "```" + `
backlog → ready → assigned → in_progress → in_review → done
                                         ↘ blocked
                              changes_requested ↗
` + "```" + `

Any open ticket can also move to ` + "`" + `cancelled` + "`" + ` (work that will not be done), with a required reason.
` + "`" + `done` + "`" + ` and ` + "`" + `cancelled` + "`" + ` are closed and final; both record ` + "`" + `closed_at` + "`" + ` and ` + "`" + `closed_by` + "`" + `.

## Spec Status Flow

` + "```" + `
draft → review → approved → in_progress → complete
` + "```" + `

## API Reference

All endpoints are under ` + "`" + `/api/v1` + "`" + `. Writes need the ` + "`" + `X-API-Key` + "`" + ` header; reads do not, unless
the server runs with ` + "`" + `REQUIRE_API_KEY=true` + "`" + `. This table is an overview: it leaves out some
endpoints and every body. The agent API reference (` + "`" + `GET /api/v1/agent-api` + "`" + `) has every
endpoint with its body, and ` + "`" + `GET /api/v1/openapi.json` + "`" + ` every field.

| Method | Path | Description |
|--------|------|-------------|
| POST | /projects | Create project (returns API key) |
| GET | /projects | List all projects |
| GET | /projects/{slug} | Get project details |
| PATCH | /projects/{slug} | Update project |
| DELETE | /projects/{slug} | Delete project |
| POST | /projects/{slug}/archive | Make a project read-only and take it out of the lists |
| POST | /projects/{slug}/restore | Undo it |
| GET, POST | /provisioning-keys | Keys for a script that sets up projects (for a signed-in Hadron Admin, no key) |
| DELETE | /provisioning-keys/{id} | Revoke one |
| DELETE | /provisioned-keys/{id} | With a provisioning key: revoke a project's key that it made |
| GET, POST | /projects/{slug}/members | Who has which role in the project (for a signed-in Project Admin, no key) |
| GET | /projects/{slug}/members/search?q= | People and groups to add |
| PATCH, DELETE | /projects/{slug}/members/{id} | Change or remove a member |
| GET | /projects/{slug}/keys | List API keys |
| POST | /projects/{slug}/keys | Create a named API key; role owner needs an owner key |
| PATCH | /projects/{slug}/keys/{id} | Change the MCP tools a key sees (an owner key: owner key only) |
| POST | /projects/{slug}/keys/{id}/rotate | Rotate an API key (an owner key: owner key only) |
| DELETE | /projects/{slug}/keys/{id} | Revoke an API key (an owner key: owner key only) |
| POST, GET | /projects/{slug}/sub-projects | Create and list sub-projects |
| GET, PATCH, DELETE | /projects/{slug}/sub-projects/{sub} | Read, update and delete a sub-project |
| POST | /projects/{slug}/specs | Create spec |
| GET | /projects/{slug}/specs | List specs |
| GET | /projects/{slug}/specs/{id} | Get spec |
| PATCH | /projects/{slug}/specs/{id} | Update spec |
| POST | /projects/{slug}/specs/{id}/transition | Change spec status |
| GET | /projects/{slug}/specs/{id}/tickets | List spec's tickets |
| POST | /projects/{slug}/tickets | Create ticket (idempotent with Idempotency-Key header) |
| GET | /projects/{slug}/tickets | List tickets (filterable, text search) |
| GET | /projects/{slug}/tickets/next | Get next ready ticket: active wave first, then priority, then age (skips blocked) |
| GET | /projects/{slug}/tickets/search?q= | Similarity search, ranked with scores |
| GET | /projects/{slug}/tickets/count | Count the tickets the list's filters select |
| GET | /projects/{slug}/tickets/summary | Counts by status, label, lane and wave |
| POST | /projects/{slug}/tickets/bulk/close | Close up to 100 merged tickets with evidence; also bulk/transition, bulk/label, bulk/link |
| GET | /projects/{slug}/tickets/{id} | Get ticket |
| PATCH | /projects/{slug}/tickets/{id} | Update ticket |
| DELETE | /projects/{slug}/tickets/{id} | Delete ticket: hidden from lists, still readable by id, number not reused |
| POST | /projects/{slug}/tickets/{id}/transition | Change ticket status |
| POST | /projects/{slug}/tickets/{id}/claim | Agent claims ticket (fails if blocked) |
| POST | /projects/{slug}/tickets/{id}/dependencies | Add dependencies: {blocked_by, blocks}, display ids or UUIDs |
| DELETE | /projects/{slug}/tickets/{id}/dependencies | Remove dependencies: same body, or ?blocked_by= ?blocks= |
| POST | /projects/{slug}/tickets/{id}/complete | Complete with evidence (summary required) |
| POST | /projects/{slug}/tickets/{id}/cost | Report agent cost |
| POST | /projects/{slug}/tickets/{id}/reopen | Owner key only: return a done or cancelled ticket to ready, with a reason |
| POST | /projects/{slug}/tickets/{id}/notes | Post agent notes |
| POST | /projects/{slug}/tickets/{id}/criteria/{cid} | Report criterion result |
| GET | /projects/{slug}/tickets/{id}/log | Get execution log |
| POST | /projects/{slug}/tickets/{id}/log | Append log entry |
| POST | /projects/{slug}/tickets/{id}/links | Link tickets (duplicates/supersedes/related) |
| DELETE | /projects/{slug}/tickets/{id}/links/{type}/{target} | Remove a link |
| POST, GET | /projects/{slug}/tickets/{id}/events | Record and list milestone events; the ticket's stage follows |
| POST, GET | /projects/{slug}/lanes | Create and list lanes |
| GET, PATCH | /projects/{slug}/lanes/{id} | Read a lane with its waves and tickets; update it |
| POST | /projects/{slug}/lanes/{id}/transition | Change lane status |
| POST | /projects/{slug}/lanes/{id}/next | Say what the coordinator will do next |
| POST | /projects/{slug}/lanes/{id}/heartbeat | Say the coordinator is alive |
| POST, GET | /projects/{slug}/lanes/{id}/log | Append to and read the lane log |
| POST | /projects/{slug}/lanes/{id}/waves | Add a wave to a lane |
| PATCH | /projects/{slug}/waves/{id} | Rename a wave |
| POST | /projects/{slug}/waves/{id}/transition | Change wave status |
| PUT | /projects/{slug}/waves/{id}/tickets | Set a wave's tickets in rank order, with a reason |
| POST, GET | /projects/{slug}/waves/{id}/deploys | Record that a deploy of a merged wave has begun; list the wave's deploys |
| POST | /projects/{slug}/deploys/{id}/finish | Finish a deploy as succeeded, failed or rolled_back |
| GET | /projects/{slug}/deploys/{id} | One deploy record |
| GET | /projects/{slug}/lanes/{id}/deploys | The deploys of a lane's waves |
| POST, GET | /projects/{slug}/lanes/{id}/gates | Open the lane's gate; read it |
| GET | /projects/{slug}/gates/{id} | A gate with its checklist |
| POST | /projects/{slug}/gates/{id}/items | Add a checklist item |
| PATCH | /projects/{slug}/gate-items/{id} | Mark an item done, waive it with a note, or reopen it |
| POST | /projects/{slug}/gates/{id}/acceptance | Add an item to the user acceptance list: what a person tries before the gate is approved |
| PATCH, DELETE | /projects/{slug}/gate-acceptance/{id} | Correct an item of that list, or take it off |
| PUT, DELETE | /projects/{slug}/gate-acceptance/{id}/mark | A person only: mark an item passed, failed or skipped, or take the mark back |
| POST | /projects/{slug}/gates/{id}/submit | Submit the gate with evidence; the lane waits at its gate |
| POST | /projects/{slug}/gates/{id}/withdraw | Take a submission back before the owner decides |
| POST | /projects/{slug}/gates/{id}/decide | Owner key only: approve (the lane closes) or reject with notes |
| GET | /projects/{slug}/lanes/{id}/telemetry | A lane's progress, stage durations, rework, cost, concurrency and health |
| GET | /projects/{slug}/telemetry | The same for the project, over ?days= |
| POST, GET | /projects/{slug}/runs | Start an agent run; list runs |
| PATCH | /projects/{slug}/runs/{id} | Update a run and its usage so far |
| POST | /projects/{slug}/runs/{id}/end | End a run with its status and usage |
| POST, GET | /projects/{slug}/decisions | Ask the owner a question; list and search decisions |
| GET | /projects/{slug}/decisions/{id} | One decision with its history |
| POST | /projects/{slug}/decisions/{id}/answer | Record the answer |
| GET | /projects/{slug}/ignite | Agent session briefing |
| POST | /projects/{slug}/memories | Store a project memory |
| GET | /projects/{slug}/memories | List project memories |
| DELETE | /projects/{slug}/memories/{id} | Delete a project memory; POST /projects/{slug}/memories/{id}/restore brings it back |
| PATCH | /projects/{slug}/memories/{id} | Edit a note, where the project uses coordinator's notes; also /accept, /pin, /unpin and /history below it |
| POST | /projects/{slug}/benchmarks | Define a benchmark; GET lists them, each with how it stands |
| GET | /projects/{slug}/benchmark-summary | Whether results are due, and how many flags and proposals wait for the owner |
| PATCH | /projects/{slug}/benchmarks/{id} | Change one, by reference, key or UUID; also GET, /history and /baseline below it |
| POST | /projects/{slug}/benchmark-runs | Send a run with its results; GET lists the runs, and /benchmark-runs/{uuid}/void voids one |
| POST | /projects/{slug}/memories/{id}/erase | Delete a memory and its history for good (owner key) |
| GET | /projects/{slug}/analytics | Get analytics summary |
| GET | /projects/{slug}/analytics/export | Export tickets as CSV |
| GET | /activity | Recent activity across projects: timeline, stale lanes, overdue runs |
| GET | /metrics | Prometheus metrics, as text |
| GET | /version | The running build's version and commit |
| GET | /me | The sign-in mode, and who is signed in to the web UI |
| GET | /unsigned-callers | Which requests still come with neither a session nor a key; for a Hadron Admin who is signed in |
| GET | /audit | The audit log, filtered by person, action and date; /audit/export is CSV. For a Hadron Admin who is signed in |
| GET | /projects/{slug}/audit | The project's part of it, and /projects/{slug}/audit/export; for a Project Admin who is signed in |
| GET, POST, PATCH | /suggestions | The cross-project suggestion inbox |
| GET | /onboarding | This document |
| GET | /agent-api | Compact curl-first REST reference for agents |
| GET | /openapi.json | OpenAPI 3.0 description of every endpoint, generated from the server's code |

## CLI Commands

| Command | Description |
|---------|-------------|
| ` + "`" + `hadron serve` + "`" + ` | Start the API server |
| ` + "`" + `hadron migrate up/down` + "`" + ` | Run database migrations |
| ` + "`" + `hadron ignite` + "`" + ` | Session briefing: notes, your work, ready queue |
| ` + "`" + `hadron next` + "`" + ` | Get next ready ticket (skips blocked) |
| ` + "`" + `hadron search "query"` + "`" + ` | Similarity search — duplicate check before creating |
| ` + "`" + `hadron claim <id>` + "`" + ` | Claim a ticket |
| ` + "`" + `hadron spec <id>` + "`" + ` | Read a spec |
| ` + "`" + `hadron ticket <id>` + "`" + ` | Read a ticket |
| ` + "`" + `hadron tickets` + "`" + ` | List tickets |
| ` + "`" + `hadron note <id> "msg"` + "`" + ` | Post agent notes |
| ` + "`" + `hadron criterion <id> <cid> pass/fail "notes"` + "`" + ` | Report criterion |
| ` + "`" + `hadron cost <id> --tokens-in=N --tokens-out=N --dollars=N [--measured]` + "`" + ` | Add a cost report to the ticket's total; --measured says the figures are measured usage, otherwise the report counts as an estimate |
| ` + "`" + `hadron done <id> --summary="msg" [--commit=SHA] [--verified="how"]` + "`" + ` | Complete with evidence (summary required) |
| ` + "`" + `hadron reopen <id> --reason="why"` + "`" + ` | Return a done or cancelled ticket to ready (owner key only) |
| ` + "`" + `hadron settings set <setting> <value>` + "`" + ` | Change a project setting: ` + "`" + `merged-means-done on` + "`" + `, ` + "`" + `coordinator-notes on` + "`" + `, ` + "`" + `lane-stale-minutes 30` + "`" + `, ` + "`" + `run-overdue-minutes reviewer 45` + "`" + `, and ` + "`" + `default-agent-cap 4` + "`" + `, the agent cap of lanes created from now on (owner key only) |
| ` + "`" + `hadron link <id> <duplicates\|supersedes\|related> <target>` + "`" + ` | Link two tickets |
| ` + "`" + `hadron unlink <id> <type> <target>` + "`" + ` | Remove a link |
| ` + "`" + `hadron block <blocker> <blocked>` + "`" + ` | The second ticket cannot start until the first is finished |
| ` + "`" + `hadron unblock <blocker> <blocked>` + "`" + ` | Remove that dependency |
| ` + "`" + `hadron remember "insight"` + "`" + ` | Store a durable project memory |
| ` + "`" + `hadron memories` + "`" + ` | List project memories |
| ` + "`" + `hadron forget <memory-id>` + "`" + ` | Delete a project memory; ` + "`" + `hadron memory restore <memory-id> --coordinator` + "`" + ` brings it back |
| ` + "`" + `hadron bench <command>` + "`" + ` | Benchmarks: list, show, history, define, edit, baseline, send, runs, void |
| ` + "`" + `hadron memory <command>` + "`" + ` | Read and sort coordinator's notes: show, history, counts, edit, accept, pin, unpin, restore, erase |
| ` + "`" + `hadron log <id> [--kind=K] "message"` + "`" + ` | Append log entry; kind is info (default), warning, decision, queue_drop or flake |
| ` + "`" + `hadron close <id>... [--pr N]` + "`" + ` | Close tickets from their merged pull request (needs ` + "`" + `gh` + "`" + `) |
| ` + "`" + `hadron lane new\|ls\|show\|edit\|start\|next\|log\|close` + "`" + ` | Plan and run a lane; ` + "`" + `lane next <lane> "text"` + "`" + ` says what the coordinator does next |
| ` + "`" + `hadron wave plan\|set\|rename\|start\|merged\|close\|cancel` + "`" + ` | Add a wave to a lane, set its tickets in rank order (with ` + "`" + `--reason` + "`" + `), move it on |
| ` + "`" + `hadron run start\|update\|end\|ls` + "`" + ` | Record a sub-agent's launch, its usage and how it ended |
| ` + "`" + `hadron event <id> <type> key=value ...` + "`" + ` | Record a milestone event (` + "`" + `pr_opened` + "`" + `, ` + "`" + `ci` + "`" + `, ` + "`" + `review` + "`" + `, ` + "`" + `merged` + "`" + `, ...); with no type, list them |
| ` + "`" + `hadron hb <lane>` + "`" + ` | Heartbeat: the lane's coordinator is alive |
| ` + "`" + `hadron decision ask\|answer\|ls` + "`" + ` | Ask the owner a question, record the answer, list decisions |

## Tips

- **Specs before tickets**: Always write a spec first. Tickets without specs lack context, which causes agent failures.
- **Clear acceptance criteria**: Each criterion should be independently verifiable. Use IDs like ` + "`" + `ac-1` + "`" + `, ` + "`" + `ac-2` + "`" + `.
- **Set tickets to ready**: Agents can only pick up tickets in ` + "`" + `ready` + "`" + ` status. Transition tickets when they are well-specified.
- **Search before filing**: ` + "`" + `hadron search` + "`" + ` ranks existing tickets by similarity — a score ≥ 0.5 usually means the work is already tracked.
- **Idempotency keys on create**: send an ` + "`" + `Idempotency-Key` + "`" + ` header so retried requests return the original ticket instead of duplicating it.
- **Demand evidence**: completion requires a summary; ask agents for ` + "`" + `--commit` + "`" + ` and ` + "`" + `--verified` + "`" + ` too, then audit the Completion Evidence card on the ticket page.
- **Model dependencies**: blocked tickets are skipped by ` + "`" + `next` + "`" + ` and cannot be claimed until their blockers are done.
- **Accumulate memory**: have agents ` + "`" + `remember` + "`" + ` conventions and gotchas — every future session's ignite briefing starts with them.
- **Monitor costs**: Check the Analytics dashboard to track spend per agent and per ticket type.
- **Use labels**: Add labels to tickets for filtering (e.g., ` + "`" + `["backend", "auth"]` + "`" + `).
`

func (h *OnboardingHandler) Get(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "json" {
		writeJSON(w, r, http.StatusOK, models.MarkdownDocument{Content: onboardingMarkdown, Format: "markdown"})
		return
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(onboardingMarkdown))
}
