package handlers

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/models"
)

// AgentAPIHandler serves the compact REST reference for agents that work
// Hadron over plain HTTP instead of the MCP server. The MCP tool schemas
// cost every session a fixed context overhead; this document is fetched
// on demand and covers the same workflow with curl.
type AgentAPIHandler struct{}

func NewAgentAPIHandler() *AgentAPIHandler {
	return &AgentAPIHandler{}
}

const agentAPIMarkdown = `# Hadron Agent REST API — Compact Reference

Work Hadron tickets with plain HTTP and no tool-schema overhead: fetch this
document only when you need it. A client that speaks MCP has the
same work as tools at ` + "`" + `/mcp` + "`" + ` on this address, with the same key as a bearer token.

## Contents

- Setup, Conventions
- The work loop: ignite, next, claim, log, complete, cost
- Filing new work: search, create, link, remember
- Coordinating a lane: lanes, waves, agent runs, milestone events, ` + "`" + `next` + "`" + `, heartbeat and decisions in the order of the calls, with curl and with the CLI; resuming in a fresh session
- Endpoint reference: every endpoint of the work loop and of lanes, with its body
- Everything else: projects, keys, sub-projects, specs, analytics
- By topic: The briefing, Creating a ticket, Listing tickets, Dependencies, Ticket references, Bulk operations, Project settings, Coordinator's notes, Benchmarks, Milestone events and Stage, Decisions, Lane gates (with what a refusal means and the way out of it), Keys and who may do what (agent keys, owner keys, the web UI), Telemetry (with stale lanes and overdue runs, the activity feed, and Prometheus metrics), Errors and strict inputs (with every error code), Status flow
- Rules

## Setup

` + "```" + `bash
export HADRON_API_URL=http://localhost:18881   # Hadron server
export HADRON_PROJECT=my-project               # project slug
export HADRON_API_KEY=hdn_proj_...             # project API key
BASE="$HADRON_API_URL/api/v1/projects/$HADRON_PROJECT"
AUTH="X-API-Key: $HADRON_API_KEY"
` + "```" + `

Every request: ` + "`" + `curl -s -H "$AUTH" ...` + "`" + `; POSTs also need ` + "`" + `-H "Content-Type: application/json"` + "`" + `.

## Conventions

- Success responses: ` + "`" + `{"data": <result>, "meta": {...}}` + "`" + `. List endpoints wrap further: ` + "`" + `{"data": {"items": [...], "pagination": {...}}}` + "`" + `. Two do not: ` + "`" + `GET /tickets/search` + "`" + ` answers ` + "`" + `{"data": {"query": "...", "results": [...]}}` + "`" + `, and ` + "`" + `GET /specs/{id}/tickets` + "`" + ` a plain array in ` + "`" + `data` + "`" + `.
- Errors: non-2xx with ` + "`" + `{"error": {"code": "...", "message": "..."}}` + "`" + ` — the message states what to fix (e.g. names the blockers preventing a claim).
- Auth: send the key as ` + "`" + `X-API-Key` + "`" + ` and nothing else. Every write (POST, PATCH, PUT, DELETE) without a valid key is 401; the one writer with no key is the web UI in a browser. A credential in any other header, such as ` + "`" + `Authorization: Bearer` + "`" + `, is 401 too. Reads work without a key, unless the server runs with ` + "`" + `REQUIRE_API_KEY=true` + "`" + `. A key belongs to one project (403 ` + "`" + `FORBIDDEN` + "`" + ` on another's address) and is an agent key or an owner key: yours is an agent key, and "Keys and who may do what" lists what only an owner key does. Records name the agent you send in ` + "`" + `agent_id` + "`" + `, ` + "`" + `author` + "`" + ` or ` + "`" + `coordinator` + "`" + `; with a personal key they add whose it is, ` + "`" + `impl-1 for Ada` + "`" + `, and you go on sending ` + "`" + `impl-1` + "`" + `.
- Ids: a ticket's display id (` + "`" + `CAT-7` + "`" + `), a lane's (` + "`" + `CAT-L1` + "`" + `), a wave's (` + "`" + `CAT-L1-W1` + "`" + `), a spec's (` + "`" + `CAT-S3` + "`" + `), an agent run's (` + "`" + `CAT-R12` + "`" + `) and a benchmark's (` + "`" + `CAT-B3` + "`" + `) work wherever the UUID does, in paths and in bodies. ` + "`" + `{id}` + "`" + ` in a path below takes either (for a decision, its key or its UUID); ` + "`" + `{uuid}` + "`" + ` takes a UUID only.
- Schemas: ` + "`" + `GET /api/v1/openapi.json` + "`" + ` is the OpenAPI 3.0 description of every endpoint, generated from the server's own router and structs: the exact request and response fields, the enum values, the status codes and who may call what. This reference is checked against it.
- Compression: a large ` + "`" + `GET` + "`" + ` answer comes gzip-encoded to a client that sends ` + "`" + `Accept-Encoding: gzip` + "`" + `. With curl use ` + "`" + `--compressed` + "`" + `, which also decodes it; do not set the header by hand.
- Ticket JSON is large. Trim with jq to keep your context lean:
  ` + "`" + `| jq '.data | {display_id, title, status, priority, description, acceptance_criteria, spec_id}'` + "`" + `

## The work loop

` + "```" + `bash
# 1. Orient — start EVERY session here. Markdown briefing: project memories,
#    active lanes, your in-progress work, ready queue, blocked work, recent
#    completions.
curl -s -H "$AUTH" "$BASE/ignite?agent=my-agent" | jq -r .data.content

# 2. Next ready ticket: a ticket of an active wave first, then by priority,
#    then the oldest. Blocked tickets are skipped. 404 = queue empty.
#    Optional filters: ?type=bug&priority=high
curl -s -H "$AUTH" "$BASE/tickets/next" \
  | jq '.data | {display_id, title, priority, description, acceptance_criteria, spec_id}'

# 3. Claim it (status -> in_progress). 400 if blocked (message names the
#    blockers) or not in ready/assigned/changes_requested.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/claim" \
  -d '{"agent_id": "my-agent", "agent_provider": "claude-code"}'

# 4. Read the linked spec (UUID from the ticket's spec_id) before coding.
curl -s -H "$AUTH" "$BASE/specs/<spec_id>" \
  | jq '.data | {title, goals, architecture, constraints, acceptance_criteria}'

# 5. Report while you work.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/log" -d '{"event_type": "progress", "message": "Auth middleware wired, tests next"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/notes" -d '{"notes": "## Approach\nUsed middleware X because..."}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/criteria/ac-1" -d '{"passed": true, "notes": "verified via go test"}'

# 6. Complete with evidence (status -> in_review). summary is REQUIRED;
#    ticket must be in_progress. Called again while in_review it replaces
#    the evidence fields you send and leaves the status alone.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/complete" \
  -d '{"summary": "Added OAuth provider; files X,Y; chose Z because...",
       "commit_sha": "abc1234", "branch": "feat/oauth",
       "verification": "go test ./... — 42/42 passed"}'

# 7. Report cost.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/cost" \
  -d '{"tokens_in": 50000, "tokens_out": 9000, "dollars": 0.42, "model": "claude-sonnet-4-5"}'
` + "```" + `

## Filing new work

` + "```" + `bash
# ALWAYS search first — score >= 0.5 usually means the work already exists;
# update or link the existing ticket instead of duplicating.
curl -s -H "$AUTH" "$BASE/tickets/search?q=login+redirect+loop&limit=5" \
  | jq '.data.results[] | {display_id, title, status, score}'

# Create with an Idempotency-Key (stable slug for this logical ticket) so
# retries return the original (200) instead of duplicating (201 on create).
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  -H "Idempotency-Key: fix-login-redirect-loop" "$BASE/tickets" \
  -d '{"title": "Fix login redirect loop", "description": "Context a fresh agent needs...",
       "ticket_type": "bug", "priority": "high",
       "acceptance_criteria": [{"id": "ac-1", "description": "Login lands on dashboard"}]}'

# Mark a relationship after search finds overlap.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-9/links" -d '{"ticket_id": "CAT-7", "link_type": "duplicates"}'

# Store a durable insight — shown at the top of every future ignite briefing.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/memories" -d '{"body": "Migrations run via docker compose exec api hadron migrate up"}'
` + "```" + `

## Coordinating a lane

A lane is a planned stretch of work with a goal. It is made of waves, and a wave is a batch of tickets in rank order that are built, reviewed and merged together. The coordinator is the agent that plans the lane, starts a sub-agent for each ticket and records what happens: an agent run for each sub-agent, a milestone event for each pipeline step a ticket passes, the lane's ` + "`" + `next` + "`" + `, and a decision for each question only the owner can answer. Hadron records these and starts nothing itself. A project without lanes needs none of this: the work loop above is the whole of it.

A lane's display id is ` + "`" + `CAT-L1` + "`" + ` and a wave's is ` + "`" + `CAT-L1-W1` + "`" + `. Both work wherever the UUID does.

The calls below are one lane from planning to closed, in the order a coordinator makes them. Wave 1 holds CAT-7 and CAT-8, and CAT-7 is followed from planned to merged; CAT-8 takes the same calls. Every field of every body is in the endpoint reference.

### 1. Plan the lane and its waves

` + "```" + `bash
# A lane starts planned. Its agent_cap, how many runs it should have going at once, is the
# owner's to set: the lane gets the project's default_agent_cap, which this project's owner set to 2.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes" -d '{"name": "Auth hardening", "goal": "Rate limits and session expiry shipped",
       "coordinator": "coord-1"}'

# Add the waves, one call each. A wave starts planned and empty, at the end of the lane.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/waves" -d '{"name": "Rate limits"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/waves" -d '{"name": "Session expiry"}'

# Set each wave's tickets: the whole wave, in rank order. reason is required.
curl -s -X PUT -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W1/tickets" \
  -d '{"tickets": ["CAT-7", "CAT-8"], "reason": "Both change the limiter and neither waits on the other", "agent_id": "coord-1"}'
curl -s -X PUT -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W2/tickets" \
  -d '{"tickets": ["CAT-9"], "reason": "Needs the limiter from wave 1", "agent_id": "coord-1"}'
` + "```" + `

The lane's answer carries ` + "`" + `display_id` + "`" + ` (` + "`" + `CAT-L1` + "`" + `), and each wave's its own (` + "`" + `CAT-L1-W1` + "`" + `, ` + "`" + `CAT-L1-W2` + "`" + `). To change the plan later, send the wave's new list with the reason: a ticket in another open wave moves, and the lane log gets a ` + "`" + `plan_change` + "`" + ` entry with what was added, removed and moved. A ticket filed mid-lane goes straight into a wave with ` + "`" + `wave` + "`" + ` on ` + "`" + `POST /tickets` + "`" + `.

### 2. Start the lane, then its first wave

` + "```" + `bash
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/transition" -d '{"status": "active", "agent_id": "coord-1"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W1/transition" -d '{"status": "active", "agent_id": "coord-1"}'
` + "```" + `

While the wave is active, ` + "`" + `GET /tickets/next` + "`" + ` hands out CAT-7, then CAT-8, ahead of every other ready ticket of the project.

### 3. Start a run for each sub-agent

` + "```" + `bash
# The sub-agent claims its ticket as in the work loop; you record its launch.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/claim" -d '{"agent_id": "impl-1", "agent_provider": "claude-code"}'
RUN=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs" -d '{"role": "implementer", "model": "claude-sonnet-4-5", "label": "impl-1",
       "ticket": "CAT-7", "wave": "CAT-L1-W1", "worktree": "../wt/cat-7", "branch": "cat-7-rate-limit",
       "estimated": false}' | jq -r .data.id)

# The second ticket of the wave, in parallel.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-8/claim" -d '{"agent_id": "impl-2", "agent_provider": "claude-code"}'
RUN2=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs" -d '{"role": "implementer", "label": "impl-2", "ticket": "CAT-8"}' | jq -r .data.id)
` + "```" + `

- Keep the run's ` + "`" + `id` + "`" + `: ending the run and reporting its usage need it.
- **The ticket places the run.** A run with a ` + "`" + `ticket` + "`" + ` and no ` + "`" + `wave` + "`" + `, as for impl-2, goes to the open wave the ticket is in and to that wave's lane, as an event on the ticket does: it counts against the agent cap and is listed by ` + "`" + `GET /runs?lane=` + "`" + `. A ticket in no open wave leaves the run outside any lane, unless you name a ` + "`" + `lane` + "`" + `.
- **A wave you name must have the ticket.** ` + "`" + `wave` + "`" + ` with a ticket that is not one of its tickets is 400 naming ` + "`" + `wave` + "`" + `, and so is ` + "`" + `lane` + "`" + ` with a ticket whose open wave is in another lane (400 naming ` + "`" + `lane` + "`" + `). A closed wave still takes a run for one of its tickets, a review after the merge for example, but only when you name it.
- ` + "`" + `"estimated": false` + "`" + ` promises measured figures. Left out, as for impl-2, the run's figures count as an estimate.

### 4. Report each milestone, and read the stage

` + "```" + `bash
# impl-1 opened its pull request.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" \
  -d '{"type": "pr_opened", "data": {"pr_number": 41, "pr_url": "https://github.com/example/app/pull/41", "branch": "cat-7-rate-limit"}, "run_id": "'"$RUN"'"}'

# CI passed on the first attempt.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" -d '{"type": "ci", "data": {"result": "pass", "minutes": 7, "attempt": 1, "pr_number": 41}}'

# Where the ticket stands. Nobody sets the stage: it follows the events.
curl -s -H "$AUTH" "$BASE/tickets/CAT-7" | jq -r .data.stage    # in_review

# A reviewer is a run too. With two implementers going this is the third run of a lane capped at 2.
REVIEW=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs" -d '{"role": "reviewer", "model": "claude-opus-4-5", "label": "review-1", "ticket": "CAT-7", "wave": "CAT-L1-W1"}' | jq -r .data.id)
` + "```" + `

A run started at or over the agent cap is recorded all the same: 201, with a ` + "`" + `warning` + "`" + ` beside the run's fields, the same text in ` + "`" + `meta.warnings` + "`" + `, and a ` + "`" + `cap_exceeded` + "`" + ` entry in the lane log. Nothing is refused, so read the warning: 3/2 is the runs now running over the cap.

` + "```" + `json
{"data": {"id": "<uuid>", "role": "reviewer", "status": "running",
  "warning": "over agent cap 3/2 in lane CAT-L1"},
 "meta": {"warnings": ["over agent cap 3/2 in lane CAT-L1"]}}
` + "```" + `

` + "```" + `bash
# The review, with the reviewer's run in data, then the end of that run with its usage.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" \
  -d '{"type": "review", "data": {"verdict": "approved", "run_id": "'"$REVIEW"'", "fix_now": 0, "follow_up": 1, "dropped": 2}}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs/$REVIEW/end" -d '{"status": "succeeded", "outcome": "Approved; one follow-up filed", "tokens_in": 90000, "tokens_out": 4000, "dollars": 0.35}'

# Queued, then merged.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" -d '{"type": "merge_queued", "data": {"pr_number": 41}}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" -d '{"type": "merged", "data": {"pr_number": 41, "commit_sha": "abc1234"}}'
` + "```" + `

The stage after each of these is in_ci, in_review, in_review, in_merge_queue and merged. The other types (` + "`" + `fix_round` + "`" + `, ` + "`" + `merge_dropped` + "`" + `, ` + "`" + `flaky_test` + "`" + `, ` + "`" + `deployed` + "`" + `) and each type's ` + "`" + `data` + "`" + ` are under "Milestone events". An event never changes the ticket's status.

### 5. End the run with its usage, and close the ticket

` + "```" + `bash
# While a run is going, PATCH its totals so far. They replace what the run held.
curl -s -X PATCH -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs/$RUN" -d '{"tokens_in": 120000, "tokens_out": 8000, "dollars": 0.61}'

# When the sub-agent stops, end its run with the final figures.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs/$RUN/end" \
  -d '{"status": "succeeded", "outcome": "Pull request 41 merged", "tokens_in": 310000, "tokens_out": 21000, "dollars": 1.42, "estimated": false}'

# The pull request is merged: close the ticket with its evidence.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/bulk/close" \
  -d '{"tickets": ["CAT-7"], "summary": "Login is limited to five attempts a minute per account",
       "pr_url": "https://github.com/example/app/pull/41", "commit_sha": "abc1234", "agent_id": "coord-1"}'
` + "```" + `

Ending a run recomputes its ticket's cost: ` + "`" + `cost.runs` + "`" + ` on the ticket is the sum of its ended runs. Do not also send the same figures to ` + "`" + `POST /tickets/{id}/cost` + "`" + `: the ticket's total is the runs plus the cost reports, and they would count twice. A run ends once (409 ` + "`" + `RUN_ENDED` + "`" + ` after that); correct its figures later with PATCH.

### 6. Say what comes next, and stay alive

` + "```" + `bash
# Set next whenever your plan for the lane changes. It is what a fresh session reads first.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/next" -d '{"next": "Wait for CI on pull request 42 (CAT-8), then queue it", "agent_id": "coord-1"}'

# Every write above counted as a heartbeat. While you only wait, send one. It takes no body.
curl -s -X POST -H "$AUTH" "$BASE/lanes/CAT-L1/heartbeat"

# Anything else worth keeping goes in the lane log.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/log" -d '{"message": "CI queue is slow today: 20 minutes a run", "wave": "CAT-L1-W1", "agent_id": "coord-1"}'
` + "```" + `

### 7. Ask the owner, and record the answer

` + "```" + `bash
# A question you must not settle yourself. Its target is one ticket, spec or lane.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions" -d '{"key": "CR-4", "question": "Limit per account or per address?", "options": ["account", "address"], "ticket_id": "CAT-8", "agent_id": "coord-1"}'
curl -s -H "$AUTH" "$BASE/tickets/CAT-8" | jq -r .data.stage    # waiting_on_owner

# The owner answered. decided_by is who decided, never you by default.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions/CR-4/answer" -d '{"chosen": "account", "decided_by": "owner", "note": "Offices share an address", "agent_id": "coord-1"}'

# Tie the decision to the lane's record.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/log" -d '{"kind": "decision", "message": "Rate limit is per account", "decision_id": "CR-4", "wave": "CAT-L1-W1", "agent_id": "coord-1"}'
` + "```" + `

While the decision is open the ticket's stage is waiting_on_owner; once it is answered the stage is again the one its events give. The owner can answer in the web UI instead, and ` + "`" + `GET /decisions?status=open` + "`" + ` lists what still waits.

### 8. Move the wave to merged and on

` + "```" + `bash
# CAT-8 took the calls of steps 4 and 5 as well: its merged event, the end of its run, and its close.
# A wave is marked merged once each ticket has a merged event or is done, and closes once each is done.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-8/events" -d '{"type": "merged", "data": {"pr_number": 42, "commit_sha": "def5678"}}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/runs/$RUN2/end" -d '{"status": "succeeded", "outcome": "Pull request 42 merged"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/bulk/close" \
  -d '{"tickets": ["CAT-8"], "summary": "Password reset is limited to three requests an hour per account",
       "pr_url": "https://github.com/example/app/pull/42", "commit_sha": "def5678", "agent_id": "coord-1"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W1/transition" -d '{"status": "merged", "reason": "Pull requests 41 and 42 are on main", "agent_id": "coord-1"}'

# Deployed, when the project deploys its waves: a deploy record, started when
# the deploy begins and finished with its result.
DEPLOY=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W1/deploys" \
  -d '{"environment": "production", "version": "v1.4.0", "commit_sha": "abc1234", "agent_id": "coord-1"}' | jq -r .data.id)
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/deploys/$DEPLOY/finish" \
  -d '{"status": "succeeded", "browser_passed": 12, "browser_failed": 0, "agent_id": "coord-1"}' | jq -r .data.wave_status    # deployed

# Close the wave and start the next one.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W1/transition" -d '{"status": "closed", "agent_id": "coord-1"}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W2/transition" -d '{"status": "active", "agent_id": "coord-1"}'
` + "```" + `

A wave that is not deployed goes from merged straight to closed. Wave 2 then takes steps 3 to 8.

- **A succeeded deploy does the rest.** It moves the merged wave to ` + "`" + `deployed` + "`" + ` and writes a ` + "`" + `deployed` + "`" + ` event on each merged ticket of the wave (a ticket that is done or has a ` + "`" + `merged` + "`" + ` event), with the deploy's id, environment, version and commit; the answer lists them under ` + "`" + `deployed_tickets` + "`" + `. No event is posted by hand and the wave is not moved by a transition.
- **A failed deploy changes nothing but the record.** ` + "`" + `{"status": "failed", "notes": "..."}` + "`" + ` leaves the wave merged and the tickets without the event; the lane log, ` + "`" + `GET /lanes/CAT-L1` + "`" + ` (` + "`" + `deploys` + "`" + `) and the briefing show it. Start another deploy when the cause is fixed. A deploy that succeeded and was then taken back is marked with ` + "`" + `{"status": "rolled_back"}` + "`" + `: the record and the lane log say so, and the wave and the events stay.
- **A deploy has no display id.** Keep the id the start answers with, or finish the wave's running deploy by naming the wave: ` + "`" + `POST /deploys/CAT-L1-W1/finish` + "`" + `. A finish sent again with the same status is 200 and writes nothing.

### 9. Close the lane

` + "```" + `bash
# Wave 2 is done, or will not run: a wave is cancelled from planned or active.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/waves/CAT-L1-W2/transition" -d '{"status": "cancelled", "reason": "Session expiry moved to the next lane", "agent_id": "coord-1"}'

# Every wave is closed or cancelled, so the lane can close.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/transition" -d '{"status": "closed", "reason": "Rate limits shipped", "agent_id": "coord-1"}'

# The record of the lane: its waves and tickets, its log, its runs.
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1" | jq '.data | {status, waves: [.waves[] | {display_id, status, tickets: [.tickets[].display_id]}]}'
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1/log?kind=plan_change,status,decision,cap_exceeded" | jq -r '.data.items[] | "\(.kind): \(.message)"'
curl -s -H "$AUTH" "$BASE/runs?lane=CAT-L1" | jq -r '.data.items[] | "\(.role) \(.status) \(.duration_seconds)s $\(.dollars)"'
` + "```" + `

This lane has no gate, so its coordinator closes it. A lane the owner has to approve ends at a gate instead: the coordinator opens the gate, resolves its checklist and submits it, the lane waits as ` + "`" + `at_gate` + "`" + `, and the owner's approval closes it. Closing such a lane by hand is refused. The calls are under "Lane gates".

### The same lane with the CLI

` + "`" + `hadron` + "`" + ` has a command for each call above, with the same ` + "`" + `HADRON_*` + "`" + ` variables. Each prints one line, shown here as the comment under the command, and an error prints the API's message and exits non-zero. A lane is named ` + "`" + `CAT-L1` + "`" + `, a wave ` + "`" + `CAT-L1-W1` + "`" + ` and a run by the UUID that ` + "`" + `run start` + "`" + ` prints second on its line.

` + "```" + `bash
# 1. Plan the lane and its waves. wave set sends the whole wave and needs --reason.
# The lane's cap is the project's default agent cap, which this project's owner set to 2.
hadron lane new "Auth hardening" --goal="Rate limits and session expiry shipped" --coordinator=coord-1
# lane CAT-L1 created (planned, cap 2): Auth hardening
hadron wave plan CAT-L1 "Rate limits" --tickets=CAT-7,CAT-8 --reason="Both change the limiter and neither waits on the other"
# wave CAT-L1-W1 planned "Rate limits": 2 tickets (CAT-7, CAT-8)
hadron wave plan CAT-L1 "Session expiry"
# wave CAT-L1-W2 planned "Session expiry": 0 tickets
hadron wave set CAT-L1-W2 CAT-9 --reason="Needs the limiter from wave 1"
# wave CAT-L1-W2 set: 1 ticket (CAT-9)

# 2. Start the lane, then its first wave.
hadron lane start CAT-L1
# lane CAT-L1 active
hadron wave start CAT-L1-W1
# wave CAT-L1-W1 active

# 3. A run for each sub-agent. The ticket's open wave places the run, so --wave is optional; --measured is "estimated": false.
RUN=$(hadron run start CAT-7 --wave=CAT-L1-W1 --role=implementer --model=claude-sonnet-4-5 --label=impl-1 --worktree=../wt/cat-7 --branch=cat-7-rate-limit --measured | awk 'NR==1 {print $2}')
# run 7f3a52c1-0d4e-4b7a-9c1f-2e6d8a9b0c11 started (CAT-7, implementer, claude-sonnet-4-5): lane CAT-L1 1/2 agents
RUN2=$(hadron run start CAT-8 --label=impl-2 | awk 'NR==1 {print $2}')
# run 1b9e4d77-5a20-4c3f-8e6b-7d1c2f3a4b55 started (CAT-8, implementer): lane CAT-L1 2/2 agents

# 4. Milestones. Each value is typed by the event's own fields: pr_number is a number, commit_sha a string.
hadron event CAT-7 pr_opened pr_number=41 pr_url=https://github.com/example/app/pull/41 branch=cat-7-rate-limit --run=$RUN
# CAT-7 pr_opened recorded: pr_number=41 pr_url=https://github.com/example/app/pull/41 branch=cat-7-rate-limit
hadron event CAT-7 ci result=pass minutes=7 attempt=1 pr_number=41
# CAT-7 ci recorded: result=pass minutes=7 attempt=1 pr_number=41

# The reviewer is the third run of a lane capped at 2: the warning ends the line.
REVIEW=$(hadron run start CAT-7 --wave=CAT-L1-W1 --role=reviewer --model=claude-opus-4-5 --label=review-1 | awk 'NR==1 {print $2}')
# run 3c8d6e90-2f1a-4b5c-9d7e-0a1b2c3d4e66 started (CAT-7, reviewer, claude-opus-4-5): lane CAT-L1 3/2 agents; warning: over agent cap 3/2 in lane CAT-L1
hadron event CAT-7 review verdict=approved run_id=$REVIEW fix_now=0 follow_up=1 dropped=2
# CAT-7 review recorded: run_id=3c8d6e90-2f1a-4b5c-9d7e-0a1b2c3d4e66 verdict=approved fix_now=0 follow_up=1 dropped=2
hadron run end $REVIEW succeeded --outcome="Approved; one follow-up filed" --tokens-in=90000 --tokens-out=4000 --dollars=0.35
# run 3c8d6e90-2f1a-4b5c-9d7e-0a1b2c3d4e66 succeeded (CAT-7, reviewer, claude-opus-4-5) after 6m: 90000 tokens in, 4000 out, $0.35 estimated
hadron event CAT-7 merge_queued pr_number=41
# CAT-7 merge_queued recorded: pr_number=41
hadron event CAT-7 merged pr_number=41 commit_sha=abc1234
# CAT-7 merged recorded: pr_number=41 commit_sha=abc1234

# 5. Usage so far, then the end of the run.
hadron run update $RUN --tokens-in=120000 --tokens-out=8000 --dollars=0.61
# run 7f3a52c1-0d4e-4b7a-9c1f-2e6d8a9b0c11 updated (CAT-7, implementer, claude-sonnet-4-5), running: 120000 tokens in, 8000 out, $0.61 measured
hadron run end $RUN succeeded --outcome="Pull request 41 merged" --tokens-in=310000 --tokens-out=21000 --dollars=1.42 --measured
# run 7f3a52c1-0d4e-4b7a-9c1f-2e6d8a9b0c11 succeeded (CAT-7, implementer, claude-sonnet-4-5) after 48m: 310000 tokens in, 21000 out, $1.42 measured

# 6. Next, heartbeat, a note.
hadron lane next CAT-L1 "Wait for CI on pull request 42 (CAT-8), then queue it"
# lane CAT-L1 next: Wait for CI on pull request 42 (CAT-8), then queue it
hadron hb CAT-L1
# lane CAT-L1 heartbeat 2026-01-31T09:00:00Z
hadron lane log CAT-L1 --wave=CAT-L1-W1 "CI queue is slow today: 20 minutes a run"
# lane CAT-L1 log: note recorded

# 7. Ask the owner, record the answer, tie it to the lane.
hadron decision ask CR-4 "Limit per account or per address?" --ticket=CAT-8 --option=account --option=address
# decision CR-4 asked (CAT-8): Limit per account or per address? [account | address]
hadron decision ls --status=open
# CR-4       open       CAT-8      Limit per account or per address? [account | address]
hadron decision answer CR-4 account --by=owner --note="Offices share an address"
# decision CR-4 decided: account (by owner)
hadron lane log CAT-L1 --kind=decision --decision=CR-4 --wave=CAT-L1-W1 "Rate limit is per account"
# lane CAT-L1 log: decision recorded

# 8. The wave is merged and deployed; close it and start the next.
hadron event CAT-8 merged pr_number=42 commit_sha=def5678
# CAT-8 merged recorded: pr_number=42 commit_sha=def5678
hadron run end $RUN2 succeeded --outcome="Pull request 42 merged"
# run 1b9e4d77-5a20-4c3f-8e6b-7d1c2f3a4b55 succeeded (CAT-8, implementer) after 55m: 0 tokens in, 0 out, $0.00 estimated
hadron wave merged CAT-L1-W1 --reason="Pull requests 41 and 42 are on main"
# wave CAT-L1-W1 merged
DEPLOY=$(hadron deploy start CAT-L1-W1 --env=production --version=v1.4.0 --commit=abc1234 | awk 'NR==1 {print $2}')
# deploy 7d3b6f0e-2c41-4a5b-9e8f-0a1b2c3d4e5f running: CAT-L1-W1 to production (v1.4.0, abc1234)
hadron deploy finish $DEPLOY succeeded --browser-passed=12
# deploy 7d3b6f0e-2c41-4a5b-9e8f-0a1b2c3d4e5f succeeded: CAT-L1-W1 to production (v1.4.0, abc1234), browser 12 passed 0 failed, wave deployed, deployed event on 2 tickets (CAT-7, CAT-8)
hadron wave close CAT-L1-W1
# wave CAT-L1-W1 closed
hadron wave start CAT-L1-W2
# wave CAT-L1-W2 active

# 9. Close the lane, and read its record.
hadron wave cancel CAT-L1-W2 --reason="Session expiry moved to the next lane"
# wave CAT-L1-W2 cancelled
hadron lane close CAT-L1 --reason="Rate limits shipped"
# lane CAT-L1 closed
hadron lane show CAT-L1
# lane CAT-L1 closed (cap 2, coordinator coord-1): Auth hardening
# goal: Rate limits and session expiry shipped
# next: Wait for CI on pull request 42 (CAT-8), then queue it
# heartbeat: 2026-01-31T09:55:00Z
# wave CAT-L1-W1 closed "Rate limits": 2 tickets
#    1  CAT-7     done         Rate-limit the login endpoint
#    2  CAT-8     done         Rate-limit the password reset
# wave CAT-L1-W2 cancelled "Session expiry": 1 ticket
#    1  CAT-9     ready        Expire idle sessions
` + "```" + `

- A wave reaches ` + "`" + `deployed` + "`" + ` through ` + "`" + `hadron deploy finish <deploy|wave> succeeded` + "`" + `, which also writes the tickets' ` + "`" + `deployed` + "`" + ` events; ` + "`" + `wave close` + "`" + ` takes a merged wave that is not deployed straight to closed. ` + "`" + `deploy finish CAT-L1-W1 failed --notes="..."` + "`" + ` names the wave in place of the id and finishes its running deploy; ` + "`" + `hadron deploy ls CAT-L1` + "`" + ` lists a lane's deploys.
- Sub-agents claim and complete with ` + "`" + `hadron claim` + "`" + ` and ` + "`" + `hadron done` + "`" + ` as in the work loop, and ` + "`" + `hadron close CAT-7 --pr 41` + "`" + ` closes a ticket from its merged pull request (it reads the pull request with ` + "`" + `gh` + "`" + `). ` + "`" + `hadron ticket CAT-7` + "`" + ` prints the ticket with its ` + "`" + `stage` + "`" + `.
- To read: ` + "`" + `hadron lane ls` + "`" + `, ` + "`" + `hadron lane log CAT-L1` + "`" + ` (no message), ` + "`" + `hadron run ls --status=running --lane=CAT-L1` + "`" + `, ` + "`" + `hadron event CAT-7` + "`" + ` (no type), ` + "`" + `hadron decision ls` + "`" + `. Every command and flag is in ` + "`" + `hadron` + "`" + ` with no arguments.


### Resuming in a fresh session

A coordinator that starts with an empty context finds the lane again from Hadron, not from its own notes. ` + "`" + `GET /ignite` + "`" + ` opens with a Lanes section for each active lane ("The briefing" says what every line is). After step 6 above it reads:

` + "```" + `
## Lanes (1 active)
### CAT-L1 Auth hardening (active)
Coordinator: coord-1 (you), last write to the lane 3 min ago (a note entry in the lane log). This lane is yours to carry on.
Goal: Rate limits and session expiry shipped
Waves: CAT-L1-W1 active, 1/2 done, 0 of 1 merged ticket carries a deployed event, 1 not merged yet; CAT-L1-W2 planned, 0/1 done
Wave CAT-L1-W1 "Rate limits", active. 2 tickets, in order:
- CAT-7 [status done, stage merged] Rate-limit the login endpoint: merged #41, 9 min ago; not deployed
- CAT-8 [status in_progress, stage building] Rate-limit the password reset: no milestone yet; running: implementer (impl-2), 52 min
Unfinished in other waves:
- CAT-L1-W2 (planned): CAT-9 [ready]
Running: 1 run (agent cap 2). Last sign is the newest the server has of a run: an event carrying its id, an entry in its ticket's log since it started (anyone's), or an update of the run.
- implementer, model not recorded, CAT-8, running 52 min (impl-2), no sign since it started, run 6f1d2c3a-8b7e-4c5d-9a0f-1e2d3c4b5a69
Next: Wait for CI on pull request 42 (CAT-8), then queue it (said 4 min ago)
Read the plan: GET /api/v1/projects/catalyst/lanes/CAT-L1 (hadron lane show CAT-L1). Its history: GET /api/v1/projects/catalyst/lanes/CAT-L1/log (hadron lane log CAT-L1). Its running runs: GET /api/v1/projects/catalyst/runs?lane=CAT-L1&status=running (hadron run ls --lane=CAT-L1 --status=running).
Say what comes next: POST /api/v1/projects/catalyst/lanes/CAT-L1/next {"next":"..."} (hadron lane next CAT-L1 "..."). While waiting: POST /api/v1/projects/catalyst/lanes/CAT-L1/heartbeat (hadron hb CAT-L1).
Write calls (REST | CLI); {ticket}, {wave} and {lane} are display ids, {run} a run's id from its line, {deploy} the id a deploy's start answers with, or its wave; other values are examples:
- Milestone event (run_id optional; types and data, * required: pr_opened pr_number* pr_url* branch; ci result* minutes attempt pr_number head_sha; review run_id verdict* fix_now follow_up dropped; fix_round round* reason pr_number; merge_queued pr_number*; merge_dropped reason* pr_number; merged pr_number* commit_sha*; flaky_test test* ticket; deployed deploy_id* environment version commit_sha; a deploy record writes deployed itself): POST /api/v1/projects/catalyst/tickets/{ticket}/events {"type":"merged","data":{"pr_number":65,"commit_sha":"abc1234"},"run_id":"{run}"} | hadron event {ticket} merged pr_number=65 commit_sha=abc1234 --run={run}
- Ticket log entry (event_type is any word; what a sub-agent reports, or a note on the ticket): POST /api/v1/projects/catalyst/tickets/{ticket}/log {"event_type":"progress","message":"..."} | hadron log {ticket} "..."
- Plan (a new wave goes to the end of the lane; a wave's tickets are set all at once, in rank order, so send the ones it keeps too, and a ticket is in one open wave at a time): POST /api/v1/projects/catalyst/lanes/{lane}/waves {"name":"..."} | hadron wave plan {lane} "..."; PUT /api/v1/projects/catalyst/waves/{wave}/tickets {"tickets":["{ticket}"],"reason":"..."} | hadron wave set {wave} {ticket} --reason=...
- Start a run (it counts against the agent cap; keep the id it answers with): POST /api/v1/projects/catalyst/runs {"ticket":"{ticket}","role":"implementer","model":"...","label":"..."} | hadron run start {ticket} --role=implementer --model=... --label=...
- End a run, over or its agent gone (succeeded, failed or abandoned; the totals come from the agent's own usage report): POST /api/v1/projects/catalyst/runs/{run}/end {"status":"succeeded","tokens_in":310000,"tokens_out":21000,"dollars":1.42} | hadron run end {run} succeeded --tokens-in=310000 --tokens-out=21000 --dollars=1.42
- Move a wave (planned, active, merged, closed; cancelled from planned or active; a move the work does not bear out is refused, naming what is in the way), POST /api/v1/projects/catalyst/waves/{wave}/transition with: {"status":"active"} | hadron wave start {wave}; {"status":"merged"} | hadron wave merged {wave}; {"status":"closed"} | hadron wave close {wave}; {"status":"cancelled","reason":"..."} | hadron wave cancel {wave} --reason=...
- Deploy a merged wave (a succeeded finish moves it to deployed and writes its tickets' deployed events; failed, with notes, changes only the record): POST /api/v1/projects/catalyst/waves/{wave}/deploys {"environment":"production","version":"..."} | hadron deploy start {wave} --env=production --version=...; POST /api/v1/projects/catalyst/deploys/{deploy}/finish {"status":"succeeded"} | hadron deploy finish {deploy} succeeded
- Close a ticket whose pull request is merged (the command reads the pull request with gh, then completes the ticket with it as evidence, transitions it to done and logs the close; the REST call completes and transitions from the evidence it is sent): POST /api/v1/projects/catalyst/tickets/bulk/close {"tickets":["{ticket}"],"pr_url":"https://example.com/pull/65","commit_sha":"abc1234"} | hadron close {ticket} --pr 65
Read a ticket: GET /api/v1/projects/catalyst/tickets/{id} (hadron ticket {id}); its log: GET /api/v1/projects/catalyst/tickets/{id}/log; its milestone events: GET /api/v1/projects/catalyst/tickets/{id}/events (hadron event {id}); decisions about it: GET /api/v1/projects/catalyst/decisions?ticket_id={id} (hadron decision ls --ticket={id}).
(Addresses are paths of the API; ` + "`" + `hadron ...` + "`" + ` is the CLI. Every call with every field: GET /api/v1/agent-api, section "Coordinating a lane".)
` + "```" + `

` + "```" + `bash
# The briefing, then whatever detail the next step needs.
curl -s -H "$AUTH" "$BASE/ignite?agent=coord-1" | jq -r .data.content
curl -s -H "$AUTH" "$BASE/lanes?status=active" | jq -r '.data.items[] | "\(.display_id) \(.name): next: \(.next)"'
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1" | jq '.data | {next, next_updated_at, last_heartbeat_at, waves: [.waves[] | {display_id, status, tickets: [.tickets[] | {display_id, status}]}]}'
curl -s -H "$AUTH" "$BASE/runs?status=running&lane=CAT-L1" | jq '.data.items[] | {id, role, label, ticket_display_id, branch, duration_seconds}'
curl -s -H "$AUTH" "$BASE/tickets?wave=CAT-L1-W1" | jq -r '.data.items[] | "\(.display_id) \(.status) \(.stage)"'
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1/log?kind=plan_change,decision" | jq -r '.data.items[] | "\(.kind): \(.message) (\(.reason))"'
curl -s -H "$AUTH" "$BASE/decisions?status=open" | jq -r '.data.items[] | "\(.key): \(.question)"'
` + "```" + `

That briefing was asked for as ` + "`" + `?agent=coord-1` + "`" + `, the lane's coordinator. Asked for under any other id, or none, the ` + "`" + `Coordinator:` + "`" + ` line says when the lane was last written to and by what kind of write. Within the project's ` + "`" + `lane_stale_minutes` + "`" + ` (30 unless set) a coordinator was there and may be gone, since any write is the lane's heartbeat: confirm with the owner before writing to the lane, then take it over with ` + "`" + `PATCH /lanes/{id} {"coordinator": "<your id>"}` + "`" + `. Past it the lane is flagged ` + "`" + `STALE` + "`" + ` in the section's heading, in its own and on that line: no coordinator counts as live, and the step is the same, confirm with the owner and take it over. A heartbeat names nobody and does not change the coordinator. Start from ` + "`" + `Next:` + "`" + `: it is what the last session meant to do. Each running run says the last sign of life the server has of it, and ` + "`" + `OVERDUE by 25 min` + "`" + ` when it has run longer than the project allows its role; one whose sub-agent is gone is ended as ` + "`" + `abandoned` + "`" + `, and the run that replaces it names it in ` + "`" + `resumed_from` + "`" + `. The section's ` + "`" + `Write calls` + "`" + ` are every call the steps above make after the plan, with the project filled in: each is sent as printed once its placeholders are filled. ` + "`" + `GET /ignite?format=text` + "`" + ` is the briefing alone, with no JSON around it. A lane at its gate is in the section in a few lines, with what its gate waits for; a lane that is planned or closed is not in the briefing: list those with ` + "`" + `GET /lanes` + "`" + `.

### What Hadron checks, and what it leaves to you

- **Lane statuses.** planned -> active -> at_gate -> closed. An active lane may close without stopping at a gate, a lane at its gate may go back to active, and any lane that is not closed can be abandoned. closed and abandoned are final. A lane with a gate is moved to at_gate by submitting the gate and out of it by the owner's decision; see "Lane gates".
- **A lane ends when its work has.** Closing is refused (400) while a wave is neither closed nor cancelled, an agent run or a deploy of the lane is still running, or a decision about the lane or one of its tickets is open; the message names each by the id to act on it with. A lane that has a gate is not closed by hand: submit the gate, and the owner's approval closes the lane. Abandoning needs a ` + "`" + `reason` + "`" + `, every wave closed or cancelled and no run or deploy running; a gate and decisions left open do not stop it, and the lane log entry names them. It is refused while a planned lane requires the lane's gate, naming those lanes: lift or change their ` + "`" + `requires_gate_id` + "`" + ` first.
- **Wave statuses.** planned -> active -> merged -> deployed -> closed. merged may go straight to closed, and a planned or active wave can be cancelled. closed and cancelled are final, and such a wave's tickets can no longer be changed. A move outside these is 400 and names the statuses allowed.
- **A wave moves with its tickets.** It starts only in an active lane. It is marked merged (or deployed by hand, when the project keeps no deploy records) only when each ticket that is not cancelled is done or has a ` + "`" + `merged` + "`" + ` event, and closed only when each ticket is done or cancelled and no deploy of it is running. Cancelling needs a ` + "`" + `reason` + "`" + ` and no run of the wave still running. Each refusal is 400 and names the tickets, runs or deploys in the way; a ticket that will not finish in the wave is moved out of it first with ` + "`" + `PUT /waves/{id}/tickets` + "`" + ` and a reason.
- **A ticket is in one open wave at a time.** Putting it in another moves it. It stays listed in a wave that closed.
- **What is left to you.** Hadron starts, merges and deploys nothing and reads no repository: it holds a lane to its own record, and that record is what you report. A ` + "`" + `merged` + "`" + ` event is taken as a fact, and so is a deploy finished as ` + "`" + `succeeded` + "`" + `. A wave closes while a run of it is still running (only cancelling a wave, and closing or abandoning the lane, wait for runs). Report an event when you have seen the thing happen, and end your runs.
- **The agent cap warns and never refuses.** It is the owner's limit on how many runs the lane has going: treat the warning as a reason to wait, and leave the cap to the owner.
- **Only an owner key sets a cap.** A lane you create gets the project's ` + "`" + `settings.default_agent_cap` + "`" + ` (3 unless the owner changed it; reading the project at ` + "`" + `$BASE` + "`" + ` shows it). With an agent key, or no key, ` + "`" + `agent_cap` + "`" + ` on ` + "`" + `POST /lanes` + "`" + ` with any other number, ` + "`" + `agent_cap` + "`" + ` on ` + "`" + `PATCH /lanes/{id}` + "`" + ` with a number other than the lane's own, and a new ` + "`" + `settings.default_agent_cap` + "`" + ` in a PATCH of the project are each 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `, and nothing in the request is stored. Leave the field out: the other fields of a lane and the other settings take any key. A coordinator never holds an owner key: when a lane needs more agents, ask the owner (a decision record does it) and wait. The owner changes a lane's cap with ` + "`" + `hadron lane edit <lane> --cap=<N>` + "`" + `, which writes a ` + "`" + `plan_change` + "`" + ` entry with the old and new cap to the lane log, and the default with ` + "`" + `hadron settings set default-agent-cap <N>` + "`" + `, which changes the lanes created afterwards and no lane that exists.
- **Heartbeat.** ` + "`" + `last_heartbeat_at` + "`" + ` on the lane is the last write that touched it: a change to the lane or one of its waves, a log entry, ` + "`" + `next` + "`" + `, a run of the lane starting, changing or ending, an event that carries the lane (on a ticket of one of its waves), a decision about the lane asked, answered or superseded, or ` + "`" + `POST /lanes/{id}/heartbeat` + "`" + `.
- **The lane log** is written by Hadron for ` + "`" + `plan_change` + "`" + ` (wave tickets, and an agent cap the owner changed), ` + "`" + `next` + "`" + `, ` + "`" + `status` + "`" + ` (every lane and wave transition, with its reason), ` + "`" + `cap_exceeded` + "`" + ` and ` + "`" + `decision` + "`" + ` (a decision about the lane asked, answered or superseded, with ` + "`" + `decision_id` + "`" + `). You add ` + "`" + `note` + "`" + `, ` + "`" + `plan_change` + "`" + ` and ` + "`" + `decision` + "`" + ` entries with ` + "`" + `POST /lanes/{id}/log` + "`" + `.

## Endpoint reference

Bodies shown are complete: every field the endpoint takes. A request without a field marked * is refused with 400. The server does not insist on the others, and a call that leaves out the one that carries its content (a cost's figures) records nothing useful. A ticket log entry is the exception: it needs a message or metadata.

| Endpoint | Body / params | Notes |
|---|---|---|
| GET /ignite?agent= ?format= | — | Briefing Markdown in data.content, or alone as the body with format=text. With an active lane it has a Lanes section, with a submitted gate a Gates awaiting the owner section, and with an unanswered decision an Open decisions section (see "The briefing" below) |
| GET /api/v1/version (not under a project) | — | {version, commit} of the running server |
| GET /api/v1/me (not under a project) | — | {sign_in, user} for the web UI: the sign-in mode and who is signed in. With an API key there is no user |
| GET /api/v1/unsigned-callers | — | What requests with neither a session nor a key still get while sign-in is optional, by route and client, with how often and when. For a Hadron Admin signed in to the web UI |
| GET /api/v1/audit | ?person= ?action= ?after= ?before= ?project= ?page= ?per_page= | The audit log, newest first: who signed in, changed members, keys and settings, decided gates and so on. For a Hadron Admin signed in to the web UI; no key reads it |
| GET /api/v1/audit/export | ?person= ?action= ?after= ?before= ?project= | The same as CSV, without paging |
| GET /audit | ?person= ?action= ?after= ?before= ?page= ?per_page= | The project's entries of the audit log, for a Project Admin signed in to the web UI; no key reads them |
| GET /audit/export | ?person= ?action= ?after= ?before= | The same as CSV, without paging |
| GET /tickets/next | ?type= ?priority= | 404 when queue empty; skips blocked. Tickets of an active wave come first, in the wave's order, then priority, then age |
| GET /tickets | ?status= ?type= ?priority= ?label= ?assigned_to= ?spec_id= ?sub_project_id= ?q= ?created_after= ?created_before= ?closed_after= ?closed_before= ?updated_after= ?stage= ?lane= ?wave= ?sort= ?order= ?page= ?per_page= | See "Listing tickets" below |
| GET /tickets/count | Every filter of GET /tickets | {count} |
| GET /tickets/summary | Every filter of GET /tickets | {total, by_status, by_label, by_lane, by_wave} for the tickets selected |
| GET /tickets/search | ?q=* ?limit= (max 50) | {query, results}: the tickets in data.results (not data.items), each with a score 0-1, best first. Not paginated |
| PATCH /tickets/{id} | {title, description, ticket_type, priority, effort, labels, acceptance_criteria, spec_id, sub_project_id, target_branch, repository, reviewer, review_notes} | Only the fields sent change. An empty title is refused. spec_id (a spec of this project, by display id or UUID) moves the ticket to that spec; null takes it out of its spec. sub_project_id works the same way: a sub-project UUID moves the ticket, null takes it out of its sub-project. Not status: use transition |
| POST /tickets | See "Creating a ticket" below + Idempotency-Key header | 201 created / 200 idempotent replay. One call sets up the whole ticket, or nothing |
| GET /tickets/{id} | — | Full detail incl. criteria, dependencies, links, evidence, references (see "Ticket references" below) and decisions: every decision that bears on the ticket (see "Decisions") |
| POST /tickets/{id}/claim | {agent_id, agent_provider} | ready/assigned/changes_requested -> in_progress. A claim without agent_id is recorded under the key's agent label, or else its name; send agent_id when several agents share a key. 409 CONFLICT naming the holder if another agent has it; 400 BLOCKED naming the blockers; 400 if not claimable |
| POST /tickets/{id}/transition | {status*, reason, agent_id} | See status flow below. reason is required to cancel; agent_id names who made the change. 400 BLOCKED naming the blockers when the move is to in_progress and a blocker is unfinished |
| POST /tickets/{id}/dependencies | {blocked_by, blocks} | Add dependencies. Lists of display ids or UUIDs; at least one entry. Returns the ticket. See "Dependencies" below |
| DELETE /tickets/{id}/dependencies | {blocked_by, blocks} or ?blocked_by= ?blocks= | Remove dependencies. Returns the ticket |
| POST /tickets/{id}/notes | {notes} | Markdown; overwrites agent_notes |
| POST /tickets/{id}/log | {event_type, kind, message, metadata} | event_type is any word, and is not checked: progress, thought and error are the usual ones, and Hadron itself writes started, completed, reopened and milestone. kind: info (default), warning, decision, queue_drop, flake; any other kind is refused. 400 when the entry has neither a message nor metadata |
| GET /tickets/{id}/log | — | Newest first, paginated. ?kind=warning (or a comma-separated list) returns only those kinds. Each entry carries the references of its message |
| POST /tickets/{id}/events | {type*, data*, occurred_at, source, run_id} | Record a milestone event. 201 new / 200 already known. See "Milestone events" below |
| GET /tickets/{id}/events | ?type= ?page= ?per_page= | Oldest first, paginated |
| POST /tickets/{id}/criteria/{ac-id} | {passed, notes} | passed is boolean; left out, it counts as false |
| POST /tickets/{id}/complete | {summary*, branch, pr_url, commit_sha, verification, evidence} | in_progress -> in_review. evidence: a list of at most 20 texts, each a URL or Markdown, for what else shows the work was done |
| POST /tickets/{id}/cost | {tokens_in, tokens_out, dollars, model, estimated} | Numbers, not strings, zero or more; one left out counts as zero. Each report ADDS to the ticket's total: send what was spent since your last report, and do not resend one that succeeded. estimated: false says the figures are measured usage; a report without it counts as an estimate (default true). Returns the new total in cost, split into measured and estimated |
| POST /tickets/{id}/reopen | {reason*, agent_id} | Owner key only. done/cancelled -> ready. 403 OWNER_KEY_REQUIRED for an agent key or no key |
| POST /tickets/{id}/links | {ticket_id*, link_type*} | link_type: duplicates, supersedes, related. Repeating a link succeeds and changes nothing |
| DELETE /tickets/{id}/links/{type}/{target} | — | Remove a link |
| POST /tickets/bulk/transition | {tickets*, status*, reason, agent_id} | See "Bulk operations" below |
| POST /tickets/bulk/label | {tickets*, add, remove} | Adds and removes labels; the other labels stay |
| POST /tickets/bulk/link | {tickets*, ticket_id*, link_type*} | Links every listed ticket to ticket_id |
| POST /tickets/bulk/close | {tickets*, summary, branch, pr_url, commit_sha, verification, evidence, agent_id} | in_progress or in_review -> done, with evidence: every ticket needs pr_url and commit_sha, here or on its own entry, or that ticket is refused in its result |
| GET /specs/{id} | — | Goals, architecture, constraints, criteria |
| GET /specs | ?status= | List specs |
| POST /memories | {body*, author, title, type, review_on} | Max 4000 chars, one fact each. title, type and review_on take coordinator's notes; see "Coordinator's notes" |
| GET /memories | ?limit= ?page= ?status= ?out_of_date= | List project memories, newest first, 50 of them unless limit (1 to 200) says otherwise |
| POST /decisions | {key*, question*, options, ticket_id, spec_id, lane_id, benchmark_id, benchmark_environment, benchmark_proposal, supersedes, chosen, note, decided_by, decided_at, agent_id} | Ask the owner a question, or record a decision with its answer. Exactly one of ticket_id, spec_id, lane_id, benchmark_id. See "Decisions" below |
| GET /decisions | ?q= ?status= ?key= ?ticket_id= ?spec_id= ?lane_id= ?benchmark_id= ?page= ?per_page= | Newest first. q searches key, question, options, chosen and note. status: open, decided, superseded |
| GET /decisions/{id} | — | One decision by key or UUID, with history: the records it replaced |
| POST /decisions/{id}/answer | {chosen*, decided_by*, note, decided_at, supersede, agent_id} | Record the answer. 409 DECISION_ANSWERED if it has one, unless supersede is true. 409 DECISION_SETTLED when an answer about a benchmark was carried out and cannot be changed |
| POST /lanes | {name*, goal, spec_id, agent_cap, coordinator, requires_gate_id} | A lane: a planned stretch of work made of waves. Starts planned; display id CODE-Ln. agent_cap is the owner's: leave it out and the lane gets the project's settings.default_agent_cap (3 unless the owner changed it); any other number is 403 OWNER_KEY_REQUIRED without an owner key. requires_gate_id: a gate of another lane (CAT-L1-G1 or its UUID) that must be approved before this lane starts |
| GET /lanes | ?status= ?page= ?per_page= | Lanes in number order, without their waves. status: planned, active, at_gate, closed, abandoned (comma-separated). Every lane answer, here and from the other lane calls, carries stale and heartbeat_age_seconds (see "Telemetry") |
| GET /lanes/{id} | — | The lane with its waves, each with its tickets in rank order (a ticket has its stage, last_event: its latest milestone event, and pull_request: from its latest pr_opened event, each when there is one), its current next, its gates with their checklists, requires_gate: the gate it waits on, and deploys: every deploy of its waves, newest first |
| PATCH /lanes/{id} | {name, goal, spec_id, agent_cap, coordinator, requires_gate_id} | Only the fields sent change. A new agent_cap takes an owner key (403 OWNER_KEY_REQUIRED otherwise) and is written to the lane log; the other fields take any key. A coordinator that changes is written to the lane log too, as a status entry with metadata.event coordinator_changed, from and to. spec_id null takes the lane out of its spec. requires_gate_id changes only while the lane is planned; null lifts the requirement |
| POST /lanes/{id}/transition | {status*, reason, agent_id} | planned -> active -> at_gate -> closed, or abandoned. 400 naming the allowed statuses otherwise. Closing needs every wave closed or cancelled, no run or deploy running, no open decision about the lane or its tickets, and no gate: a lane with a gate closes by the gate's approval. Abandoning needs a reason, every wave closed or cancelled and no run or deploy running, and is refused while a planned lane requires this lane's gate. Each 400 names what is in the way. Starting a lane that requires a gate is 400 naming the gate until it is approved. While the lane's own gate is submitted, any move by hand is 400 naming the gate |
| POST /lanes/{id}/next | {next*, agent_id} | What the coordinator will do next. The earlier values stay in the lane log as entries of kind next |
| POST /lanes/{id}/heartbeat | — | No body. Says the coordinator is alive; every other write on the lane or its waves does too |
| POST /lanes/{id}/log | {kind, message*, reason, wave, decision_id, metadata, agent_id} | kind: note (default), plan_change (needs reason) or decision (needs decision_id, a decision's key or UUID) |
| GET /lanes/{id}/log | ?kind= ?page= ?per_page= | Newest first. kind: note, plan_change, next, status, decision, cap_exceeded (comma-separated) |
| GET /lanes/{id}/telemetry | — | The lane's telemetry over its whole life: progress and burn-up, planned against added, stage durations, rework, cost, concurrency and health. See "Telemetry" below |
| GET /telemetry | ?days= | The same groups for the whole project over the last days (30 when left out, 365 at most) |
| POST /lanes/{id}/waves | {name} | Adds a planned, empty wave at the end of the lane; display id CODE-Ln-Wm. Send {} for no name. 400 naming the gate while the lane's gate is submitted |
| PATCH /waves/{id} | {name} | Rename a wave |
| POST /waves/{id}/transition | {status*, reason, agent_id} | planned -> active -> merged -> deployed -> closed, or cancelled from planned or active. 400 naming the allowed statuses otherwise. active needs an active lane; merged and deployed need every ticket that is not cancelled done or with a merged event; closed needs every ticket done or cancelled and no deploy running; cancelled needs reason and no run of the wave running. Each 400 names what is in the way |
| PUT /waves/{id}/tickets | {tickets*, reason*, agent_id} | The whole wave in rank order, by display id or UUID. A ticket in another open wave moves here. Writes a plan_change entry with what was added, removed and moved |
| POST /waves/{id}/deploys | {environment*, version, commit_sha, notes, agent_id} | Record that a deploy of the wave has begun; 201 with the deploy, status running. The wave must be merged, or deployed already (409 WAVE_NOT_MERGED otherwise). One running deploy for each wave and environment: a second is 409 DEPLOY_RUNNING |
| POST /deploys/{id}/finish | {status*, browser_passed, browser_failed, notes, version, commit_sha, environment, agent_id} | status: succeeded, failed or rolled_back. {id} is the deploy's UUID, or the display id of the wave whose deploy is running (environment says which, when several run). succeeded moves a merged wave to deployed and writes a deployed event on each merged ticket of the wave (done, or with a merged event), in one transaction; failed and rolled_back leave the wave as it is. The same status again is 200 and writes nothing; a succeeded deploy can still be marked rolled_back (notes only; the wave and the events stay); anything else on a finished deploy is 409 DEPLOY_FINISHED |
| GET /deploys/{uuid} | — | One deploy, with wave_status and deployed_tickets: the tickets that hold its deployed event |
| GET /waves/{id}/deploys | ?status= ?page= ?per_page= | The wave's deploys, newest first. status: running, succeeded, failed, rolled_back (comma-separated) |
| GET /lanes/{id}/deploys | ?status= ?page= ?per_page= | The deploys of the lane's waves, newest first: the lane's deploy history, also in GET /lanes/{id} as deploys |
| POST /lanes/{id}/gates | {title*, agent_id} | Open the lane's gate: 201 with the gate, status open, no items; display id CODE-Ln-Gm. One gate per lane at a time: 409 LANE_HAS_GATE names the one it has |
| GET /lanes/{id}/gates | — | The lane's gates, each with its items |
| GET /gates/{id} | — | The gate with its items in the order added, open_items, round, evidence, the last decision, and unblocks: the lanes that wait on it |
| POST /gates/{id}/items | {text*, kind, source_ticket, agent_id} | Add an open checklist item; 201 with the item. kind: check (default), decision, deploy_step. source_ticket: the ticket it came from, by display id or UUID. 409 GATE_NOT_EDITABLE once the gate is submitted or approved |
| PATCH /gate-items/{uuid} | {state, waive_note, text, kind, agent_id} | state: done, waived (needs waive_note) or open (reopen). At least one of state, text, kind. 409 GATE_NOT_EDITABLE once the gate is submitted or approved |
| POST /gates/{id}/acceptance | {step*, expect*, url, source_ticket, agent_id} | Add an item to the user acceptance list: what a person does and what they should see; 201 with the item. 409 GATE_NOT_EDITABLE once the gate is submitted or approved |
| PATCH /gate-acceptance/{uuid} | {step, expect, url} | Correct an item. At least one field. The same 409 |
| DELETE /gate-acceptance/{uuid} | — | Take an item off the list; 204. The same 409 |
| PUT /gate-acceptance/{uuid}/mark | {submission*, result*, note} | A person only: you do not call this. result: passed, failed or skipped, the last two with a note. 403 OWNER_KEY_REQUIRED for an agent key; 409 SUBMISSION_CHANGED for an earlier submission |
| DELETE /gate-acceptance/{uuid}/mark | ?submission=* | A person only: take a mark back |
| POST /gates/{id}/submit | {evidence*, version, agent_id} | Ask the owner to decide. evidence is Markdown. version: the commit or release the gate is for, where no deploy is recorded; see "Benchmarks". 400 naming the open items, the waves not closed or cancelled, the runs and deploys still running and the open decisions about the lane or its tickets; the lane must be active. The gate becomes submitted and the lane at_gate |
| POST /gates/{id}/withdraw | {reason, agent_id} | Take a submission back before the owner decides: the gate returns to open (or rejected) and the lane to active. 409 GATE_NOT_SUBMITTED otherwise |
| POST /gates/{id}/decide | {decision*, notes, without_results} | Owner key only: you do not call this. decision: approve (closes the lane; 400 naming any wave, run, deploy or decision still open, 409 ACCEPTANCE_INCOMPLETE naming any user acceptance item that has not passed, 409 BENCHMARK_FLAGGED and BENCHMARK_RESULTS_MISSING naming the benchmarks, the second unless without_results says why) or reject (needs notes; the lane returns to active). 403 OWNER_KEY_REQUIRED for an agent key or no key |
| POST /runs | {role, model, label, lane, wave, ticket, resumed_from, parent_run_id, worktree, branch, estimated} | Record the launch of a sub-agent; 201 with the run, status running. role: implementer (default), reviewer, chore, other. lane, wave, ticket: a display id (CAT-L1, CAT-L1-W1, CAT-7) or a UUID of this project; a wave without a lane puts the run in the wave's lane, and a ticket without a wave puts it in the ticket's open wave and that wave's lane. They must agree: a wave that is not the lane's, a ticket that is not one of the wave's tickets (a closed wave may be named), or a lane that is not the lane of the ticket's open wave is 400 naming the field. resumed_from, parent_run_id: runs of this project, by display id (CAT-R12) or UUID. estimated: false says the run's figures will be measured usage; left out, they count as an estimate (default true). A heartbeat of the lane. At the lane's agent cap the run still starts, with a warning in the answer. 409 GATE_SUBMITTED naming the gate when the lane's gate is submitted |
| PATCH /runs/{id} | {model, label, worktree, branch, tokens_in, tokens_out, dollars, estimated} | Only the fields sent change. tokens_in, tokens_out, dollars: numbers, zero or more, the run's totals so far; they REPLACE what the run held. Works on an ended run too, and its ticket's cost follows |
| POST /runs/{id}/end | {status*, outcome, model, tokens_in, tokens_out, dollars, estimated} | status: succeeded, failed or abandoned. Sets ended_at and the final figures; one left out stays as it was. Ending twice is 409 RUN_ENDED. With a ticket, the ticket's cost is recomputed: cost.runs is the sum of its ended runs (by model in cost.runs.by_model), cost.reported is what POST /tickets/{id}/cost added, and the totals and the measured/estimated split are the sum of both |
| GET /runs | ?status= ?lane= ?wave= ?ticket= ?page= ?per_page= | Newest first. status: running, succeeded, failed, abandoned. Each run has duration_seconds: so far for a running run, start to end for an ended one. Every run answer, here and from the three calls above, also names its lane, wave and ticket by display id: lane_display_id, wave_display_id, ticket_display_id, beside the UUIDs, and carries overdue and, while it runs, overdue_after_seconds (see "Telemetry") |

## Everything else

Outside the work loop, in the same notation. A path that starts with /api/v1 is not under a project. Nested objects (a project's settings, a spec's criteria) and every response are spelled out in ` + "`" + `GET /api/v1/openapi.json` + "`" + `.

| Endpoint | Body / params | Notes |
|---|---|---|
| GET /api/v1/openapi.json | — | The OpenAPI 3.0 document, as plain JSON (no data envelope) |
| GET /api/v1/agent-api | ?format= | This document. format=json returns it in the envelope as data.content |
| GET /api/v1/onboarding | ?format= | The getting-started guide |
| GET /api/v1/activity | ?limit= ?projects= | Recent events, tickets and active agents across projects, and the feed: ` + "`" + `timeline` + "`" + ` and ` + "`" + `attention` + "`" + ` (below) |
| GET /api/v1/metrics | — | Every project's figures for a Prometheus scrape, as text and not JSON: no data envelope. See "Prometheus metrics" under "Telemetry" |
| GET /api/v1/projects | ?page= ?per_page= | List projects |
| POST /api/v1/projects | {name*, slug*, code*, description, repository, default_branch, settings} | Returns the first key in api_key, once, and its id in key_id. The slug is the project's address: no spaces and no / \ ? # %. 409 if the slug or code is taken. A provisioning key may call this too |
| GET /api/v1/projects/{slug} | — | One project, with its settings as they are in effect |
| PATCH /api/v1/projects/{slug} | {name, code, description, repository, default_branch, settings} | The code cannot change once tickets use it (409). Within settings only the settings sent change; see Project settings |
| DELETE /api/v1/projects/{slug} | ?confirm= | Deletes the project and everything in it, for good. confirm is the project's name: optional with a key, and it must match when sent |
| POST /api/v1/projects/{slug}/archive | — | The project becomes read-only (a write is 409 PROJECT_ARCHIVED) and leaves the lists. Where people sign in, for a Hadron Admin who is signed in: 403 SIGN_IN_REQUIRED with a key |
| POST /api/v1/projects/{slug}/restore | — | Undoes it: everything is as it was. For the same people |
| GET /api/v1/provisioning-keys | — | The provisioning keys, by prefix, with who made each, its expiry and when it was last used, to within a minute. This and the two below are for a Hadron Admin signed in to the web UI |
| POST /api/v1/provisioning-keys | {name*, expires_at*} | Make one. expires_at is an RFC 3339 time in the future, 365 days from now at most. The secret is in provisioning_key, once. 409 DUPLICATE_KEY_NAME for a name there is |
| DELETE /api/v1/provisioning-keys/{uuid} | — | Revoke one. The projects it created and their keys stay |
| DELETE /api/v1/provisioned-keys/{uuid} | — | With a provisioning key only: revoke a project's key that it made, by the key_id that creating the project returned. 404 for any other key |
| GET /members | — | Who has which role in the project: people and Catalyst groups. This and the four below are for a Project Admin signed in to the web UI; with an API key, an owner's too, each is 403 SIGN_IN_REQUIRED |
| GET /members/search | ?q= | People and groups in Catalyst by a part of a name or an email, 2 to 100 characters |
| POST /members | {kind*, principal_id*, role*} | kind: person or group; role: viewer, contributor or admin. 409 DUPLICATE_MEMBER for one there is |
| PATCH /members/{uuid} | {role*} | |
| DELETE /members/{uuid} | — | |
| GET /keys | — | Keys by prefix, each with its name, role, access, agent_id, tool_set, expires_at and last_used_at (to within a minute); secrets are never returned. People signed in to the web UI also have personal keys, with owner_id, which an API key does not see |
| POST /keys | {name*, role, access, personal, agent_id, tool_set, expires_at} | access: contributor (default) or viewer, a key that only reads. personal: a key of their own, for somebody signed in to the web UI (403 SIGN_IN_REQUIRED with a key). role: agent (default) or owner, which takes an owner key (403 OWNER_KEY_REQUIRED otherwise). agent_id labels what the key writes; tool_set is the MCP tools the key sees: reader, core (default), planner or coordinator, and always reader for a viewer key; expires_at is an RFC 3339 time in the future. The secret is in api_key, once. A project holds 50 keys of its own and 10 personal ones a person, unless the server sets other limits: 409 KEY_LIMIT_REACHED, and 409 DUPLICATE_KEY_NAME for a name it has |
| PATCH /keys/{uuid} | {tool_set*} | Change the MCP tools the key sees, at once and with the same secret. A viewer key keeps reader. Changing an owner key takes an owner key |
| POST /keys/{uuid}/rotate | — | New secret in api_key, once; the name, role, label, tool set and expiry stay. Rotating an owner key takes an owner key |
| DELETE /keys/{uuid} | — | Revoke. Revoking an owner key takes an owner key. A project keeps at least one key of its own: 409 LAST_KEY |
| POST /sub-projects | {name*, slug*, description, path} | Create a sub-project. slug: lower-case letters and digits, in words joined by single hyphens, 100 characters at most; 409 DUPLICATE_SUB_PROJECT_SLUG if the project already has it |
| GET /sub-projects | ?page= ?per_page= | List sub-projects |
| GET /sub-projects/{slug} | — | One sub-project |
| PATCH /sub-projects/{slug} | {name, description, path} | Only the fields sent change. The name cannot be emptied; the slug does not change |
| DELETE /sub-projects/{slug} | — | Delete a sub-project |
| POST /specs | {title*, description*, author*, sub_project_id, goals, architecture, constraints, acceptance_criteria, reviewers} | Created as draft |
| PATCH /specs/{id} | {title, description, goals, architecture, constraints, acceptance_criteria, reviewers} | Only the fields sent change. An empty title is refused |
| POST /specs/{id}/transition | {status*, approved_by} | draft -> review -> approved -> in_progress -> complete, and review may go back to draft; approved needs approved_by |
| GET /specs/{id}/tickets | — | The spec's tickets, as a plain array in data |
| DELETE /specs/{id} | ?agent_id= | See "Status flow" for what deleting does |
| DELETE /tickets/{id} | ?agent_id= | See "Status flow" for what deleting does |
| DELETE /memories/{id} | ?reason= ?agent_id= | Delete a memory. It can be restored. Both parameters take coordinator's notes |
| POST /memories/{id}/restore | {as_coordinator, agent_id, version} | Bring a deleted memory back; 403 COORDINATOR_REQUIRED without as_coordinator |
| POST /memories/{id}/erase | — | Delete a memory and its history for good. Owner-only |
| GET /memories/counts | — | {unreviewed, accepted, removed, pinned, out_of_date}. This and the rest below take coordinator's notes |
| GET /memories/{id} | — | One note, a removed one too |
| PATCH /memories/{id} | {version*, title, body, type, review_on, agent_id, as_coordinator} | Edit a note; 409 NOTE_CHANGED when version is not the note's |
| GET /memories/{id}/history | — | Every version of a note, newest first |
| POST /memories/{id}/accept | {as_coordinator, agent_id, version} | Accept a note |
| POST /memories/{id}/pin | {as_coordinator, agent_id, version} | Pin an accepted note, at most 10 |
| POST /memories/{id}/unpin | {as_coordinator, agent_id, version} | Unpin a note |
| POST /benchmarks | {key*, name*, area*, unit*, better*, kind*, how*, method, limit_percent, target, reason, approved_by, agent_id} | Define a benchmark; see "Benchmarks". method is 1 or left out. 409 DUPLICATE_BENCHMARK_KEY when the key is taken |
| GET /benchmarks | ?environment= ?trend= ?page= ?per_page= | The benchmarks by area, each with how it stands. trend=20 adds its 20 newest values |
| GET /benchmark-summary | — | Counts, whether results are due and why, and what waits for the owner: each flag, proposal and question in waiting |
| GET /benchmarks/{id} | ?environment= | One benchmark, by reference, key or UUID |
| PATCH /benchmarks/{id} | {name, area, how, limit_percent, target, method, active, reason, approved_by, agent_id} | Only the fields sent change. 403 APPROVAL_REQUIRED for what is looser |
| GET /benchmarks/{id}/history | ?environment= ?limit= | {results, baselines, changes}, newest first; 200 results unless limit (1 to 1000) says otherwise |
| POST /benchmarks/{id}/baseline | {run_id, value, environment, reason*, approved_by, agent_id} | Take the baseline from a run, or give a value for an environment |
| POST /benchmark-runs | {run_key*, environment*, version*, measured_at*, results*, note, history, agent_id} | Send a run, all or nothing; 200 with the stored one when it was sent before |
| GET /benchmark-runs | ?environment= ?page= ?per_page= | Runs, the newest measured first |
| GET /benchmark-runs/{uuid} | — | One run with its results |
| POST /benchmark-runs/{uuid}/void | {reason*, approved_by, agent_id} | Take a bad run out of every comparison. Cannot be undone. 403 APPROVAL_REQUIRED when it would clear a slowdown or a missed target |
| GET /analytics | ?days= | Counts, velocity, cost and agent figures |
| GET /analytics/export | — | Every ticket as CSV; read it by column name |
| GET /api/v1/suggestions | ?status= ?page= ?per_page= | status: open, accepted, dismissed |
| POST /api/v1/suggestions | {project_slug*, body*, author} | File a suggestion against a project |
| PATCH /api/v1/suggestions | ?id= {status*} | Set a suggestion's status |

## The briefing

` + "`" + `GET /ignite` + "`" + ` is Markdown for an agent that knows nothing else about the project. It comes in the envelope, as ` + "`" + `data.content` + "`" + ` (` + "`" + `jq -r .data.content` + "`" + `); ` + "`" + `?format=text` + "`" + ` (or ` + "`" + `markdown` + "`" + `) returns it alone, as a ` + "`" + `text/markdown` + "`" + ` body, the way ` + "`" + `/agent-api` + "`" + ` and ` + "`" + `/onboarding` + "`" + ` answer by default; any other value gets the envelope. Sections with nothing in them are left out. In order: project notes (the ten newest, or the pinned ones in a project with coordinator's notes); Lanes; Gates awaiting the owner; Open decisions; In progress (five, the agent's own first, marked ` + "`" + `(you)` + "`" + `); Ready now; Blocked; Recently closed; In review; Active specs; Workflow reminders.

**Lanes** is there when the project has a lane that is active or at its gate, and a coordinator can resume a lane from it. Its heading counts them and what needs a look: ` + "`" + `## Lanes (2 active, 1 at the gate; 1 STALE, 2 runs OVERDUE)` + "`" + `; a project with nothing stale or overdue has only the counts of lanes. For each active lane, in number order:

- its display id, name and status, with ` + "`" + `STALE` + "`" + ` when the lane is stale and ` + "`" + `gate REJECTED` + "`" + ` when the owner rejected its gate: ` + "`" + `### CAT-L1 Auth hardening (active, STALE)` + "`" + `;
- ` + "`" + `Coordinator:` + "`" + ` who coordinates it, how long ago the lane was last written to and what that write was, and what that means for the session asking (` + "`" + `?agent=` + "`" + `). A lane keeps one time, ` + "`" + `last_heartbeat_at` + "`" + `, and any write sets it, a sub-agent's event included; reading does not. So the line says what the write was, as far as the server can tell: ` + "`" + `it set Next` + "`" + ` when ` + "`" + `next_updated_at` + "`" + ` is the same instant; ` + "`" + `a status entry in the lane log` + "`" + ` (or ` + "`" + `note` + "`" + `, ` + "`" + `plan_change` + "`" + `, ` + "`" + `decision` + "`" + `) when the newest lane-log entry is; otherwise ` + "`" + `a heartbeat call, or a run or ticket-event write` + "`" + `, which leave no entry and cannot be told apart. A coordinator that set ` + "`" + `next` + "`" + ` and stopped therefore reads ` + "`" + `(it set Next)` + "`" + `, not as one still sending heartbeats. Asked by the coordinator: the lane is yours to carry on. Asked by anyone else, or with no ` + "`" + `?agent=` + "`" + `, within the project's ` + "`" + `lane_stale_minutes` + "`" + ` of that write (30 unless set): a coordinator was here and may be gone, so confirm with the owner before writing to the lane, then take it over. After that, or with no write yet, the lane is stale and the line says so in capitals: ` + "`" + `STALE: no write for over 30 min (the project's lane_stale_minutes), so no coordinator counts as live. Confirm with the owner, then take it over: ...` + "`" + `. Its own coordinator is told too, and that its next write to the lane clears it. A lane that is not stale has none of that wording. In each of those cases the line gives the call that takes the lane over, ` + "`" + `PATCH /lanes/{id} {"coordinator":"<your id>"}` + "`" + `, and says that a heartbeat names nobody and never changes the coordinator;
- a rejected gate, when the lane has one, before anything else about the lane: ` + "`" + `GATE REJECTED: CAT-L1-G1, by owner 12 min ago (round 1). The owner asks: ...` + "`" + ` with the owner's notes whole, and the calls that read the gate and submit it again. It is what to act on first;
- ` + "`" + `Goal:` + "`" + ` what the lane is for, whole. A goal over 2000 characters is cut at the end of a sentence and a line says so;
- ` + "`" + `Waves:` + "`" + ` every wave with its status and how many of its tickets are done (` + "`" + `0/1 done` + "`" + `; cancelled ones are counted apart; a closed wave has the count too, so a goal that names tickets can be checked against what is done), and for a wave that is not closed or cancelled how much of its merged work is deployed (below). A wave's status and its tickets' are two things: a merged wave can hold a ticket still in review;
- ` + "`" + `Last deploys (open waves, and waves closed in the last 24h):` + "`" + ` the deploy each of those waves started last, with its version, environment, status and minutes since (` + "`" + `CAT-L1-W1 v1.4.0 to production succeeded 12 min ago` + "`" + `). A closed wave says when it closed (` + "`" + `CAT-L1-W1 (closed 5 min ago) v1.4.0 to ...` + "`" + `), so a wave deployed and closed a moment ago is still there; a cancelled wave is not. One that failed or was rolled back is in capitals with the wave's status and the start of its notes (` + "`" + `FAILED 3 min ago (wave still merged): ...` + "`" + `). One still running after an hour is marked, with the call that ends it (` + "`" + `running for 2h, STILL RUNNING: if it is gone, finish it as failed: POST .../deploys/{id}/finish {"status":"failed","notes":"..."} | hadron deploy finish {id} failed --notes=...` + "`" + `): a running deploy keeps its wave from being deployed to that environment again until it is finished. No line when none of those waves has a deploy;
- a line for each open wave that is active with every ticket finished (done or cancelled), or merged or deployed with nothing unfinished: Hadron does not move a wave, so the line gives the call that does;
- ` + "`" + `Wave CAT-L1-W1 "Rate limits", active. 2 tickets, in order:` + "`" + ` a wave shown ticket by ticket, headed by its status and what it waits for: ` + "`" + `planned, not started` + "`" + `, ` + "`" + `active` + "`" + `, ` + "`" + `active, every ticket finished: awaiting merged` + "`" + `, ` + "`" + `merged, awaiting close (1 ticket not done yet)` + "`" + `. No wave is called current, since several are open at once. The waves shown this way are every active wave and the earliest open wave that holds an unfinished ticket whatever its status (a ticket can be in review in a wave nobody started); with neither, the first wave that is merged or deployed and still to be closed, and failing that the first planned. Each ticket, in rank order, has its status and its stage when it has one, each labelled because the two share words (` + "`" + `[status in_progress, stage in_ci]` + "`" + `, ` + "`" + `[status ready]` + "`" + `), and its latest milestone event and how long ago it was (` + "`" + `merged #41, 12 min ago` + "`" + `), or ` + "`" + `no milestone yet` + "`" + `. A ` + "`" + `flaky_test` + "`" + ` event is not a milestone. A ticket that is not done or cancelled also has its pull request while that is not merged (` + "`" + `PR #42 https://...` + "`" + `, from its latest ` + "`" + `pr_opened` + "`" + ` event); one in review or merged whose latest milestone no longer names the pull request has its number (` + "`" + `PR #42` + "`" + `); ` + "`" + `running: implementer (impl-2), 21 min` + "`" + ` when a run on it has not ended, with ` + "`" + `OVERDUE by 25 min` + "`" + ` when the run is, and ` + "`" + `blocked by CAT-6, CAT-7` + "`" + ` when it is ready and waits on unfinished tickets. A run does not claim: a ticket can be ` + "`" + `ready` + "`" + `, or blocked by another ticket, and have a running run, and such a line says so in words: ` + "`" + `running, ticket not claimed (a run does not claim): implementer (impl-2), 21 min` + "`" + `. Titles are whole up to 160 characters. At most 12 tickets are shown;
- ` + "`" + `Unfinished in other waves:` + "`" + ` the tickets that are neither done nor cancelled in every other wave, by wave, with their status and, for a ready ticket that waits on others, what blocks it (` + "`" + `CAT-9 [ready, blocked by CAT-8]` + "`" + `). A closed or cancelled wave is listed for the tickets it left unfinished that no open wave has taken. Every unfinished ticket of the lane is in one of the two lists;
- ` + "`" + `Running:` + "`" + ` the lane's runs that have not ended, with how many are overdue and the agent cap (` + "`" + `Running: 3 runs, 1 OVERDUE (agent cap 3)` + "`" + `), and for each its role, model, ticket, how long it has run, its label, its ticket's pull request number, by how much it is overdue, its last sign of life and its id, which is what ` + "`" + `POST /runs/{id}/end` + "`" + ` and ` + "`" + `hadron run end` + "`" + ` take. Hadron keeps no last-activity time for a run, so the last sign is read off what was written, the newest of three: a milestone event that carries the run's id (` + "`" + `last sign 3 min ago: ci pass` + "`" + `; counted from when the server stored it), an entry in its ticket's log written since the run started (` + "`" + `ticket log entry (progress)` + "`" + `; a log entry names no run, so it may be anyone's), and an update of the run (` + "`" + `run updated` + "`" + `). ` + "`" + `no sign since it started` + "`" + ` when there is none. An old sign on a run that should be busy is the reason to look at it; it is not proof that the agent is gone. A run is overdue when it has run longer than the project's ` + "`" + `run_overdue_minutes` + "`" + ` for its role, and its line then reads as one thought, how long, by how much, and whether it still writes: ` + "`" + `running 2h, OVERDUE by 1h (a run of role reviewer is due within 45 min), last sign 3 min ago: ci pass` + "`" + `. An overdue run with a fresh sign is slow; one with an old sign or none is probably gone, and is ended as ` + "`" + `abandoned` + "`" + `. A run inside its threshold has no such wording. At most 10 are shown;
- ` + "`" + `Next:` + "`" + ` the lane's ` + "`" + `next` + "`" + `, whole, and when it was said. One over 2000 characters is cut at the end of a sentence and a line says so;
- a list headed "Decided since Next: was said": the decisions about the lane, or about a ticket in one of its waves that is not cancelled, whose answer was recorded after ` + "`" + `next` + "`" + ` was last set: the key, what it is about, the answer, who decided and how long ago it was recorded. They are what the session that wrote ` + "`" + `next` + "`" + ` did not know. Newest first, at most 5. A lane whose ` + "`" + `next` + "`" + ` was never set has no such list;
- ` + "`" + `Waiting on open decisions:` + "`" + ` the keys of the unanswered decisions about the lane;
- the lane's gate, when it has one that is open, with how many of its items are open (a rejected gate is at the head of the lane, above);
- the addresses and the CLI commands that read the lane, its log and its running runs, set ` + "`" + `next` + "`" + ` and send a heartbeat, with the project and the lane filled in.

After the last lane come the **write calls**, once for the section: a line for each thing a coordinator does between planning a lane and closing it, with the REST call and its body beside the CLI command (` + "`" + `POST ... {...} | hadron ...` + "`" + `). They are: record a milestone event, with every event type and its data fields listed, a required one marked ` + "`" + `*` + "`" + `; write an entry in a ticket's log; plan, by adding a wave to a lane and setting a wave's tickets; start a run; end a run with ` + "`" + `tokens_in` + "`" + `, ` + "`" + `tokens_out` + "`" + ` and ` + "`" + `dollars` + "`" + `, which are the run's totals as the sub-agent's own usage report gives them; move a wave to ` + "`" + `active` + "`" + `, ` + "`" + `merged` + "`" + `, ` + "`" + `closed` + "`" + ` or ` + "`" + `cancelled` + "`" + `; start and finish a deploy of a merged wave; and close a ticket whose pull request is merged, by ` + "`" + `POST /tickets/bulk/close` + "`" + ` with the evidence or by ` + "`" + `hadron close` + "`" + `, which reads the pull request with ` + "`" + `gh` + "`" + `, completes the ticket with it as evidence, transitions it to done and logs the close. In a project with ` + "`" + `merged_means_done` + "`" + ` on, the line says that a merged event has already closed its ticket. Each call works as printed once its placeholders are filled in; the values that are not placeholders are examples.

The section closes with the addresses that read a ticket, its log, its milestone events and the decisions about it, where ` + "`" + `{id}` + "`" + ` is the ticket's display id, and the CLI command for each that has one (a ticket's log has none), and with where every call is described with every field: this document, "Coordinating a lane".

Durations are in one style everywhere a lane is active: ` + "`" + `21 min` + "`" + ` under an hour, then ` + "`" + `3h` + "`" + `, then ` + "`" + `2d` + "`" + `. A ticket that has a running run is timed by one clock, the run's: its wave line, its run's line and In progress all say how long the run has run (` + "`" + `running: implementer (impl-2), 44 min` + "`" + `). In progress says ` + "`" + `claimed 43 min ago` + "`" + ` only for a ticket with no running run.

**Deployed or not.** This is read from ` + "`" + `deployed` + "`" + ` events: a deploy record that succeeds writes them on its wave's tickets, and a client may post one by hand. A ticket's work counts as merged when the ticket is done, or its latest milestone is ` + "`" + `merged` + "`" + ` or ` + "`" + `deployed` + "`" + `. In a wave's list such a ticket ends ` + "`" + `; not deployed` + "`" + ` when it has no ` + "`" + `deployed` + "`" + ` event, and otherwise shows the event's ` + "`" + `deploy_id` + "`" + ` and age. A wave counts its merged tickets only, and says how many of its tickets are not merged yet, so that a deploy of part of a wave does not read as a deploy of all of it: ` + "`" + `0 of 1 merged ticket carries a deployed event, 1 not merged yet` + "`" + `, ` + "`" + `1 of 2 merged tickets carry a deployed event (not CAT-8; last deployed rev-9, 3 min ago; the wave has no deploy record)` + "`" + `, ` + "`" + `2 of 2 merged tickets carry a deployed event` + "`" + `. The wording is the same on every wave line. A wave that has no deploy record adds that: its count comes from events alone, posted by hand or written for another wave's deploy, and the line says so and which event came last. A wave whose last deploy succeeded adds nothing and leaves which deploy and when to ` + "`" + `Last deploys` + "`" + `, so the two lines do not say it twice. A wave with nothing merged says nothing about deploys. The count is of ` + "`" + `deployed` + "`" + ` events and the last deploy is the record, and when the two are not the same deploy the wave says which one the count reflects: after a failed redeploy, ` + "`" + `2 of 2 merged tickets carry a deployed event (by an earlier deploy, last deployed v1.4.0 to production, 2h ago; the last deploy FAILED and is not what this counts: see Last deploys)` + "`" + `; while a redeploy runs, ` + "`" + `the last deploy is still running and is not what this counts` + "`" + `; after a rollback, ` + "`" + `(by the last deploy, which was ROLLED BACK: see Last deploys)` + "`" + `, since a rollback leaves the events; and with a count of 0, ` + "`" + `(the last deploy FAILED: see Last deploys)` + "`" + `. A ` + "`" + `deployed` + "`" + ` event that carries a version or an environment, as one written for a deploy record does, reads ` + "`" + `deployed v1.4.0 to production` + "`" + ` in place of its ` + "`" + `deploy_id` + "`" + `. So ` + "`" + `not deployed` + "`" + ` and ` + "`" + `0 of` + "`" + ` mean nobody recorded a deploy, which is what a "deploy" step in ` + "`" + `next` + "`" + ` is checked against.

**Every address is printed whole**, from ` + "`" + `/api/v1` + "`" + ` with the project's slug and the lane's or wave's display id, and works as printed against the API's host. The placeholders are ` + "`" + `{id}` + "`" + ` and ` + "`" + `{ticket}` + "`" + `, a ticket's display id; ` + "`" + `{wave}` + "`" + `, a wave's; ` + "`" + `{lane}` + "`" + `, a lane's; ` + "`" + `{run}` + "`" + `, a run's id from its line; ` + "`" + `{deploy}` + "`" + `, the id that starting a deploy answers with, or the wave it deploys; and ` + "`" + `<your id>` + "`" + `, the name the session goes by.

**With an active lane the rest of the briefing changes too.** A ticket in a wave of an active lane is marked ` + "`" + `(lane CAT-L1, wave CAT-L1-W2)` + "`" + ` in In progress, Ready now, Blocked, Recently closed and In review. Ready now opens by saying that what to do next is the lane's ` + "`" + `Next:` + "`" + ` line, and for a lane with as many running runs as its agent cap, or more, that none of its ready tickets should start until a run ends. Then it lists up to five ready tickets of the lanes' open waves in the order of the plan (a planned or merged wave's too; ` + "`" + `GET /tickets/next` + "`" + ` still ranks only an active wave's first), up to five under ` + "`" + `Not yet planned into a wave (a lane's goal may name them):` + "`" + `, and the ready tickets labelled ` + "`" + `gate` + "`" + ` apart, as the owner's to approve and not work to claim. A ready ticket that has a running run is not offered: it is in its wave's list. In progress gives a ticket with a running run that run's clock, and ` + "`" + `claimed 43 min ago` + "`" + ` otherwise. Blocked lists the blocked tickets of the lanes' open waves first, in the order of the plan and up to 12, then up to five of the others, adds ` + "`" + `running, ticket not claimed (a run does not claim): ...` + "`" + ` to a ticket that has a run, and when it leaves any out says how many and where to read them (` + "`" + `(and 4 more blocked: GET ...)` + "`" + `); without a lane it lists five and stops. Every unfinished ticket of a lane is in the Lanes section whatever this list holds. In review is headed ` + "`" + `In review (n)` + "`" + ` and says of each ticket whose it is: ` + "`" + `in review (lane CAT-L1, wave CAT-L1-W1): the lane's coordinator closes it` + "`" + `, or ` + "`" + `awaiting human` + "`" + ` for one in no lane. The workflow reminders give each call as REST and CLI.

**A lane at its gate** comes after the active lanes, in a few lines and with no wave shown ticket by ticket: its heading (` + "`" + `### CAT-L1 Auth hardening (at_gate)` + "`" + `), ` + "`" + `Goal:` + "`" + `, ` + "`" + `Next:` + "`" + `, and what its gate waits for, ` + "`" + `At its gate: CAT-L1-G1 "Ready to ship" waits for the owner's decision, submitted by coord-1 3h ago, round 1, 0 open items (coordinator coord-1; waves: 2 closed, 1 cancelled).` + "`" + ` Then that nothing is to be done on the lane but wait, with the one call that changes that, ` + "`" + `POST /gates/{id}/withdraw` + "`" + `, and the addresses and commands that read the gate and the lane. A lane at its gate is never stale. A lane moved to ` + "`" + `at_gate` + "`" + ` by hand, with no gate submitted, says so and gives the transition that returns it to active.

A lane that is planned, closed or abandoned is not listed. A project with no active lane gets the rest of the briefing as it would be without lanes: the changes below, and the write calls, are for a project with an active lane.

**Gates awaiting the owner** lists the gates that are ` + "`" + `submitted` + "`" + `, the one that has waited longest first, up to 10: the gate's display id, its lane, its title, who submitted it, the round and how long it has waited. Their lanes are ` + "`" + `at_gate` + "`" + `, and each is in Lanes in its short form. Only the owner decides a gate, with an owner key: the section is there so that a session knows what is waiting and does not work around it. See "Lane gates".

**Open decisions** lists up to 10 unanswered decisions, oldest first: the key, what it is about (a ticket, a lane or a spec), the question, the options, who asked and how long it has waited. An open question is not decided: do not act on a guess.

## Creating a ticket

One ` + "`" + `POST /tickets` + "`" + ` creates a ticket with its labels, criteria, status, links, dependencies and wave. Only ` + "`" + `title` + "`" + ` and ` + "`" + `description` + "`" + ` are required; this body shows every field:

` + "```" + `json
{
  "title": "Rate-limit the login endpoint",
  "description": "What to build and why. Markdown.",
  "ticket_type": "feature",
  "priority": "high",
  "effort": "small",
  "status": "ready",
  "labels": ["auth", "backend"],
  "acceptance_criteria": [
    {"id": "ac-1", "description": "The sixth attempt in a minute is refused with 429"},
    {"id": "ac-2", "description": "The limit is per account, not per address"}
  ],
  "spec_id": "11111111-1111-4111-8111-111111111111",
  "sub_project_id": "22222222-2222-4222-8222-222222222222",
  "parent_ticket_id": "CAT-1",
  "blocked_by": ["CAT-2"],
  "blocks": ["CAT-3"],
  "links": [{"ticket_id": "CAT-4", "link_type": "related"}],
  "target_branch": "main",
  "repository": "example/app",
  "idempotency_key": "login-rate-limit",
  "wave": "CAT-L1-W1",
  "wave_position": 1
}
` + "```" + `

| Field | Values |
|---|---|
| ticket_type | feature (default), enhancement, optimization, bug |
| priority | critical, high, medium (default), low |
| effort | trivial, small, medium, large, epic |
| status | backlog (default) or ready. Every later status is reached by claim and transition |
| spec_id | A spec of this project, by display id (` + "`" + `CAT-S3` + "`" + `) or UUID |
| sub_project_id | The UUID of a sub-project of this project |
| parent_ticket_id, blocked_by, blocks, links[].ticket_id | Tickets of this project, each by display id (` + "`" + `CAT-7` + "`" + `) or UUID |
| links[].link_type | duplicates, supersedes, related. The link goes from the new ticket to the one named |
| idempotency_key | Or the ` + "`" + `Idempotency-Key` + "`" + ` header, which wins. Sending the same key again returns the ticket it created, with 200, and writes nothing |
| wave, wave_position | A wave of this project that is not closed, by display id (` + "`" + `CAT-L1-W1` + "`" + `) or UUID, and the ticket's rank in it from 1. Last when wave_position is left out. The lane log gets a plan_change entry |

The create is all or nothing. A ticket named in ` + "`" + `parent_ticket_id` + "`" + `, ` + "`" + `blocked_by` + "`" + `, ` + "`" + `blocks` + "`" + ` or ` + "`" + `links` + "`" + ` that does not exist in this project is 400, and a deleted one is 409 ` + "`" + `DELETED` + "`" + `; the message starts with the field and its index, as in ` + "`" + `blocked_by[1]: no ticket CAT-999` + "`" + `. So is a ticket listed in both ` + "`" + `blocks` + "`" + ` and ` + "`" + `blocked_by` + "`" + `. So is a new ticket that would close a cycle: one that blocks a ticket which already blocks, directly or through others, a ticket it is blocked by. After any error no ticket, link or dependency exists and no display id was used, so fix the body and send it again, with the same idempotency key if it had one.

A wave that does not exist, or is closed or cancelled, is 400 and no ticket is created. ` + "`" + `wave_id` + "`" + `, ` + "`" + `lane` + "`" + ` and ` + "`" + `lane_id` + "`" + ` are not fields: the wave is named in ` + "`" + `wave` + "`" + `, and a wave belongs to one lane.

## Listing tickets

Filters on ` + "`" + `GET /tickets` + "`" + ` combine with AND. Deleted tickets are never listed.

| Filter | Matches |
|---|---|
| status, type, priority | Any of the comma-separated values. ` + "`" + `ticket_type` + "`" + ` is accepted as another name for ` + "`" + `type` + "`" + ` |
| stage | Any of the comma-separated stages (see Stage below). A ticket with no stage matches none |
| label | Tickets carrying every one of the comma-separated labels |
| assigned_to | The exact name. An agent's own name also finds what it holds with a personal key, as "name for Ada" |
| sub_project_id | The exact value |
| spec_id | A spec of this project, by display id or UUID |
| q | Free text, matched the way ` + "`" + `/tickets/search` + "`" + ` matches it: a similar title or description, or the start of a display id. The list is not ranked by score; use ` + "`" + `/tickets/search` + "`" + ` for that |
| created_after, closed_after, updated_after | At or after the time (inclusive) |
| created_before, closed_before | Before the time (exclusive) |
| lane, wave | Tickets held by any wave of the lane, or by the wave, whatever its status: a display id (` + "`" + `CAT-L1` + "`" + `, ` + "`" + `CAT-L1-W2` + "`" + `) or a UUID. One the project does not have matches nothing |

A time is an RFC 3339 timestamp (` + "`" + `2026-01-31T09:00:00Z` + "`" + `) or a date (` + "`" + `2026-01-31` + "`" + `, meaning midnight UTC). ` + "`" + `closed_at` + "`" + ` is set when a ticket becomes done or cancelled, so an open ticket never matches a closed filter. Closed today is one call: ` + "`" + `GET /tickets?closed_after=2026-01-31` + "`" + ` with today's date. One whole day is ` + "`" + `closed_after=2026-01-31&closed_before=2026-02-01` + "`" + `.

` + "`" + `sort` + "`" + ` is created_at (default), updated_at, closed_at, started_at, completed_at, priority, status, ticket_type, display_id or title. ` + "`" + `order` + "`" + ` is desc (default) or asc. Tickets without the sorted timestamp come last.

A value a filter cannot use is 400, with a message naming the parameter and what it expects.

` + "`" + `GET /tickets/count` + "`" + ` takes the same filters and returns ` + "`" + `{"count": n}` + "`" + `: how many were closed today is ` + "`" + `GET /tickets/count?closed_after=2026-01-31` + "`" + `. ` + "`" + `GET /tickets/summary` + "`" + ` returns, in one call, ` + "`" + `total` + "`" + `, ` + "`" + `by_status` + "`" + ` (every status, zero included) and ` + "`" + `by_label` + "`" + ` (each label in use; a ticket with two labels counts under both). It takes the same filters too, so ` + "`" + `/tickets/summary?label=p1` + "`" + ` summarises one label's tickets. ` + "`" + `by_lane` + "`" + ` and ` + "`" + `by_wave` + "`" + ` count the same tickets by the lanes and waves that hold them, keyed by display id: open by wave is ` + "`" + `GET /tickets/summary?status=ready,in_progress,in_review` + "`" + `. A ticket in no wave is in neither, and both are empty for a project without lanes. Both leave deleted tickets out.

## Dependencies

A dependency says one ticket must be finished before another can start. It is stored once and shows on both tickets: the blocker lists the other under ` + "`" + `blocks` + "`" + `, the blocked ticket lists the blocker under ` + "`" + `blocked_by` + "`" + `.

` + "```" + `bash
# CAT-9 cannot start until CAT-7 is finished. Either call makes the same dependency.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-9/dependencies" -d '{"blocked_by": ["CAT-7"]}'
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/dependencies" -d '{"blocks": ["CAT-9"]}'

# What a ticket waits on, and what waits on it.
curl -s -H "$AUTH" "$BASE/tickets/CAT-9" \
  | jq '.data.dependencies[] | {direction, display_id, status, blocking}'

# Remove it. The body form of the POST works too.
curl -s -X DELETE -H "$AUTH" "$BASE/tickets/CAT-9/dependencies?blocked_by=CAT-7"
` + "```" + `

- **Request.** ` + "`" + `blocked_by` + "`" + ` and ` + "`" + `blocks` + "`" + ` are lists of display ids or UUIDs; send either or both. A request is one transaction: every dependency in it is added (or removed), or none is. Both calls answer with the ticket.
- **On the ticket.** ` + "`" + `blocked_by` + "`" + ` and ` + "`" + `blocks` + "`" + ` are lists of UUIDs, as before. ` + "`" + `dependencies` + "`" + ` describes the same tickets: ` + "`" + `{direction: "blocked_by" | "blocks", ticket_id, display_id, title, status, blocking, deleted}` + "`" + `. ` + "`" + `blocking` + "`" + ` is true while that dependency holds the blocked ticket up. A list (` + "`" + `GET /tickets` + "`" + `) does not carry dependencies; read the ticket.
- **What blocks.** A blocker holds a ticket up until it is ` + "`" + `done` + "`" + ` or ` + "`" + `cancelled` + "`" + `. A deleted blocker does not block. The dependency stays on both tickets afterwards, with ` + "`" + `blocking: false` + "`" + `.
- **What a blocked ticket cannot do.** It cannot be started: ` + "`" + `next` + "`" + ` skips it, and ` + "`" + `claim` + "`" + ` and a transition to ` + "`" + `in_progress` + "`" + ` answer 400 ` + "`" + `BLOCKED` + "`" + ` with a message naming the unfinished blockers and their statuses. It can still move between ` + "`" + `backlog` + "`" + `, ` + "`" + `ready` + "`" + ` and ` + "`" + `assigned` + "`" + `, and be cancelled. A ticket already in progress when it gains a blocker carries on.
- **Refused.** A ticket depending on itself, and a dependency that would close a cycle (A waits on B, B waits on A, directly or through other tickets): 400. A ticket named in the request that is unknown or in another project: 400 as well. Each of these messages starts with the field and its index, as in ` + "`" + `blocked_by[1]: no ticket CAT-999` + "`" + `. A deleted ticket at either end: 409 ` + "`" + `DELETED` + "`" + `. The ticket in the path that does not exist: 404. The same rules apply to ` + "`" + `blocks` + "`" + ` and ` + "`" + `blocked_by` + "`" + ` on ` + "`" + `POST /tickets` + "`" + `.
- **Repeats are safe.** Adding a dependency that exists, or removing one that does not, answers 200 and changes nothing.
- **Removing.** The other end may be deleted, so a stale dependency can always be taken off. Each change is written to the log of both tickets.

## Ticket references

Write another ticket's display id, such as ` + "`" + `CAT-12` + "`" + `, in a description, notes, a completion summary, a verification or a log message, and Hadron resolves it when the text is read. ` + "`" + `GET /tickets/{id}` + "`" + ` returns a ` + "`" + `references` + "`" + ` list for the ticket's text, and ` + "`" + `GET /tickets/{id}/log` + "`" + ` one on each entry for its message:

` + "`" + `{"display_id": "CAT-12", "ticket_id": "<uuid>", "title": "...", "status": "done"}` + "`" + `

A deleted ticket is listed with ` + "`" + `"deleted": true` + "`" + `. The web UI shows each reference as a link to that ticket. The text itself is returned as it was written, and nothing is stored: a reference is not a typed link (` + "`" + `POST /tickets/{id}/links` + "`" + `).

A reference is the display id in capitals as a whole word: ` + "`" + `CAT-7` + "`" + ` is not found inside ` + "`" + `CAT-72` + "`" + `, ` + "`" + `XCAT-7` + "`" + ` or ` + "`" + `cat-7` + "`" + `, nor inside a URL. Only tickets of this project resolve. A name with no ticket behind it is left out of the list and stays plain text. At most 50 different references are resolved per text. Lists and the other endpoints that return a ticket do not carry ` + "`" + `references` + "`" + `.

## Bulk operations

Four endpoints change up to 100 tickets in one call. Each takes ` + "`" + `tickets` + "`" + `, a list of display ids and UUIDs, and applies the single-ticket operation to each ticket in turn, under the same rules.

` + "```" + `bash
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/bulk/transition" -d '{"tickets": ["CAT-7", "CAT-8", "CAT-9"], "status": "ready"}'
` + "```" + `

The answer is 200 with one result per ticket, in the order of the request, even when some or all of them were refused. A refusal on one ticket does not stop or undo the others, so read ` + "`" + `failed` + "`" + ` and the results, not the status code:

` + "```" + `json
{"data": {"succeeded": 2, "failed": 1, "results": [
  {"ref": "CAT-7", "ticket_id": "<uuid>", "display_id": "CAT-7", "ok": true, "status": "ready"},
  {"ref": "CAT-8", "ticket_id": "<uuid>", "display_id": "CAT-8", "ok": false,
   "error": {"code": "BAD_REQUEST", "message": "invalid transition from done to ready: a done ticket is closed"}},
  {"ref": "CAT-9", "ticket_id": "<uuid>", "display_id": "CAT-9", "ok": true, "status": "ready"}
]}}
` + "```" + `

` + "`" + `ref` + "`" + ` is the ticket as you sent it. ` + "`" + `error` + "`" + ` holds the code and message the single-ticket endpoint gives: ` + "`" + `NOT_FOUND` + "`" + ` for a ticket this project does not have, ` + "`" + `DELETED` + "`" + ` for a deleted one, ` + "`" + `BAD_REQUEST` + "`" + ` for anything the rules refuse, and ` + "`" + `INTERNAL_ERROR` + "`" + ` when the server failed on that one. A ticket listed twice (by display id, UUID or both) is handled once and has one result. A request that is wrong as a whole is 400 and changes nothing: no tickets, more than 100, an unknown field, or a value no ticket could accept.

| Endpoint | What it does to each ticket |
|---|---|
| POST /tickets/bulk/transition | ` + "`" + `{"tickets": [..], "status": "ready"}` + "`" + `. The same as ` + "`" + `POST /tickets/{id}/transition` + "`" + `: only the moves in the status flow, ` + "`" + `reason` + "`" + ` required for ` + "`" + `cancelled` + "`" + `, ` + "`" + `agent_id` + "`" + ` recorded as ` + "`" + `closed_by` + "`" + `. A done or cancelled ticket stays closed |
| POST /tickets/bulk/label | ` + "`" + `{"tickets": [..], "add": ["p1"], "remove": ["stale"]}` + "`" + `. Adds the labels the ticket lacks and removes the ones it has; its other labels stay, unlike ` + "`" + `PATCH` + "`" + `, which replaces the list. Safe to send twice, and safe beside another label edit. The result carries the ticket's ` + "`" + `labels` + "`" + ` afterwards |
| POST /tickets/bulk/link | ` + "`" + `{"tickets": [..], "ticket_id": "CAT-1", "link_type": "related"}` + "`" + `. Each listed ticket gets a link of that type to ` + "`" + `ticket_id` + "`" + `, as ` + "`" + `POST /tickets/{id}/links` + "`" + ` does. An unknown ` + "`" + `ticket_id` + "`" + ` is 404 and a deleted one 409 for the whole request |
| POST /tickets/bulk/close | Takes a ticket that is in_progress or in_review to done with completion evidence, as ` + "`" + `hadron close` + "`" + ` does for one ticket |

Closing in bulk needs evidence for every ticket: ` + "`" + `commit_sha` + "`" + ` (the merge commit) and ` + "`" + `pr_url` + "`" + ` (the pull request, as a URL), and a ` + "`" + `summary` + "`" + ` for a ticket still in_progress. ` + "`" + `branch` + "`" + ` and ` + "`" + `verification` + "`" + ` are optional. Evidence in the body applies to every ticket; a ticket listed as an object carries its own, which wins field by field:

` + "```" + `bash
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/bulk/close" \
  -d '{"tickets": ["CAT-7", {"ticket": "CAT-8", "summary": "Added the retry; see the pull request"}],
       "summary": "Merged in pull request #12", "pr_url": "https://github.com/example/app/pull/12",
       "commit_sha": "abc1234", "agent_id": "my-agent"}'
` + "```" + `

A ticket without that evidence, or in any other status, is refused on its own and left as it was. Evidence already on the ticket does not count: send the merged pull request's. Hadron cannot read the pull request, so it does not check that it is merged or that it is the ticket's: close only what you have seen merged (` + "`" + `hadron close` + "`" + ` checks both with ` + "`" + `gh` + "`" + `). The close is recorded as a single one is: ` + "`" + `closed_by` + "`" + ` is ` + "`" + `agent_id` + "`" + `, or else the key's name, and the ticket's log gains the completion and the close.

## Project settings

A project's settings are read with the project (` + "`" + `GET /api/v1/projects/{slug}` + "`" + `, under ` + "`" + `settings` + "`" + `) and changed with ` + "`" + `PATCH /api/v1/projects/{slug}` + "`" + `. The read carries every setting with the value in effect, the default when the project never set it.

` + "```bash" + `
curl -s -X PATCH -H "$AUTH" -H "Content-Type: application/json" \
  "$HADRON_API_URL/api/v1/projects/$HADRON_PROJECT" \
  -d '{"settings":{"merged_means_done":true,"lane_stale_minutes":30,"run_overdue_minutes":{"implementer":120,"reviewer":45,"chore":30,"other":60}}}'
` + "```" + `

| Setting | Default | What it does |
|---|---|---|
| merged_means_done | false | When true, milestone events move tickets; see below |
| coordinator_notes | false | When true, the project's memories are coordinator's notes; see "Coordinator's notes" below. Switching it off again loses nothing |
| lane_stale_minutes | 30 | Minutes after a lane's last heartbeat at which its coordinator no longer counts as live and the lane is stale. Ignite's ` + "`" + `Coordinator:` + "`" + ` line uses it |
| run_overdue_minutes | implementer 120, reviewer 45, chore 30, other 60 | Minutes an agent run may be running before it is overdue, by the run's role. A role with no threshold of its own has that of other |
| default_agent_cap | 3 | The agent cap a lane gets when it is created: a whole number from 1 to 100. Only an owner key may change it: 403 OWNER_KEY_REQUIRED otherwise. A change applies to the lanes created afterwards, and to no lane that exists |
| benchmark_environment | production | The environment whose benchmark runs and flags a gate needs. Runs under another name, such as heavy tests, never count for a gate. Only an owner key may change it: 403 OWNER_KEY_REQUIRED otherwise |
| benchmarks_not_needed | false | When true, the project is marked as not needing benchmarks. It changes no gate |
| github_sync | false | When true, and the deployment runs the GitHub sync job, the job records the events of the repository's pull requests on the tickets they name; see "GitHub sync" below. Only an owner key may change it: 403 OWNER_KEY_REQUIRED otherwise |

- Only the settings sent change. A setting left out is kept, and ` + "`" + `run_overdue_minutes` + "`" + ` is merged role by role, so ` + "`" + `{"settings":{"run_overdue_minutes":{"reviewer":90}}}` + "`" + ` changes one threshold.
- A threshold is a whole number of minutes from 1 to 10080 (a week). Anything else is 400 and names the setting: ` + "`" + `settings.lane_stale_minutes: expected a whole number of minutes from 1 to 10080, got 0` + "`" + `.
- An agent key and the web UI may set ` + "`" + `merged_means_done` + "`" + `, ` + "`" + `coordinator_notes` + "`" + `, ` + "`" + `benchmarks_not_needed` + "`" + ` and the thresholds; ` + "`" + `default_agent_cap` + "`" + `, ` + "`" + `github_sync` + "`" + ` and ` + "`" + `benchmark_environment` + "`" + ` are the owner's. A request that sends the cap in effect beside other settings is not refused, so a client may send back what it read. No setting is changed by a request that is refused.
- ` + "`" + `hadron settings set merged-means-done on|off` + "`" + `, ` + "`" + `coordinator-notes on|off` + "`" + `, ` + "`" + `lane-stale-minutes N` + "`" + `, ` + "`" + `run-overdue-minutes <role> N` + "`" + `, ` + "`" + `benchmarks-not-needed on|off` + "`" + `, ` + "`" + `benchmark-environment NAME` + "`" + ` and ` + "`" + `default-agent-cap N` + "`" + ` set one setting each and print one line naming the setting and the value sent. The CLI has no command that reads the settings: read the project.

With ` + "`" + `merged_means_done` + "`" + ` on:

- A ` + "`" + `pr_opened` + "`" + ` event moves a ticket that is in_progress to in_review and records the pull request's URL and branch on it. In any other status the ticket stays where it is.
- A ` + "`" + `merged` + "`" + ` event moves a ticket in any open status to done: a merge is a fact, so it closes a ticket that was never claimed, was sent back with changes requested, or is blocked by an unfinished ticket (the log entry names the blockers). Acceptance criteria without a recorded result do not stop it, as they do not stop ` + "`" + `complete` + "`" + `. A ticket that is already done or cancelled stays as it is.
- The close fills the completion evidence: ` + "`" + `commit_sha` + "`" + ` is the merge commit, ` + "`" + `pull_request_url` + "`" + ` and ` + "`" + `branch` + "`" + ` are those of the ticket's ` + "`" + `pr_opened` + "`" + ` event for the same pull request (what the ticket had is kept when there is none), and ` + "`" + `completion_summary` + "`" + ` is "Merged in pull request #63 (ec639f9a1b2c)" unless the ticket already has a summary, which is kept. ` + "`" + `closed_at` + "`" + ` is set, and ` + "`" + `closed_by` + "`" + ` is the key that reported the event (its agent label, or its name), or ` + "`" + `github_sync` + "`" + ` for an event with that source.
- The event, the move and their log entries are one transaction. The move is logged as a manual completion is, with a ` + "`" + `completed` + "`" + ` entry such as "Closed by a merged event from coord-1: pull request #63 merged as ec639f9 (https://github.com/example/repo/pull/63)", whose metadata has ` + "`" + `event_id` + "`" + `, ` + "`" + `from_status` + "`" + ` and ` + "`" + `to_status` + "`" + `. The answer to the POST carries ` + "`" + `transition` + "`" + `: ` + "`" + `{"from":"in_review","to":"done"}` + "`" + `.
- A repeat of an event the ticket already has is not stored (200) and moves nothing, also after a reopen.
- A wrong close is undone with ` + "`" + `POST /tickets/{id}/reopen` + "`" + `, which takes an owner key.
- ` + "`" + `hadron close` + "`" + ` on a ticket the event already closed prints ` + "`" + `CAT-7 already done, closed by coord-1 (ec639f9a1b2c): nothing to do` + "`" + ` and succeeds.

With it off, no event of any type changes a ticket's status.

## Coordinator's notes

With the setting ` + "`" + `coordinator_notes` + "`" + ` on, a project's memories are notes that somebody keeps in order. Any agent suggests one; a coordinator or a person accepts, edits, pins or removes it. Hadron shows a note with its author and status, as information: it is not the owner's approval of anything.

**What wins.** The code, the spec and the ticket always win over a note. Point to them in a note and do not repeat them. **Never put a secret in a note**: Hadron takes its own API keys out of the text and recognises no other secret.

` + "`" + `` + "`" + `` + "`" + `bash
# Suggest a note. It is unreviewed, and has a reference such as CAT-N12.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" "$BASE/memories" \
  -d '{"body": "Migrations run as a job before the rollout", "type": "fact"}' | jq '.data.display_id'

# What a coordinator has to look at.
curl -s -H "$AUTH" "$BASE/memories/counts"
curl -s -H "$AUTH" "$BASE/memories?status=unreviewed"
` + "`" + `` + "`" + `` + "`" + `

- ` + "`" + `title` + "`" + ` is at most 120 characters, and the first line of the text when left out. ` + "`" + `type` + "`" + ` is fact (the default), definition, convention, howto, warning or plan. ` + "`" + `status` + "`" + ` is unreviewed, accepted or removed.
- ` + "`" + `review_on` + "`" + ` is a date. The day after it the note is ` + "`" + `out_of_date` + "`" + `: it may no longer hold. A plan gets a date 14 days after its creation unless it is given another.
- **Your own note** you may edit while it is unreviewed: the same key, or the same ` + "`" + `agent_id` + "`" + `, as the ` + "`" + `author` + "`" + ` it was suggested with. It stays unreviewed.
- **If you coordinate the project's agents**, say so on each request with ` + "`" + `"as_coordinator": true` + "`" + `: to accept, edit, pin, unpin or restore any note. Your edit also accepts the note. Without it the answer is 403 ` + "`" + `COORDINATOR_REQUIRED` + "`" + `. Nobody checks the claim, and the history keeps it: make it only when it is so. A person in the web UI makes none.
- **An edit** sends the ` + "`" + `version` + "`" + ` it started from. When somebody changed the note since, the answer is 409 ` + "`" + `NOTE_CHANGED` + "`" + `: read the note and decide again. Accept, pin, unpin and restore take a ` + "`" + `version` + "`" + ` too, and do not need one.
- **Deleting** takes no such claim. A removed note leaves the briefing, lists and search; ` + "`" + `?reason=` + "`" + ` is wrong, out_of_date, duplicate or other. ` + "`" + `GET /memories?status=removed` + "`" + ` lists what was removed. A restored note has the status it had, without its pin.
- **Erasing** removes a note and its history for good, such as one that held a secret. It is the owner's.

**In the briefing**, over REST, the CLI and MCP, are the pinned notes, each with its reference, its title and the start of its text, and how many notes are unreviewed or past their review date. Until one is pinned it has the newest notes, and so it has when every pinned one is past its date. A note past its date is not in the briefing. Read one in full with ` + "`" + `GET /memories/{id}` + "`" + `, ` + "`" + `hadron memory show CAT-N12` + "`" + ` or ` + "`" + `hadron_read` + "`" + `; ` + "`" + `hadron_find` + "`" + ` in notes gives each note's reference and status, and whether it may be out of date.

**In your ticket's work log, name each note you used and each that was wrong**, by its reference: ` + "`" + `POST /tickets/{id}/log` + "`" + `, ` + "`" + `hadron log` + "`" + ` or ` + "`" + `hadron_report` + "`" + `. It shows which notes are worth keeping.

With the setting off, a memory is its text, author and date, and the requests that need notes are 409 ` + "`" + `NOTES_OFF` + "`" + `. Deleting, listing what was deleted (` + "`" + `?status=removed` + "`" + `), restoring and erasing work in every project, by the memory's UUID.

With the CLI: ` + "`" + `hadron remember` + "`" + `, ` + "`" + `hadron memories --status=unreviewed` + "`" + `, ` + "`" + `hadron forget CAT-N12 --reason=wrong` + "`" + `, and ` + "`" + `hadron memory show` + "`" + `, ` + "`" + `history` + "`" + `, ` + "`" + `counts` + "`" + `, ` + "`" + `edit` + "`" + `, ` + "`" + `accept` + "`" + `, ` + "`" + `pin` + "`" + `, ` + "`" + `unpin` + "`" + `, ` + "`" + `restore` + "`" + ` and ` + "`" + `erase` + "`" + `; ` + "`" + `--coordinator` + "`" + ` makes the claim.

## Benchmarks

A benchmark is one number the project watches, such as the time to read one ticket. A job measures, and sends a run with a result for each benchmark; Hadron compares and says which are worse. Hadron measures nothing itself. A benchmark is named by its reference (` + "`" + `CAT-B3` + "`" + `), its key or its UUID.

` + "`" + `` + "`" + `` + "`" + `bash
# Define one. Every name in it, and each run, may be shown to everybody: no secrets, hostnames or addresses.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" "$BASE/benchmarks" \
  -d '{"key": "ticket-read", "name": "Read one ticket", "area": "API", "unit": "ms", "better": "lower", "kind": "timed", "how": "bench/run.sh ticket-read"}'

# Send a run. The second pass measured everything again.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" "$BASE/benchmark-runs" \
  -d '{"run_key": "job-20260131-0900", "environment": "production", "version": "abc1234", "measured_at": "2026-01-31T09:00:00Z",
       "results": [{"key": "ticket-read", "method": 1, "first": {"value": 31.2, "samples": 20, "low": 24, "high": 61},
                    "second": {"value": 29.8, "samples": 20}, "data_size": {"count": 1151, "of": "tickets"}}]}'

# Which are worse, or over target, and where? state is about one environment; these are about all.
curl -s -H "$AUTH" "$BASE/benchmarks?per_page=100" | jq -r '.data.items[] | select(.worse_in + .over_target_in != []) | "\(.display_id) worse in \(.worse_in), over target in \(.over_target_in)"'
` + "`" + `` + "`" + `` + "`" + `

| ` + "`" + `kind` + "`" + ` | Use it for | Measured | Limit | Compared when |
|---|---|---|---|---|
| timed | A time that is measured on purpose | twice, ` + "`" + `first` + "`" + ` and ` + "`" + `second` + "`" + ` | 15 % | both have 5 samples or more |
| exact | A size or a count that does not vary | once, ` + "`" + `first` + "`" + ` | 5 % | always |
| observed | A time read from records of normal use | once, ` + "`" + `first` + "`" + `, with the events as samples | 15 % | it has 5 events or more |

- **What counts** is the better of ` + "`" + `first` + "`" + ` and ` + "`" + `second` + "`" + `, in ` + "`" + `value` + "`" + `. A result is worse only when every measurement is over the limit, so one slow moment does not make it so.
- **The baseline** is the median of the benchmark's own first 3 results that are compared, for each environment and method. A run may hold only some of the benchmarks, and says nothing about the others. It then stays, so that a slow decline adds up; send runs in the order they were measured. A run of one environment is never compared with another's.
- **` + "`" + `state` + "`" + `** is new (no baseline yet), steady, better, worse or failed (the newest run could not measure it, and its ` + "`" + `error` + "`" + ` says why). ` + "`" + `over_target` + "`" + ` is beside it: a benchmark can be steady and over target. All of that is about one ` + "`" + `environment` + "`" + `: the one you ask for, or that of the newest run. ` + "`" + `worse_in` + "`" + ` and ` + "`" + `over_target_in` + "`" + ` name every environment where the benchmark is worse or over target, by the newest result there that was measured; look at them to find a slowdown. Those two include benchmarks that are switched off: read ` + "`" + `active` + "`" + ` beside them. A run with too few samples changes neither, and ` + "`" + `judged` + "`" + ` then has the result they come from.
- **A run is sent once.** A ` + "`" + `run_key` + "`" + ` the project has is 200 with the stored run, and with a ` + "`" + `warning` + "`" + `, also in ` + "`" + `meta.warnings` + "`" + `, when what you sent differs from it. An unknown key, or a ` + "`" + `method` + "`" + ` that is not the benchmark's current one, refuses the whole run with 400 that names each. A benchmark that could not be measured goes in with ` + "`" + `error` + "`" + ` in place of the measurements. With ` + "`" + `"history": true` + "`" + ` a run is shown and never compared, and may have any method.
- **A bad run is voided** with a ` + "`" + `reason` + "`" + ` and stays to be seen. It takes ` + "`" + `approved_by` + "`" + ` too, or is 403 ` + "`" + `APPROVAL_REQUIRED` + "`" + `, when that would end or ease that a benchmark is worse or over target, or would remove a compared result before there is a baseline, or the result an earlier method ended with. Nothing of a run is ever changed or deleted. A baseline that was made from it stays: set another when it is wrong.
- **When the script, or what it measures, changes**, raise ` + "`" + `method` + "`" + `. A new baseline starts from the next 3 runs. ` + "`" + `earlier_methods` + "`" + ` on a benchmark says what each method before ended with, against its baseline: several in a row that ended higher are a decline that the new baselines hid.

**Stricter is free, looser takes approval.** You may make a baseline, a limit or a target stricter, with a ` + "`" + `reason` + "`" + `. What makes one looser is 403 ` + "`" + `APPROVAL_REQUIRED` + "`" + `: a worse baseline, or one before the first 3 runs made it; a wider limit, also than the kind's own; an easier target in place of an approved one; switching the benchmark off; and a new method while it is worse or over target, or while it has compared results and no baseline. When a Project Admin or the owner has approved it, send who in ` + "`" + `approved_by` + "`" + `. Hadron keeps that name and yours beside it. **Never enter an approval that nobody gave.** Somebody signed in to the web UI approves in their own name, and has to be a Project Admin. With nobody signed in, the web UI needs the owner key, as for a gate (403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `), and a personal key cannot approve at all (403 ` + "`" + `SIGN_IN_REQUIRED` + "`" + `).

**A target** is a proposal until it is approved, and a proposal cannot be missed. Send one with a ` + "`" + `reason` + "`" + `. Hadron asks the owner about it with a decision, ` + "`" + `CAT-B3-T1` + "`" + `, whose answer is ` + "`" + `Approve 2000 ms` + "`" + ` or ` + "`" + `Reject` + "`" + `. Sending the same ` + "`" + `target` + "`" + ` with ` + "`" + `approved_by` + "`" + ` approves it too and answers the decision. An approved target that is made stricter goes on counting: ` + "`" + `approved_target` + "`" + ` is then still the value that ` + "`" + `target_approved_by` + "`" + ` approved, and ` + "`" + `target_tightened_by` + "`" + ` who made it stricter.

### When to collect results

Results are **due** when the newest run in the project's ` + "`" + `benchmark_environment` + "`" + ` was measured more than 7 days ago, when a deployment there that Hadron has on record ended after it, or when there is none. ` + "`" + `GET /benchmark-summary` + "`" + ` says so, and so does the project's dashboard. The briefing, over REST, the CLI and MCP, then has one line, as it has when a benchmark is flagged and waits for the owner: **mention it once at the start of the session, and collect nothing until you are asked.** Hadron does not know of deployments that were not recorded: after one of those, say that results will be waiting.

Over MCP, ` + "`" + `hadron_read` + "`" + ` with ` + "`" + `CAT-B3` + "`" + ` gives a benchmark with its newest results and changes, and ` + "`" + `hadron_decision` + "`" + ` records an answer.

### When one is worse or over target

Hadron opens a **flag**, and asks about it with a decision in the request that stored the run. An environment has one flag per benchmark: later bad results are added to the same question. ` + "`" + `flags` + "`" + ` on a benchmark has the open ones, and ` + "`" + `GET /decisions?status=open&benchmark_id=CAT-B3` + "`" + ` the question. **Show the person the question and enter their answer. Never answer it yourself, and file no ticket for it: the answer does.**

` + "```" + `bash
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions/CAT-B3-F1/answer" -d '{"chosen": "Accept 31 ms for 30 days", "decided_by": "owner", "note": "The release adds the index"}'
` + "```" + `

| ` + "`" + `chosen` + "`" + ` | What Hadron does | Who may decide |
|---|---|---|
| ` + "`" + `File a ticket` + "`" + ` | Files one in the backlog, high priority, with the figures, the data size and the versions since the last good run. The flag stays open and names it. It does not clear a gate | Anyone who may answer |
| ` + "`" + `Accept 31 ms` + "`" + `, ` + "`" + `Accept 31 ms for 30 days` + "`" + `, ` + "`" + `Accept 31 ms until 2031-01-31` + "`" + ` | Accepts the result that the question shows, for 90 days when it does not say. The unit may be left out, the number not. It covers what was wrong with that result, so it ends early when a later one is worse or wrong in another way, as below | A Project Admin or the owner |
| ` + "`" + `Change the baseline to 31` + "`" + `, ` + "`" + `Change the target to 40` + "`" + ` | Puts the number in force. One that leaves the benchmark worse or over target is 400 | A Project Admin or the owner |
| ` + "`" + `End the acceptance` + "`" + ` | Takes an acceptance back; send ` + "`" + `supersede` + "`" + `. Among the options while there is one | Anyone who may answer |

- **Any other answer is 400** and names these. The options of the question have the numbers that end it. In ` + "`" + `decided_by` + "`" + ` is who decided and in ` + "`" + `recorded_by` + "`" + ` who entered it, and the benchmark's history and its ticket have both.
- **It recovers by itself.** When a measured result is neither worse nor over target, or the run is voided, the flag closes, the open question is answered by Hadron, and the ticket's log says so. A run that failed to measure it ends nothing.
- **An acceptance that has passed its last day** no longer counts from then on. The next run in that environment, or change of the benchmark, asks again under the same key.
- **An acceptance ends** after its last day; with a result worse than the accepted one by more than the limit; with one that misses the target when the accepted one met it, or that is worse than the baseline when the accepted one only missed the target; when somebody ends it; when the baseline or the ` + "`" + `method` + "`" + ` changes; when the target is new or stricter, or the limit stricter; when the first baseline is made and the accepted result is worse than it; and when the run it was given for is voided. The benchmark's history says when and why, and while it is worse or over target the question is asked again. A good run in between does not end it: the flag closes, and when the benchmark gets worse again before the last day, the same flag opens with its acceptance. A looser target or limit does not end it either.
- **409 ` + "`" + `ANSWER_OUT_OF_DATE` + "`" + `**: the answer names another number than the question is about now, because a run came in after the person read it. Nothing is recorded, and the message has the new figures. Show the question again and ask again: never put the new number into an answer given for the old one.
- **409 ` + "`" + `DECISION_SETTLED` + "`" + `**: the flag is closed, or its ticket is filed already.

**To propose a number**, ask with ` + "`" + `benchmark_proposal` + "`" + `: ` + "`" + `{"key": "TARGET-1", "question": "Two seconds is what people notice", "benchmark_id": "CAT-B3", "benchmark_proposal": {"field": "target", "value": 2000}}` + "`" + `. ` + "`" + `field` + "`" + ` is ` + "`" + `target` + "`" + `, ` + "`" + `limit` + "`" + ` or ` + "`" + `baseline` + "`" + `, the last with ` + "`" + `benchmark_environment` + "`" + `. For a benchmark that is switched off it is 400, and switching one off answers every open proposal about it. Hadron writes the change at the head of the question; the answer is ` + "`" + `Approve 2000 ms` + "`" + `, which puts it in force, or ` + "`" + `Reject` + "`" + `. Approving names the number too, or is 400; another number than the one proposed now is 409 ` + "`" + `ANSWER_OUT_OF_DATE` + "`" + `. A baseline that was proposed before the ` + "`" + `method` + "`" + ` went up cannot be approved (409 ` + "`" + `DECISION_SETTLED` + "`" + `): reject it and propose another.

### Benchmarks at a gate

In a project with active benchmarks, a lane's gate is approved only when

1. no active benchmark is worse or over target in the gate's environment, or, when it has no results there, in any other, unless that is accepted (409 ` + "`" + `BENCHMARK_FLAGGED` + "`" + `), and
2. every active benchmark has a measured result there for the gate's version, from one run or several (409 ` + "`" + `BENCHMARK_RESULTS_MISSING` + "`" + `, naming each that failed or is missing). The owner can approve without them by saying why, in ` + "`" + `without_results` + "`" + `; the gate keeps the reason and who gave it.

- **The environment** is the project setting ` + "`" + `benchmark_environment` + "`" + `, ` + "`" + `production` + "`" + ` unless the owner changes it. Give heavy tests another name, and they never count. A benchmark that has results in other environments only, such as a size that CI measures, is not needed.
- **The version** is the commit, or else the version, of the lane's last succeeded deploy to that environment. Without one, send ` + "`" + `version` + "`" + ` when you submit. A result of something deployed there later counts too, when it was measured after that deploy started. A commit may be shortened to 7 digits or more.
- ` + "`" + `GET /gates/{id}` + "`" + ` has ` + "`" + `benchmarks` + "`" + `, with the ` + "`" + `version` + "`" + ` and what is ` + "`" + `missing` + "`" + ` and ` + "`" + `flagged` + "`" + `. Look before you submit: submitting is not refused.
- A project without active benchmarks has none of this.

With the CLI: ` + "`" + `hadron bench list` + "`" + `, ` + "`" + `show` + "`" + `, ` + "`" + `history` + "`" + `, ` + "`" + `define` + "`" + `, ` + "`" + `edit` + "`" + `, ` + "`" + `baseline` + "`" + `, ` + "`" + `send <file>...` + "`" + `, ` + "`" + `runs` + "`" + ` and ` + "`" + `void` + "`" + `. ` + "`" + `send` + "`" + ` takes files with the body of ` + "`" + `POST /benchmark-runs` + "`" + ` and sends the first measured first.

## Milestone events

A milestone event records a pipeline stage a ticket passed through. It changes the ticket's status only in a project that has the ` + "`" + `merged_means_done` + "`" + ` setting on, which is off by default; see "Project settings" above.

` + "```bash" + `
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" -d '{"type": "pr_opened", "data": {"pr_number": 41, "pr_url": "https://example.com/pulls/41", "branch": "cat-7-auth"}}'
` + "```" + `

` + "`" + `data` + "`" + ` holds the fields of the event's type and no others. A field marked * is required; a wrong or unknown one is 400 naming it, as in ` + "`data.pr_number: expected an integer, got a string`" + `.

| type | data | Notes |
|---|---|---|
| pr_opened | pr_number*, pr_url*, branch | pr_number is a whole number from 1 |
| ci | result*, minutes, attempt, pr_number, head_sha | result: pass or fail. attempt counts the pull request's CI runs from 1. pr_number is the pull request the run was on: left out, it is filled with the ticket's latest (see below). head_sha is the commit the run was on, 7 to 40 hexadecimal characters: optional, and what the GitHub sync sends instead of attempt |
| review | verdict*, run_id, fix_now, follow_up, dropped | verdict: approved, changes_requested or rejected. run_id is the reviewer's agent run. The three counts are whole numbers, 0 when left out |
| fix_round | round*, reason, pr_number | round counts from 1. pr_number is filled as for ci |
| merge_queued | pr_number* | |
| merge_dropped | reason*, pr_number | reason: conflict, flaky or failure. pr_number is the pull request that left the queue: left out, it is filled with that of the ticket's newest merge_queued event at or before the drop |
| merged | pr_number*, commit_sha* | |
| flaky_test | test*, ticket | ticket is the follow-up ticket: a display id or UUID of this project |
| deployed | deploy_id*, environment, version, commit_sha | deploy_id names the deploy: any text. A succeeded deploy record writes this event itself, on each merged ticket of its wave, with the deploy's UUID as deploy_id; post it by hand only for a deploy that has no record |

- ` + "`" + `occurred_at` + "`" + ` is when it happened: now when left out, an earlier RFC 3339 time when you report late, never a time in the future (400; a clock up to a minute ahead of the server is let through).
- ` + "`" + `source` + "`" + ` is coordinator (default) or github_sync. ` + "`" + `run_id` + "`" + ` is the agent run the event belongs to and must be a run of this project (400 otherwise).
- The event takes ` + "`" + `lane_id` + "`" + ` and ` + "`" + `wave_id` + "`" + ` from the open wave the ticket is in, and counts as a heartbeat for that lane, unless its source is github_sync: the sync is not the lane's coordinator. A ticket in no open wave gives it the closed wave the ticket was put in last (by the time it was added to the wave), so an event reported after its wave closed, a late fix_round or deployed, still belongs to that wave and lane. A cancelled wave does not count, and a ticket with neither gets an event without them.
- Each event is also written to the ticket's log as an entry with event_type milestone (kind queue_drop for merge_dropped, flake for flaky_test, otherwise info), so it shows in ` + "`" + `GET /tickets/{id}/log` + "`" + ` and in the activity feed. The entry's ` + "`" + `metadata.event` + "`" + ` is the event.
- Reporting an event the ticket already has stores nothing and answers 200 with the event stored first, so a coordinator and a GitHub sync can both report. The same event is: pr_opened or merged for the same pr_number; ci for the same attempt of the same pr_number; merge_queued for the same pr_number with no merge_dropped of that pull request in between (queueing again after a drop is a new event); merge_dropped for the same pull request with no merge_queued of it in between (a drop sent without pr_number is of the pull request queued last); deployed for the same deploy_id. Anything else is always stored.
- The GitHub sync, when the deployment runs it and the project's owner has turned ` + "`" + `github_sync` + "`" + ` on, records pr_opened, ci, merge_queued, merge_dropped and merged with source github_sync from the repository's pull requests, with GitHub's times as ` + "`" + `occurred_at` + "`" + `. Keep reporting as before: your report and the sync's of one event are stored once, whichever comes first. pr_opened and merged match on pr_number (` + "`" + `commit_sha` + "`" + ` is not compared, so twelve characters and forty are the same merge). For ci the sync knows the commit and not your attempt, and sends ` + "`" + `{"result", "minutes", "pr_number", "head_sha"}` + "`" + `: two ci events of one pull request are the same run when they name the same attempt; or both name a commit, the first twelve characters and the results agree, and at most one names an attempt; or one names only a commit and the other only an attempt, the results agree, and the report by attempt is not older than the start of the run the sync saw (its time less its minutes). The stored event then takes the field it lacked, so it carries both ` + "`" + `attempt` + "`" + ` and ` + "`" + `head_sha` + "`" + ` and cannot be matched a second time: two runs with the same result stay two events. Send ` + "`" + `attempt` + "`" + ` (or ` + "`" + `head_sha` + "`" + `, which matches exactly): a ci event with neither is always stored. For the merge queue the sync reads the pull request's whole history, so once it has recorded a merge_queued (or a merge_dropped) of a pull request, a coordinator's merge_queued (or merge_dropped) for that pull request answers 200 with the newest one the sync recorded and stores nothing; a queueing you report before the sync has seen it then appears at the sync's next run. The sync records every drop with reason failure, since GitHub gives none.
- A ticket can have more than one pull request, and each has its own CI attempts: ` + "`" + `{"result": "pass", "minutes": 7, "attempt": 1, "pr_number": 61}` + "`" + ` and the same with ` + "`" + `"pr_number": 65` + "`" + ` are two events. A ci or fix_round event sent without ` + "`" + `pr_number` + "`" + ` gets the pr_number of the ticket's newest pr_opened event at or before the event's ` + "`" + `occurred_at` + "`" + `, and the answer shows it; so report pr_opened first, and send ` + "`" + `pr_number` + "`" + ` yourself when two pull requests of one ticket are open at once. A ticket with no pr_opened event by then leaves the event without one, and its ci attempts are then told apart by attempt alone, as are ci events stored before pr_number existed: such an older event counts for the pull request that was the ticket's latest when it occurred, so repeating it with that pr_number stores nothing. A fix_round is never a duplicate.

### GitHub sync

An optional job of the deployment (` + "`" + `hadron github-sync` + "`" + `, run by a Kubernetes CronJob every few minutes; the chart's ` + "`" + `githubSync` + "`" + ` values) that records milestone events from GitHub so that no agent has to. It is off unless the operator enabled the job and the project's owner turned the ` + "`" + `github_sync` + "`" + ` setting on (` + "`" + `hadron settings set github-sync on` + "`" + ` with an owner key). The project's ` + "`" + `repository` + "`" + ` names the GitHub repository (` + "`" + `acme/widgets` + "`" + ` or its URL).

- **Which tickets.** A pull request names a ticket by its key, the project's code and the number in any case (` + "`" + `CAT-12` + "`" + `, ` + "`" + `cat-12` + "`" + `), in its title or its branch name (` + "`" + `cat-12-fix-login` + "`" + `), or in its body directly after one of GitHub's closing words (close, closes, closed, fix, fixes, fixed, resolve, resolves, resolved, as in "Closes CAT-12 and CAT-13"). A key the body only mentions is partial, unless the title or the branch names that ticket; code in the body, fenced or in backticks, is not read. Another project's keys are not read, and a key that names no ticket is passed over. A pull request that names several tickets in full records its events on each.
- **Partial.** A key directly after one of these words, in the title or the body, names the ticket as partial: ` + "`" + `part of` + "`" + `, ` + "`" + `partial` + "`" + `, ` + "`" + `partially` + "`" + `, ` + "`" + `partly` + "`" + ` (each of these three with up to two words after it, as in "partially fixes CAT-12"), ` + "`" + `refs` + "`" + `, ` + "`" + `ref` + "`" + `, ` + "`" + `references` + "`" + `, ` + "`" + `related to` + "`" + `, ` + "`" + `relates to` + "`" + `, ` + "`" + `see` + "`" + `, ` + "`" + `see also` + "`" + `, ` + "`" + `towards` + "`" + `, ` + "`" + `toward` + "`" + `, ` + "`" + `follow-up to` + "`" + ` (also for, on), ` + "`" + `prepares` + "`" + `, ` + "`" + `prepares for` + "`" + `, ` + "`" + `preparation for` + "`" + `. The word covers a list ("Refs CAT-12, CAT-13 and CAT-14"), and a ticket named as partial anywhere in the title or body is partial whatever the branch is called. A partial ticket gets a line in its log (event_type github_sync) when the pull request is first seen and another when it merges; no event is recorded on it and it never moves. A pull request that names more than 10 tickets in full is treated as a list: every one is logged only.
- **What is recorded.** For an open pull request: pr_opened; ci once CI has finished on its head commit; merge_queued and merge_dropped from its merge queue history. For a merged one the same, then merged with the merge commit. A pull request closed without merging records nothing; a ticket that has its pr_opened event gets a line in its log and stays where it is.
- **CI.** The result is read from the GitHub Actions runs on the head commit (each workflow's latest run) and the commit's combined status. While any is running, queued or waiting for approval nothing is recorded. Then any failure (failure, timed_out, startup_failure, or a failed or errored status) makes it fail, and at least one success with no failure makes it pass; cancelled, skipped and neutral runs say nothing. A new result on a new commit, or a different result on the same commit after a re-run, is a new event.
- **Closing.** With ` + "`" + `merged_means_done` + "`" + ` on, the sync's merged event closes the ticket as any merged event does, and ` + "`" + `closed_by` + "`" + ` is github_sync. With it off the sync moves nothing.
- A coordinator that also reports is not counted twice: see the rules above.

### Stage

A ticket's ` + "`" + `stage` + "`" + ` says where it stands in the pipeline. Nobody sets it: Hadron derives it each time the ticket is read, so a create or a PATCH that sends ` + "`" + `stage` + "`" + ` is refused as an unknown field. Report milestone events and the stage follows. It is on the ticket wherever a ticket is returned, and ` + "`" + `GET /tickets` + "`" + `, ` + "`" + `/tickets/count` + "`" + ` and ` + "`" + `/tickets/summary` + "`" + ` filter by it (` + "`" + `stage=in_review,in_merge_queue` + "`" + `).

| stage | The ticket's latest milestone event is |
|---|---|
| building | ci with result fail, review with verdict changes_requested or rejected, fix_round or merge_dropped; or it has no events and its status is in_progress |
| in_ci | pr_opened |
| in_review | ci with result pass, or review with verdict approved (until it is queued) |
| in_merge_queue | merge_queued |
| merged | merged |
| deployed | deployed |
| waiting_on_owner | anything: the ticket has an open decision (one about the ticket itself, neither answered nor superseded). Answering it gives the ticket back the stage of its events |

- Latest is by occurred_at, and by when it was reported for two events at the same time, so an event reported late with an earlier occurred_at does not move the stage back.
- flaky_test never changes the stage: the stage is that of the latest event of any other type.
- A ticket with no such event and no open decision has no stage, unless it is in_progress. The field is then left out, and no value of the filter matches it.
- The stage is separate from the status: events do not change the status unless the project has ` + "`" + `merged_means_done` + "`" + ` on, and a done ticket whose pull request was merged has stage merged until a deployed event arrives.

## Decisions

A decision is a question for the owner and, once it is answered, the answer. It is a record, not a log line, so a brief or a review can find it. A decision with no answer is an open question.

` + "```" + `bash
# Ask. The decision is about one ticket, spec, lane or benchmark.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions" -d '{"key": "CR-4", "question": "Keep the v1 export format?", "options": ["keep", "drop"], "ticket_id": "CAT-19"}'

# Record the answer. decided_by is who decided; you are kept as recorded_by.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions/CR-4/answer" -d '{"chosen": "keep", "decided_by": "owner", "note": "Two customers still read it"}'

# The owner changed their mind: the new answer supersedes the old record.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/decisions/CR-4/answer" -d '{"chosen": "drop", "decided_by": "owner", "supersede": true}'

# Search by key or text; read one with its history.
curl -s -H "$AUTH" "$BASE/decisions?q=export"
curl -s -H "$AUTH" "$BASE/decisions/CR-4" | jq '.data | {key, status, chosen, history: [.history[].chosen]}'
` + "```" + `

- **Target.** Exactly one of ` + "`" + `ticket_id` + "`" + ` (display id or UUID), ` + "`" + `spec_id` + "`" + ` (display id or UUID), ` + "`" + `lane_id` + "`" + ` (display id or UUID) and ` + "`" + `benchmark_id` + "`" + ` (reference, key or UUID). None or more than one: 400. A deleted ticket or spec: 409 ` + "`" + `DELETED` + "`" + `.
- **Key.** Letters, digits, dots, hyphens and underscores, up to 64 characters. One current decision per key in a project, whatever its case: a taken key is 409 ` + "`" + `DUPLICATE_DECISION_KEY` + "`" + `. ` + "`" + `{id}` + "`" + ` in a path is the key or the UUID; a key names the current record.
- **Who.** Any key may ask and answer, and so may the web UI. ` + "`" + `asked_by` + "`" + ` is who created the record and ` + "`" + `recorded_by` + "`" + ` who entered the answer: ` + "`" + `agent_id` + "`" + ` when sent, otherwise the key's agent label or name, and the signed-in person, or ` + "`" + `web_ui` + "`" + ` with nobody signed in, for the web UI. ` + "`" + `decided_by` + "`" + ` is who made the decision and is always required with an answer; it is never guessed. Somebody signed in answers as themselves.
- **Asking with the answer.** ` + "`" + `POST /decisions` + "`" + ` with ` + "`" + `chosen` + "`" + ` and ` + "`" + `decided_by` + "`" + ` records a decision that is already made. ` + "`" + `note` + "`" + `, ` + "`" + `decided_by` + "`" + ` and ` + "`" + `decided_at` + "`" + ` without ` + "`" + `chosen` + "`" + ` are refused. ` + "`" + `decided_at` + "`" + ` is now when left out. ` + "`" + `chosen` + "`" + ` is free text and need not be one of ` + "`" + `options` + "`" + `, except for the two kinds of decision about a benchmark that Hadron carries out; see "When one is worse or over target".
- **Status.** ` + "`" + `open` + "`" + `, ` + "`" + `decided` + "`" + ` or ` + "`" + `superseded` + "`" + `, read off the record. ` + "`" + `GET /decisions` + "`" + ` lists open and decided; ` + "`" + `?status=superseded` + "`" + ` lists history.
- **Nothing is edited or deleted.** An open decision is answered once. Answering one that has an answer is 409 ` + "`" + `DECISION_ANSWERED` + "`" + `, with the answer in the message, so two agents cannot overwrite one another unnoticed; ` + "`" + `"supersede": true` + "`" + ` writes the new answer as a new record (201) and keeps the old one. To reword a question or move it to another target, ` + "`" + `POST /decisions` + "`" + ` with ` + "`" + `supersedes` + "`" + ` naming the old record. A superseded record cannot be answered or superseded again: 409 ` + "`" + `DECISION_SUPERSEDED` + "`" + `. There is no delete.
- **On a ticket.** Asking, answering or superseding a decision about a ticket writes an entry of kind ` + "`" + `decision` + "`" + ` to that ticket's log, with ` + "`" + `decision_id` + "`" + ` in its metadata.
- **On a lane.** Asking, answering or superseding a decision about a lane writes an entry of kind ` + "`" + `decision` + "`" + ` to that lane's log, with ` + "`" + `decision_id` + "`" + ` naming the record, in the same transaction as the decision, and counts as a heartbeat of the lane. You do not need to post one yourself; ` + "`" + `POST /lanes/{id}/log` + "`" + ` still takes a ` + "`" + `decision` + "`" + ` entry, for a decision about a ticket or a spec that matters to the lane.
- **In a ticket's brief.** ` + "`" + `GET /tickets/{id}` + "`" + ` carries ` + "`" + `decisions` + "`" + `: every current decision, open and decided, about the ticket, about its spec, or about a lane that has the ticket in a wave that was not cancelled, oldest first. Each is the whole record plus ` + "`" + `about` + "`" + `: ` + "`" + `ticket` + "`" + `, ` + "`" + `spec` + "`" + ` or ` + "`" + `lane` + "`" + `. Read the ticket before starting it and you have every decision that bears on it; nobody has to paste them. The lists of tickets do not carry them.
- **In the briefing.** ` + "`" + `ignite` + "`" + ` lists the open decisions of the project, the questions about benchmarks among them.

## Lane gates

A gate is where a lane ends when the owner has to approve it: the lane's agents open the gate, fill its checklist, and submit it with evidence; the owner approves or rejects it. Approving closes the lane. A lane has one gate at a time, and its display id is the lane's with ` + "`" + `-G1` + "`" + ` (CAT-L1-G1).

` + "```" + `bash
# Open the gate on the lane. It starts open, with no items.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/lanes/CAT-L1/gates" -d '{"title": "Rate limits are ready to ship", "agent_id": "coord-1"}'

# Any agent adds what the gate must not pass without, as it finds it. An item is changed by its id.
ITEM=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/gates/CAT-L1-G1/items" -d '{"text": "Load test at 200 requests a second", "kind": "check", "source_ticket": "CAT-7", "agent_id": "agent-2"}' | jq -r .data.id)
ITEM2=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/gates/CAT-L1-G1/items" -d '{"text": "Reset mail arrives on staging", "kind": "deploy_step", "agent_id": "coord-1"}' | jq -r .data.id)

# The items again, with their ids, at any time.
curl -s -H "$AUTH" "$BASE/gates/CAT-L1-G1" | jq -r '.data.items[] | "\(.id) \(.state) \(.kind): \(.text)"'

# Resolve each item: done, or waived with the reason.
curl -s -X PATCH -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/gate-items/$ITEM" -d '{"state": "done", "agent_id": "agent-2"}'
curl -s -X PATCH -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/gate-items/$ITEM2" -d '{"state": "waived", "waive_note": "Staging has no mail server; checked by hand", "agent_id": "coord-1"}'

# Submit, with what the owner should look at. The lane moves to at_gate.
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/gates/CAT-L1-G1/submit" -d '{"evidence": "## Rate limits\n- Pull requests 41 and 42 merged\n- Load test: 0 errors at 200 rps", "agent_id": "coord-1"}' | jq -r .data.status    # submitted
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1" | jq -r .data.status    # at_gate
` + "```" + `

From here the lane waits for the owner, who decides in the web UI, on the Gate tab of the lane's page, or with the call below. It is the owner's call and takes the owner's key; it is shown so that you know what moves the lane, not for you to send.

` + "```" + `bash
# The owner, with an owner key. The same call with an agent key, or with no key, is 403 OWNER_KEY_REQUIRED.
OWNER_AUTH="X-API-Key: $HADRON_OWNER_KEY"
curl -s -X POST -H "$OWNER_AUTH" -H "Content-Type: application/json" \
  "$BASE/gates/CAT-L1-G1/decide" -d '{"decision": "approve", "notes": "Checked on staging"}' | jq -r .data.status    # approved
curl -s -H "$AUTH" "$BASE/lanes/CAT-L1" | jq -r .data.status    # closed
` + "```" + `

With the CLI: ` + "`" + `hadron gate new CAT-L1 "Rate limits are ready to ship"` + "`" + `, ` + "`" + `hadron gate item add CAT-L1-G1 --ticket=CAT-7 "Load test at 200 requests a second"` + "`" + `, ` + "`" + `hadron gate item done CAT-L1-G1 1` + "`" + `, ` + "`" + `hadron gate item waive CAT-L1-G1 2 --note="..."` + "`" + `, ` + "`" + `hadron gate submit CAT-L1-G1 --evidence="..."` + "`" + ` (or ` + "`" + `--evidence-file=PATH` + "`" + `), ` + "`" + `hadron gate show CAT-L1-G1` + "`" + ` and ` + "`" + `hadron gate withdraw CAT-L1-G1` + "`" + `. An item is its number in ` + "`" + `gate show` + "`" + `, or its UUID. There is no command that decides.

- **Items.** An item is ` + "`" + `open` + "`" + `, ` + "`" + `done` + "`" + ` or ` + "`" + `waived` + "`" + `. Waiving needs ` + "`" + `waive_note` + "`" + `, which is kept on the item and in the lane log. ` + "`" + `kind` + "`" + ` is ` + "`" + `check` + "`" + `, ` + "`" + `decision` + "`" + ` or ` + "`" + `deploy_step` + "`" + `; a ` + "`" + `decision` + "`" + ` item is free text and is not tied to a decision record, so mark it done when the decision is answered. Items are added and changed only while the gate is ` + "`" + `open` + "`" + ` or ` + "`" + `rejected` + "`" + `: 409 ` + "`" + `GATE_NOT_EDITABLE` + "`" + ` otherwise.
- **Submitting** is refused with 400 while any item is open, and the message lists the open items with their ids. It is also refused while a wave of the lane is neither closed nor cancelled, an agent run or a deploy of the lane is still running, or a decision about the lane or one of its tickets is open, naming each: approving closes the lane, so the owner is not asked to approve unfinished work. The approval checks the same again. The lane must be active.
- **User acceptance.** Beside the checklist, which says your work is done, a gate can have a list of things for a person to try in the running application. Write one when the lane changes something people can see, before you submit: ` + "`" + `POST /gates/{id}/acceptance` + "`" + ` with ` + "`" + `step` + "`" + ` (one action), ` + "`" + `expect` + "`" + ` (one visible result) and, when there is a page for it, ` + "`" + `url` + "`" + `. Word it for somebody who did not build it, and put no password or key in it. The list does not change while the gate is submitted. People mark each item ` + "`" + `passed` + "`" + `, ` + "`" + `failed` + "`" + ` or ` + "`" + `skipped` + "`" + `; an agent key cannot (403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `). The gate is approved only when every item passed or was skipped. After a rejection ` + "`" + `GET /gates/{id}` + "`" + ` shows what failed and why in each item's ` + "`" + `mark` + "`" + `; the next submission starts unmarked, with the last result in ` + "`" + `previous` + "`" + `.
- **While the gate is submitted** it waits for the owner: ` + "`" + `ignite` + "`" + ` lists it under "Gates awaiting the owner" with how long it has waited. Its items do not change, and the lane cannot be moved by hand: ` + "`" + `POST /lanes/{id}/transition` + "`" + ` is 400 naming the gate. The lane takes no new wave (400) and no new run (409 ` + "`" + `GATE_SUBMITTED` + "`" + `) either: the owner decides on the lane as it stands. To change something, ` + "`" + `POST /gates/{id}/withdraw` + "`" + ` takes the submission back: the gate returns to ` + "`" + `open` + "`" + ` (or ` + "`" + `rejected` + "`" + `) and the lane to ` + "`" + `active` + "`" + `.
- **Deciding is the owner's.** ` + "`" + `POST /gates/{id}/decide` + "`" + ` takes an owner key; an agent key and a request with no key get 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `. A coordinator never holds an owner key and never decides its own gate. ` + "`" + `approve` + "`" + ` sets the gate to ` + "`" + `approved` + "`" + ` and the lane to ` + "`" + `closed` + "`" + `; both are final. ` + "`" + `reject` + "`" + ` needs notes, sets the gate to ` + "`" + `rejected` + "`" + ` and returns the lane to ` + "`" + `active` + "`" + `: read ` + "`" + `decision_notes` + "`" + ` on the gate (the briefing shows them), reopen or add items, do the work and submit the same gate again. ` + "`" + `round` + "`" + ` counts the submissions.
- **A lane that waits on a gate.** ` + "`" + `requires_gate_id` + "`" + ` on a lane (in ` + "`" + `POST /lanes` + "`" + ` or ` + "`" + `PATCH /lanes/{id}` + "`" + `, by display id or UUID; ` + "`" + `null` + "`" + ` lifts it) names a gate of another lane. Starting the lane is 400 naming the gate until the owner has approved it. The gate must be another lane's, in the same project, and two lanes cannot wait on each other.
- **The lane log** has a ` + "`" + `note` + "`" + ` entry for a gate opened and an item added, waived or reopened, and a ` + "`" + `status` + "`" + ` entry for each submission, withdrawal and decision, with the owner's notes as its reason. Every gate write is a heartbeat of the lane.

### What a refusal means, and the way out

Nothing on a lane is forced. A refusal names what is in the way by the id to act on it with, and the way past it is the call that deals with that. Each is 400 ` + "`" + `BAD_REQUEST` + "`" + ` unless a code is given.

| You wanted to | Refused because | Do this |
|---|---|---|
| Start a wave | Its lane is not active | Start the lane (` + "`" + `POST /lanes/{id}/transition` + "`" + `); a lane at its gate takes the gate's withdrawal first |
| Start a lane | It requires a gate that is not approved | Wait for the owner's approval of that gate, or lift the requirement: ` + "`" + `PATCH /lanes/{id}` + "`" + ` with ` + "`" + `"requires_gate_id": null` + "`" + ` |
| Mark a wave merged | A ticket that is not cancelled is neither done nor has a ` + "`" + `merged` + "`" + ` event | Post the ticket's ` + "`" + `merged` + "`" + ` event when its pull request lands, or move it out of the wave with ` + "`" + `PUT /waves/{id}/tickets` + "`" + ` and a reason |
| Start a deploy | 409 ` + "`" + `WAVE_NOT_MERGED` + "`" + `: the wave is not merged | Mark the wave merged first |
| Start a deploy | 409 ` + "`" + `DEPLOY_RUNNING` + "`" + `: the wave has a running deploy to that environment | Finish that deploy, named in the message |
| Finish a deploy | 409 ` + "`" + `DEPLOY_FINISHED` + "`" + `: it finished with another status | Start another deploy. Only succeeded to rolled_back is still open |
| Finish a deploy by its wave | 409 ` + "`" + `DEPLOY_NOT_RUNNING` + "`" + `: the wave has no running deploy | Name the deploy by its id, or start one |
| Close a wave | A ticket is neither done nor cancelled, or a deploy of the wave is running | Close or cancel the ticket, or move it to another wave; finish the deploy |
| Cancel a wave | No ` + "`" + `reason` + "`" + `, or a run of the wave is running | Send the reason; end the run (` + "`" + `POST /runs/{id}/end` + "`" + `) |
| Add a wave, or start a run | The lane's gate is submitted (a run: 409 ` + "`" + `GATE_SUBMITTED` + "`" + `) | Wait for the owner, or ` + "`" + `POST /gates/{id}/withdraw` + "`" + ` |
| Open a gate | 409 ` + "`" + `LANE_HAS_GATE` + "`" + `: the lane has one that is not approved | Use that gate: a rejected gate is submitted again |
| Add or change a gate item | 409 ` + "`" + `GATE_NOT_EDITABLE` + "`" + `: the gate is submitted or approved | Withdraw a submitted gate; an approved gate is final |
| Submit a gate | An item is open; a wave is neither closed nor cancelled; a run or a deploy is running; a decision about the lane or its tickets is open; the lane is not active | Resolve each one named, then submit again |
| Have a gate approved | 409 ` + "`" + `BENCHMARK_FLAGGED` + "`" + `: a benchmark is worse or over target. One without a decision was not asked about yet: the next run there, or a change to the benchmark, asks | Fix it and send a run, or have the owner answer its decision with an acceptance |
| Have a gate approved | 409 ` + "`" + `BENCHMARK_RESULTS_MISSING` + "`" + `: a benchmark has no measured result for the version | Run the measuring job for that version. Or the owner approves with a reason |
| Withdraw a gate | 409 ` + "`" + `GATE_NOT_SUBMITTED` + "`" + `: it is not submitted | Nothing to take back: the owner has decided, or it was never submitted |
| Close a lane | A wave is open, a run or a deploy is running, or a decision is open | Close or cancel the wave, end the run, finish the deploy, have the decision answered |
| Close a lane | It has a gate | Submit the gate: the owner's approval closes the lane. A lane that will not be finished is abandoned, with a reason |
| Move a lane by hand | Its gate is submitted | Wait for the owner, or withdraw the gate |
| Abandon a lane | No ` + "`" + `reason` + "`" + `; a wave is open; a run or a deploy is running; or a planned lane requires this lane's gate | Send the reason, deal with what is named, and lift the other lane's ` + "`" + `requires_gate_id` + "`" + ` |
| Set an agent cap, decide a gate, reopen a ticket | 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + ` | It is the owner's: ask the owner, with a decision record. Do not look for an owner key |

## Keys and who may do what

A project has up to 50 API keys of its own, each with a name, a role (` + "`" + `agent` + "`" + ` or ` + "`" + `owner` + "`" + `), and optionally an agent label (` + "`" + `agent_id` + "`" + `) and an expiry (` + "`" + `expires_at` + "`" + `). The role decides what the key may do. Its tool set (` + "`" + `tool_set` + "`" + `) decides which MCP tools it sees at ` + "`" + `/mcp` + "`" + `, and nothing over REST: ` + "`" + `reader` + "`" + ` to look and change nothing, which is the set of every read-only key, ` + "`" + `core` + "`" + ` to work a task as well, ` + "`" + `planner` + "`" + ` to file and shape work as well, ` + "`" + `coordinator` + "`" + ` to run a lane as well.

| Who | Reads | Ordinary writes | Owner-only actions |
|---|---|---|---|
| An agent key (` + "`" + `X-API-Key` + "`" + `) | Yes | Yes, recorded under the key's agent label, or its name | No: 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + ` |
| A personal key | While its person has a role in the project; else 403 ` + "`" + `KEY_SUSPENDED` + "`" + ` | From the role Contributor up; 403 ` + "`" + `ROLE_REQUIRED` + "`" + ` for a read-only key or a Viewer's | No: 403 ` + "`" + `SIGN_IN_REQUIRED` + "`" + `, nor settings, keys, deletes or new projects |
| A read-only key (` + "`" + `"access": "viewer"` + "`" + `) | Yes | No: 403 ` + "`" + `ROLE_REQUIRED` + "`" + ` | No |
| An owner key | Yes | Yes | Yes |
| A provisioning key (` + "`" + `hdn_prov_...` + "`" + `) | No: 403 ` + "`" + `PROVISIONING_KEY_REFUSED` + "`" + ` | Creates projects and revokes the keys it made, and nothing else | No |
| The web UI in a browser, with no key | Yes | Yes, recorded as ` + "`" + `web_ui` + "`" + ` | No: 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `, until the owner enters an owner key in the page |
| Somebody signed in to the web UI | In the projects they have a role in; others are 404, and left out of lists that span projects | From the role Contributor up; 403 ` + "`" + `ROLE_REQUIRED` + "`" + ` below it | From the role Project Admin, with no key |
| Any other request with no key | Yes, unless the server runs with ` + "`" + `REQUIRE_API_KEY=true` + "`" + ` | No: 401 ` + "`" + `UNAUTHORIZED` + "`" + ` | No |

**A server that requires sign-in** (` + "`" + `GET /api/v1/me` + "`" + ` says ` + "`" + `"sign_in": "required"` + "`" + `) refuses every request with neither a session nor a valid key with 401 ` + "`" + `UNAUTHORIZED` + "`" + `, reads included, whatever its ` + "`" + `Origin` + "`" + `. Only ` + "`" + `/health` + "`" + `, ` + "`" + `/ready` + "`" + `, ` + "`" + `/version` + "`" + `, ` + "`" + `/me` + "`" + `, this reference, the onboarding guide and the OpenAPI document need neither. Your key goes on working over REST, the CLI and ` + "`" + `/mcp` + "`" + ` for reads and ordinary writes, and the project list, the activity feed and the suggestions answer for its project alone. No key, an owner key included, changes settings or keys, deletes, creates a project or does what is the owner's there: 403 ` + "`" + `SIGN_IN_REQUIRED` + "`" + `, and a person who is signed in does it.

**The owner-only actions**, all of them:

- deciding a gate: ` + "`" + `POST /gates/{id}/decide` + "`" + `;
- marking a gate's user acceptance list: ` + "`" + `PUT /gate-acceptance/{id}/mark` + "`" + ` and ` + "`" + `DELETE /gate-acceptance/{id}/mark` + "`" + `, which somebody signed in as a Contributor may also do;
- reopening a done or cancelled ticket: ` + "`" + `POST /tickets/{id}/reopen` + "`" + `;
- erasing a memory for good: ` + "`" + `POST /memories/{id}/erase` + "`" + `;
- approving what makes a benchmark looser, in the web UI or with a personal key. An agent key may enter what the owner approved, in ` + "`" + `approved_by` + "`" + `;
- creating a key with ` + "`" + `"role": "owner"` + "`" + `, and rotating or revoking an owner key;
- an agent cap: ` + "`" + `agent_cap` + "`" + ` on ` + "`" + `POST /lanes` + "`" + ` when it is not the project's default, ` + "`" + `agent_cap` + "`" + ` on ` + "`" + `PATCH /lanes/{id}` + "`" + ` when it is not the lane's own, and ` + "`" + `settings.default_agent_cap` + "`" + ` on ` + "`" + `PATCH /api/v1/projects/{slug}` + "`" + ` when it is not the value in effect. ` + "`" + `POST /api/v1/projects` + "`" + ` takes no other default cap either: a new project has no owner key yet.

Everything else takes any key of the project, the planning, the runs, the events, the deploys, the gate up to its submission, the decisions and the other settings included.

**Personal keys.** Somebody signed in to the web UI can make keys of their own, for their agents. Such a key never does more than its person may at that moment: a change to their role counts at the key's next request, and one in Catalyst within 60 seconds. It is suspended while they have no access and works again when they do. It expires after 90 days unless another time is given, 365 at most.

**Provisioning keys.** A script that sets up projects has a key of no project, which a Hadron Admin makes in the web UI. It takes two requests: ` + "`" + `POST /api/v1/projects` + "`" + `, whose answer has the new project's first key and that key's ` + "`" + `key_id` + "`" + `, and ` + "`" + `DELETE /api/v1/provisioned-keys/{key_id}` + "`" + `. Every other request with it is 403 ` + "`" + `PROVISIONING_KEY_REFUSED` + "`" + `, reads, ` + "`" + `/mcp` + "`" + ` and the project it has just created included: work in the project with the project's key. An agent has no use for one.

**How an owner key is made.** The API never gives an owner key to a caller that does not hold one, so a project's first is created on the server, by a command that writes to the database directly: ` + "`" + `hadron keys create --project <slug> --name owner --role owner` + "`" + `, run where ` + "`" + `DATABASE_URL` + "`" + ` is set (in a cluster, ` + "`" + `kubectl exec` + "`" + ` into the Hadron deployment). It prints the secret once, alone on standard output. After that an owner key creates further ones with ` + "`" + `POST /keys` + "`" + ` and ` + "`" + `"role": "owner"` + "`" + `.

**How the web UI uses one.** The web UI sends no key on its reads and ordinary writes. For an owner-only action it asks the owner for an owner key, checks it with the server, holds it in the memory of that browser tab, and sends it on the owner-only requests alone. It is never stored: a reload, closing the tab, leaving the page or 30 minutes without use forgets it.

**An agent never holds an owner key**, and neither does a coordinator. The gate is where the owner checks the coordinator's work, the cap is the owner's limit on it, and a reopen undoes a close: a coordinator that could do these would be approving itself. When an owner-only action is needed, ask with a decision record and wait. If you find an owner key in your environment, do not use it; tell the owner.

## Telemetry

` + "`" + `GET /lanes/{id}/telemetry` + "`" + ` answers for one lane, over its whole life. ` + "`" + `GET /telemetry?days=` + "`" + ` answers for the project over the last ` + "`" + `days` + "`" + ` (30 when left out, 365 at most). Both return the same object, and every group is always in it: one with nothing to count has zeros, empty lists and null quantiles. Everything is computed when it is read; nothing is stored.

` + "`" + `` + "`" + `` + "`" + `
curl -s -H "X-API-Key: $HADRON_API_KEY" $BASE/lanes/CAT-L1/telemetry
` + "`" + `` + "`" + `` + "`" + `

` + "`" + `` + "`" + `` + "`" + `json
{"scope": "lane",
 "lane": {"id": "…", "display_id": "CAT-L1", "name": "Auth hardening", "status": "active"},
 "window": {"from": "2026-12-27T11:00:00Z", "to": "2026-12-27T21:00:00Z", "bucket_seconds": 900},
 "progress": {"tickets": 5, "done": 2, "cancelled": 1, "merged": 3, "percent_done": 50,
   "by_status": [{"status": "done", "count": 2}, …],
   "burn_up": [{"at": "2026-12-27T11:00:00Z", "scope": 4, "merged": 0, "done": 0}, …]},
 "plan": {"planned": 4, "added": 1, "removed": 1, "plan_changes": 3, "plan_changes_mid_lane": 2, "added_tickets": ["CAT-9"]},
 "stages": [{"stage": "build", "count": 4, "p50_seconds": 5400, "p90_seconds": 9720}, … one for each of the six stages],
 "rework": {"fix_rounds": {"total": 3, "tickets": 2, "max_per_ticket": 2},
   "ci": {"runs": 5, "passed": 3, "failed": 2, "fail_rate": 0.4},
   "queue_drops": {"total": 1, "by_reason": [{"reason": "conflict", "count": 0}, {"reason": "flaky", "count": 1}, {"reason": "failure", "count": 0}]},
   "flaky_tests": {"total": 1, "distinct_tests": 1, "tests": [{"test": "TestLogin", "count": 1}]},
   "reviews": {"total": 3, "approved": 2, "changes_requested": 1, "rejected": 0, "fix_now": 3, "follow_up": 3, "dropped": 1}},
 "cost": {"total": {"label": "total", "dollars": 10.5, "measured_dollars": 3.5, "estimated_dollars": 7, "count": 5, "tokens": 5500, "measured_tokens": 1900, "estimated_tokens": 3600},
   "by_lane": […], "by_wave": […], "by_role": […], "by_model": […],
   "per_done_ticket": {"done_tickets": 2, "dollars": 5.25, "tokens": 2750}},
 "concurrency": {"cap": 2, "running": 1, "peak": 3, "cap_exceeded": 2, "series": [{"at": "2026-12-27T11:00:00Z", "running": 2}, …]},
 "health": {"stale_lanes": 0, "running_runs": 1, "overdue_runs": 1, "gates_awaiting_owner": 0, "open_decisions": 0,
   "lanes": [{"lane_id": "…", "display_id": "CAT-L1", "name": "Auth hardening", "status": "active", "agent_cap": 2, "stale": false,
              "last_heartbeat_at": "2026-12-27T20:59:40Z", "heartbeat_age_seconds": 20, "running_runs": 1, "overdue_runs": 1, "tickets": 5, "done": 2, "cancelled": 1}],
   "overdue": [{"id": "…", "role": "implementer", "model": "…", "lane_display_id": "CAT-L1", "ticket_display_id": "CAT-9",
                "started_at": "2026-12-27T13:00:00Z", "running_seconds": 28800, "overdue_after_seconds": 7200}]}}
` + "`" + `` + "`" + `` + "`" + `

**What is counted.** A ticket is in a lane when a wave of the lane that is not cancelled holds it; a deleted ticket is in none.

| Group | For a lane | For the project |
|---|---|---|
| progress, plan | The lane's tickets | The tickets of every lane (plan: of the lanes not closed before the window) |
| stages | The lane's tickets, whenever the interval ended | Every ticket of the project, in a lane or not: the intervals that ended within the window |
| rework | Every milestone event of the lane's tickets | The events of every ticket that occurred within the window |
| cost | The runs in the lane | The project's runs that started within the window |
| concurrency | The runs in the lane, against the lane's cap | Every run of the project, against the sum of the caps of its active lanes |
| health | The lane | Every lane that is planned, active or at its gate, and every lane closed within the window |

**The window and the series.** For a lane, ` + "`" + `window.from` + "`" + ` is when it started (when it was created, for a lane that has not started) and ` + "`" + `window.to` + "`" + ` when it closed (now, for one that has not). For the project they are ` + "`" + `days` + "`" + ` ago and now. ` + "`" + `progress.burn_up` + "`" + ` and ` + "`" + `concurrency.series` + "`" + ` have a point every ` + "`" + `window.bucket_seconds` + "`" + `. The bucket is the narrowest of 1, 5 and 15 minutes, 1, 3, 6 and 12 hours, 1 day and 7 days that keeps a series to 60 buckets, so a lane half an hour old is drawn minute by minute and one a few hours old in five-minute steps. The burn-up has one more point, at ` + "`" + `window.to` + "`" + `.

**progress.** ` + "`" + `tickets` + "`" + `, ` + "`" + `done` + "`" + ` and ` + "`" + `cancelled` + "`" + ` are counted by status. ` + "`" + `merged` + "`" + ` counts the tickets with a ` + "`" + `merged` + "`" + ` event, whatever their status: with ` + "`" + `merged_means_done` + "`" + ` off a merged ticket is not yet done. ` + "`" + `percent_done` + "`" + ` is done over the tickets that are not cancelled. Each burn-up point is the state at its instant: ` + "`" + `scope` + "`" + ` is the tickets that were in the lane by then (by when they were put in a wave) and not cancelled by then, ` + "`" + `merged` + "`" + ` those whose first ` + "`" + `merged` + "`" + ` event had occurred, ` + "`" + `done` + "`" + ` those closed as done. The line is drawn from the lane as it is now: a ticket taken out of the lane is not in its past.

**plan.** ` + "`" + `planned` + "`" + ` is the tickets that were in the lane when it started, or all of them while it has not; ` + "`" + `added` + "`" + ` those that joined afterwards, named in ` + "`" + `added_tickets` + "`" + ` (the first 50, in the order they joined). A ticket joined when it was put in its wave, or when the lane log first names it as added or moved in a ` + "`" + `plan_change` + "`" + ` entry if that is earlier, so moving a ticket between two waves of a lane is not an addition. ` + "`" + `removed` + "`" + ` is the tickets a ` + "`" + `plan_change` + "`" + ` took out after the start that are not in the lane now. ` + "`" + `plan_changes` + "`" + ` counts the lane's ` + "`" + `plan_change` + "`" + ` entries and ` + "`" + `plan_changes_mid_lane` + "`" + ` those after the start.

**stages.** Six entries, always, in this order. Each is the time from an instant to the first event of a kind at or after it, by ` + "`" + `occurred_at` + "`" + `. A ticket gives a stage one sample at most, and a sample is never negative. ` + "`" + `count` + "`" + ` is the tickets that gave one; ` + "`" + `p50_seconds` + "`" + ` and ` + "`" + `p90_seconds` + "`" + ` are the median and the 90th percentile, interpolated between the two nearest samples, and null when there is none.

| stage | From | To |
|---|---|---|
| build | The ticket's claim, or the start of its first implementer run if that is earlier | The first pr_opened at or after it |
| pr_to_ci_pass | The ticket's first pr_opened | The first ci with result pass at or after it |
| review | That CI pass | The first review with verdict approved at or after it |
| merge_queue | The ticket's first merge_queued | The first merged at or after it |
| merged_to_deployed | The ticket's first merged | The first deployed at or after it |
| lead_time | Where build starts | The first merged at or after it |

- **Missing.** A ticket without the start or the end of an interval gives that stage no sample, and still counts in the others. A lane that never reports ` + "`" + `review` + "`" + ` or ` + "`" + `merge_queued` + "`" + ` events has a count of 0 for review and merge_queue.
- **Repeated.** Only the first event counts: the first CI pass, the first approval, the first merge.
- **Two pull requests.** The intervals run from the first. The second pull request, its CI runs and its reviews add nothing to stages; they show in rework.
- **Out of order.** A CI pass reported before the pull request, a merge before the queueing, or a claim recorded after the pull request (the ticket was claimed again) leave no end at or after the start, so no sample.
- A pull request dropped from the merge queue and queued again stays in merge_queue from the first queueing to the merge.
- The claim is the ticket's latest: claiming a ticket again moves it. The first implementer run does not move, which is why it is preferred when it is earlier.

**rework.** Counted from milestone events, and from nothing else. ` + "`" + `fix_rounds` + "`" + `: ` + "`" + `fix_round` + "`" + ` events, the tickets that have one, and the most on one ticket. ` + "`" + `ci` + "`" + `: one ` + "`" + `ci` + "`" + ` event per CI run reported; ` + "`" + `fail_rate` + "`" + ` is failed over runs, null with no runs. ` + "`" + `queue_drops` + "`" + `: ` + "`" + `merge_dropped` + "`" + ` events, with every reason listed. ` + "`" + `flaky_tests` + "`" + `: ` + "`" + `flaky_test` + "`" + ` events, the number of different tests, and the ten reported most. ` + "`" + `reviews` + "`" + `: ` + "`" + `review` + "`" + ` events by verdict, and the sums of their ` + "`" + `fix_now` + "`" + `, ` + "`" + `follow_up` + "`" + ` and ` + "`" + `dropped` + "`" + ` counts; ` + "`" + `follow_up` + "`" + ` is the review follow-ups. A figure is 0 until the events behind it are reported.

**cost.** The cost of agent runs, running ones included with their figures so far. Each entry has dollars and tokens (in plus out) with their measured and estimated shares, and ` + "`" + `count` + "`" + `, the number of runs. ` + "`" + `by_lane` + "`" + `, ` + "`" + `by_wave` + "`" + `, ` + "`" + `by_role` + "`" + ` and ` + "`" + `by_model` + "`" + ` split the total, most dollars first; an entry with an empty label is the runs with no lane, no wave or no model. ` + "`" + `per_done_ticket` + "`" + ` divides the total by the lane's done tickets, or for the project by the tickets done within the window; its figures are null when none is done. Cost reported on a ticket with ` + "`" + `POST /tickets/{id}/cost` + "`" + ` belongs to no run, so it has no role, model, wave or time and is not here: ` + "`" + `GET /analytics` + "`" + ` has it.

**concurrency.** ` + "`" + `series` + "`" + ` gives, for each bucket, the most runs that were running at once during it, so a run shorter than a bucket still shows. ` + "`" + `peak` + "`" + ` is the most within the window and ` + "`" + `running` + "`" + ` how many run now. ` + "`" + `cap` + "`" + ` is the cap as it is now (its history is not kept). ` + "`" + `cap_exceeded` + "`" + ` counts the runs started with their lane already at its cap: the lane log's ` + "`" + `cap_exceeded` + "`" + ` entries.

### Stale lanes and overdue runs

Both are computed each time a lane or a run is read, from the project's settings (see "Project settings"). Nothing is stored, and nothing runs in the background.

- **A lane is stale** when it is ` + "`" + `active` + "`" + ` and its last heartbeat is more than ` + "`" + `lane_stale_minutes` + "`" + ` ago (30 unless set), or it has none. Every lane answer carries ` + "`" + `stale` + "`" + ` and, when the lane has a heartbeat, ` + "`" + `heartbeat_age_seconds` + "`" + `. Only an active lane can be stale: a planned lane has not started, a lane at its gate waits for the owner, and a closed or abandoned lane is over. Any write to the lane is a heartbeat; ` + "`" + `POST /lanes/{id}/heartbeat` + "`" + ` is for a wait in which nothing else is written.
- **A run is overdue** when it is ` + "`" + `running` + "`" + ` and has been for more than its role's ` + "`" + `run_overdue_minutes` + "`" + ` (implementer 120, reviewer 45, chore 30, other 60 unless set). Every run answer carries ` + "`" + `overdue` + "`" + ` and, while the run is running, ` + "`" + `overdue_after_seconds` + "`" + `: its role's threshold, to compare with ` + "`" + `duration_seconds` + "`" + `. A run that has ended is never overdue.
- ` + "`" + `GET /ignite` + "`" + ` flags both in the Lanes section, and ` + "`" + `GET /api/v1/activity` + "`" + ` lists both in ` + "`" + `attention` + "`" + ` (below).
- ` + "`" + `health` + "`" + ` in the telemetry counts both: ` + "`" + `stale_lanes` + "`" + `, ` + "`" + `overdue_runs` + "`" + `, each lane's ` + "`" + `stale` + "`" + `, ` + "`" + `running_runs` + "`" + ` and ` + "`" + `overdue_runs` + "`" + ` against its ` + "`" + `agent_cap` + "`" + `, and ` + "`" + `overdue` + "`" + `, the overdue runs themselves, longest running first. It also counts ` + "`" + `gates_awaiting_owner` + "`" + ` (submitted gates) and ` + "`" + `open_decisions` + "`" + `.

### The activity feed

` + "`" + `GET /api/v1/activity` + "`" + ` is what the web UI's Agent Activity page reads, across every project or the ones named in ` + "`" + `?projects=` + "`" + `. Beside ` + "`" + `events` + "`" + `, ` + "`" + `active_tickets` + "`" + ` and ` + "`" + `agents` + "`" + `, which are as they were, it has:

- ` + "`" + `timeline` + "`" + `: what happened, newest first, at most ` + "`" + `limit` + "`" + ` rows (50 unless set). Each row has an ` + "`" + `id` + "`" + `, a ` + "`" + `kind` + "`" + `, ` + "`" + `at` + "`" + `, a one-line ` + "`" + `summary` + "`" + `, a ` + "`" + `detail` + "`" + ` when there is more to say, and what it links to: the ticket (` + "`" + `ticket_id` + "`" + `, ` + "`" + `ticket_display_id` + "`" + `, ` + "`" + `ticket_title` + "`" + `, ` + "`" + `ticket_status` + "`" + `) or, with no ticket, the lane (` + "`" + `lane_display_id` + "`" + `, ` + "`" + `lane_name` + "`" + `, ` + "`" + `wave_display_id` + "`" + `), with ` + "`" + `project_slug` + "`" + `. The kinds:

| kind | What | event |
|---|---|---|
| log | An entry of a ticket's log. An entry that mirrors a milestone event is left out: the event is in the timeline itself | its event_type |
| milestone | A milestone event of a ticket, with ` + "`" + `run` + "`" + ` when it carried a run's id | the event's type |
| run_started | An agent run began. ` + "`" + `run` + "`" + ` has its id, role, model, label and status, and ` + "`" + `overdue` + "`" + ` while it is running past its role's threshold | running |
| run_ended | An agent run ended, with how long it ran and its outcome in ` + "`" + `detail` + "`" + ` | succeeded, failed or abandoned |
| lane | A lane-log entry worth a person's attention; the rest of a lane's log is read from the lane | gate_submitted, gate_approved, gate_rejected, gate_withdrawn, deploy_succeeded, deploy_failed, deploy_rolled_back, coordinator_changed or cap_exceeded |

- **Bursts.** Entries about one ticket (or, with no ticket, one run) that follow each other by no more than two minutes are one row: the newest entry is the row, and the others are in its ` + "`" + `earlier` + "`" + `, newest first, whatever other tickets did in between. A longer pause starts a new row. Lane rows are never folded. ` + "`" + `limit` + "`" + ` counts rows, and the server reads four times as many entries of each kind to fill them, so a very long burst is cut at its older end.
- ` + "`" + `attention` + "`" + ` on a row is true for what somebody should look at: a gate submitted or rejected, a deploy failed or rolled back, an agent cap exceeded, a run that failed or was abandoned, a run still running and overdue, and a milestone that is a failed CI run, a review asking for changes, a pull request dropped from the merge queue or a flaky test. Each entry in ` + "`" + `earlier` + "`" + ` has its own.
- ` + "`" + `attention` + "`" + ` on the feed is what is wrong now, however old: ` + "`" + `stale_lanes` + "`" + ` (each with its project, display id, name, coordinator, ` + "`" + `heartbeat_age_seconds` + "`" + ` when it has a heartbeat, and ` + "`" + `stale_after_seconds` + "`" + `) and ` + "`" + `overdue_runs` + "`" + ` (each with its id, role, model, label, lane, ticket, ` + "`" + `running_seconds` + "`" + `, ` + "`" + `overdue_after_seconds` + "`" + ` and ` + "`" + `overdue_by_seconds` + "`" + `), longest running first; the stale lanes are the longest silent first. Both lists are empty arrays when nothing is.

### Prometheus metrics

` + "`" + `GET /api/v1/metrics` + "`" + ` is for a Prometheus scraper, not for an agent. It is the one endpoint whose success is not JSON: it answers in the Prometheus text exposition format (` + "`" + `text/plain; version=0.0.4` + "`" + `), without the data envelope. Its errors are the usual JSON error.

` + "`" + `` + "`" + `` + "`" + `bash
curl -sS "$HADRON_API_URL/api/v1/metrics"
` + "`" + `` + "`" + `` + "`" + `

| Metric | Type | Labels | What it is |
|---|---|---|---|
| hadron_lanes | gauge | project, status | Lanes by status; all five statuses, also at 0 |
| hadron_lane_stale | gauge | project, lane | 1 when the lane is stale, else 0 |
| hadron_lane_agent_cap | gauge | project, lane | The lane's agent cap |
| hadron_agent_runs_running | gauge | project, lane, role | Runs running now. lane is empty for runs outside a lane |
| hadron_agent_runs_overdue | gauge | project, lane, role | Runs that are overdue |
| hadron_gates_awaiting_owner | gauge | project | Submitted gates |
| hadron_decisions_open | gauge | project | Decisions without an answer |
| hadron_agent_run_tokens_total | counter | project, role, model | Tokens of agent runs, in plus out, measured and estimated together |
| hadron_agent_run_dollars_total | counter | project, role, model | Dollars of agent runs |
| hadron_ticket_events_total | counter | project, type, result | Milestone events. result is a ci result, a review verdict or a merge_dropped reason, and empty for the other types |
| hadron_stage_seconds | summary | project, stage, quantile | Stage durations over the last 7 days: quantile 0.5 and 0.9, and ` + "`" + `hadron_stage_seconds_count` + "`" + ` |

- **What it exposes.** For every project of the instance: its slug, the display ids of its open lanes, counts, and token and dollar totals by role and model. It exposes no ticket id, title, description, agent name, key or log text. The one label whose value clients choose is ` + "`" + `model` + "`" + `: what was sent as a run's model.
- **Who may read it.** Anyone who can reach the server, like the other reads, unless the server runs with ` + "`" + `HADRON_METRICS_TOKEN` + "`" + `. With that set, a request must send ` + "`" + `Authorization: Bearer <token>` + "`" + `, and anything else is 401. A project API key is not a metrics token. A server that requires people to sign in refuses the endpoint until a token is set. Without a token configured, an Authorization header is refused as on every other endpoint.
- **Series are bounded by what is open.** A lane has series of its own (` + "`" + `hadron_lane_stale` + "`" + `, ` + "`" + `hadron_lane_agent_cap` + "`" + `, and the two run gauges for every role, also at 0) while it is planned, active or at its gate. A closed or abandoned lane has none and is counted in ` + "`" + `hadron_lanes` + "`" + `.
- **The two cost counters are sums over the runs on record**, running runs included with their figures so far. Correcting a run's figures or its model can lower a sum, which ` + "`" + `rate()` + "`" + ` and ` + "`" + `increase()` + "`" + ` read as a counter reset. ` + "`" + `hadron_ticket_events_total` + "`" + ` only rises.
- **hadron_stage_seconds** uses the stages and the definitions of "stages" above, over the intervals that ended in the last 7 days. ` + "`" + `_count` + "`" + ` is the number of tickets with a sample in that window, so it falls as well as rises, and there is no ` + "`" + `_sum` + "`" + `. A stage with no sample has no series.
- **Cost of a scrape.** One read of the database answers every scrape for 10 seconds, and scrapes that arrive during a read share it. Scrape every 15 seconds or slower. When the figures cannot be read within 5 seconds the answer is 503 ` + "`" + `METRICS_UNAVAILABLE` + "`" + `.
- **More than one replica.** Each replica answers for the whole instance, so a scraper that reads every pod gets the same figures once per pod: aggregate with ` + "`" + `max by (project, ...)` + "`" + `, not ` + "`" + `sum` + "`" + `.

## Errors and strict inputs

An error is ` + "`" + `{"error": {"code", "message"}}` + "`" + `. A request the server cannot accept is 400 ` + "`" + `BAD_REQUEST` + "`" + `, and the message starts with the field or parameter at fault and says what it expects:

- A body field of the wrong shape: ` + "`" + `acceptance_criteria[0]: expected {id, description, passed?}, got a string` + "`" + ` (a question mark marks a field that may be left out).
- A value outside an enum lists the valid ones: ` + "`" + `priority: "urgent" is not a valid priority; valid values are critical, high, medium, low` + "`" + `.
- A text longer than Hadron keeps names the limit: ` + "`" + `title: must be 500 characters or fewer, got 612` + "`" + `. Characters are counted, not bytes. The title of a ticket or a spec takes 500, a name 255 (an API key's 100), a repository or a URL 500, a branch 255 and a commit 64; ` + "`" + `maxLength` + "`" + ` in openapi.json has the limit of a field. MCP tools, bulk calls and ` + "`" + `POST /tickets` + "`" + ` refuse the same texts.
- A body field or query parameter the endpoint does not take is refused, not ignored, and the message lists the ones it takes: ` + "`" + `colour: unknown field; accepted fields are ...` + "`" + `. Names are case-sensitive.
- ` + "`" + `per_page` + "`" + ` is 1 to 200 and ` + "`" + `page` + "`" + ` starts at 1; a value outside a range is refused, not replaced by a default.
- A body that is empty, not JSON (the message gives the line and column) or more than one JSON value is refused. ` + "`" + `null` + "`" + ` for a field is the same as leaving it out, except ` + "`" + `spec_id` + "`" + ` in a PATCH.
- A body over 2 MiB, with more than 50,000 JSON values or nested more than 100 levels deep is refused with 413 ` + "`" + `REQUEST_TOO_LARGE` + "`" + `.

Fix what the message names and send the request again; nothing was written.

Every value of ` + "`" + `error.code` + "`" + `:

| Code | Status | Meaning |
|---|---|---|
| BAD_REQUEST | 400 | The body, a field or a parameter cannot be used, or the rules refuse the change. The message names it and says what is expected |
| BLOCKED | 400 | The ticket cannot start: it has unfinished blockers, named in the message |
| REQUEST_TOO_LARGE | 413 | The request body is larger than 2 MiB, holds more than 50,000 JSON values or is nested more than 100 levels deep. Nothing of it was used: send less in one request |
| UNAUTHORIZED | 401 | No valid key where one is needed, which is everywhere on a server that requires sign-in, or a credential in a header other than X-API-Key |
| KEY_EXPIRED | 401 | The key's expires_at has passed. The message says when |
| SESSION_ENDED | 401 | The web UI's session has ended. Never with an API key |
| KEY_SUSPENDED | 403 | The person this personal key belongs to has no access to the project now. Stop, and tell them |
| NOT_YOUR_KEY | 403 | Only its owner changes or rotates a personal key. Never with an API key |
| SIGN_IN_REQUIRED | 403 | Only somebody signed in to the web UI can do this. No API key can |
| DUPLICATE_MEMBER | 409 | The person or group has a role in the project already |
| DIRECTORY_UNAVAILABLE | 503 | Catalyst could not be asked about people and groups. Never with an API key |
| ROLE_REQUIRED | 403 | Somebody signed in to the web UI needs a higher role for this, or the API key may only read; the message names the role |
| CROSS_SITE_REQUEST | 403 | A change made with a web UI session came from another site. Never with an API key |
| SIGN_IN_UNAVAILABLE | 503 | Catalyst cannot be reached to check a web UI session, or whose personal key this is. Try again shortly |
| PROVISIONING_KEY_REFUSED | 403 | A provisioning key only creates projects and revokes the keys it made. Use the project's key |
| PROVISIONING_KEY_REQUIRED | 403 | Only a provisioning key revokes a key at that address. Others use DELETE /keys/{uuid} |
| FORBIDDEN | 403 | The key belongs to another project |
| OWNER_KEY_REQUIRED | 403 | The action takes an owner key of the project. See "Keys and who may do what" |
| NOT_FOUND | 404 | No such project, ticket, spec or other record; or, for /tickets/next, no ready ticket |
| CONFLICT | 409 | Another agent holds the ticket. The message names it |
| DELETED | 409 | The record, or one the request names, was deleted and cannot be changed or used |
| DUPLICATE_PROJECT_SLUG, DUPLICATE_PROJECT_CODE | 409 | Another project has this slug, or this code |
| PROJECT_CODE_IN_USE | 409 | The project's tickets already use its code, so it cannot change |
| DUPLICATE_SUB_PROJECT_SLUG | 409 | Another sub-project of the project has this slug |
| PROJECT_ARCHIVED | 409 | The project is archived and read-only, over MCP too. Stop working in it and tell its owner; a Hadron Admin can restore it |
| PROJECT_NOT_ARCHIVED | 409 | A signed-in Hadron Admin deletes a project only once it is archived. Never with an API key |
| DUPLICATE_KEY_NAME, KEY_LIMIT_REACHED, LAST_KEY | 409 | The project has a key of this name; there are as many keys as the limit allows; its only key cannot be revoked |
| RUN_ENDED | 409 | The agent run has already ended. A run ends once |
| WAVE_NOT_MERGED, DEPLOY_RUNNING, DEPLOY_NOT_RUNNING, DEPLOY_FINISHED | 409 | Deploys: see "What a refusal means, and the way out" |
| LANE_HAS_GATE, GATE_NOT_EDITABLE, GATE_SUBMITTED, GATE_NOT_SUBMITTED, SUBMISSION_CHANGED, ACCEPTANCE_INCOMPLETE, BENCHMARK_FLAGGED, BENCHMARK_RESULTS_MISSING | 409 | Gates: see the same table |
| DUPLICATE_DECISION_KEY, DECISION_ANSWERED, DECISION_SUPERSEDED | 409 | Decisions: see "Decisions" |
| ANSWER_OUT_OF_DATE | 409 | The answer about a benchmark names another number than the question is about now. Show the question again |
| DECISION_SETTLED | 409 | The answer about a benchmark was carried out, or its flag is closed. See "When one is worse or over target" |
| UNAVAILABLE | 503 | Your key, the project or the ticket could not be looked up because of a fault on the server. Your key is not refused: keep it, and try again shortly |
| INTERNAL_ERROR | 500 | The server failed. The cause is in its log with the request id, not in the message |
| COORDINATOR_REQUIRED | 403 | The note is not your own unreviewed suggestion, and the request did not say ` + "`" + `as_coordinator` + "`" + `. See "Coordinator's notes" |
| NOTES_OFF | 409 | The project does not use coordinator's notes |
| NOTE_CHANGED | 409 | Somebody changed the note since the version you sent. Read it and try again |
| NOTE_NOT_ACCEPTED, PIN_LIMIT_REACHED | 409 | Only an accepted note can be pinned, and at most 10 in a project |
| APPROVAL_REQUIRED | 403 | The change makes a benchmark looser, or voids a run that shows it worse or over target, and names nobody who approved it. See "Benchmarks" |
| DUPLICATE_BENCHMARK_KEY | 409 | The project has a benchmark with this key |
| METRICS_UNAVAILABLE | 503 | GET /api/v1/metrics could not read its figures in time. Scrape again |

## Status flow

` + "```" + `
backlog -> ready -> assigned -> in_progress -> in_review -> done
                                in_progress -> blocked -> in_progress | ready
                                in_review -> changes_requested -> in_progress | ready
` + "```" + `

Agents pick up ` + "`" + `ready` + "`" + ` tickets only; humans promote backlog -> ready and review in_review -> done. ` + "`" + `claim` + "`" + ` takes a ticket that is ready, assigned or changes_requested straight to in_progress; ` + "`" + `transition` + "`" + ` makes the moves drawn here, and also assigned -> ready. A move outside them is 400 and names the statuses allowed.

Any open ticket can be cancelled: ` + "`" + `POST /tickets/{id}/transition` + "`" + ` with ` + "`" + `{"status":"cancelled","reason":"why","agent_id":"you"}` + "`" + `. The reason is required.
` + "`" + `done` + "`" + ` and ` + "`" + `cancelled` + "`" + ` are closed and final; entering either sets ` + "`" + `closed_at` + "`" + ` and ` + "`" + `closed_by` + "`" + `. A cancelled blocker no longer blocks. A transition to ` + "`" + `done` + "`" + ` writes a ` + "`" + `completed` + "`" + ` entry to the ticket's log, as ` + "`" + `complete` + "`" + ` does: "Marked done by coord-1: the reason", with ` + "`" + `closed_by` + "`" + `, ` + "`" + `from_status` + "`" + ` and ` + "`" + `reason` + "`" + ` in its metadata.

The one way back is a reopen, and it takes an owner key: ` + "`" + `POST /tickets/{id}/reopen` + "`" + ` with ` + "`" + `{"reason":"why","agent_id":"who"}` + "`" + ` returns a ` + "`" + `done` + "`" + ` or ` + "`" + `cancelled` + "`" + ` ticket to ` + "`" + `ready` + "`" + `. The reason is required. An agent key, and a request with no key, get 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `; ` + "`" + `transition` + "`" + ` and ` + "`" + `PATCH` + "`" + ` do not reopen for any key. A reopen clears ` + "`" + `closed_at` + "`" + `, ` + "`" + `closed_by` + "`" + `, ` + "`" + `completed_at` + "`" + ` and the assignment, and writes a ` + "`" + `reopened` + "`" + ` log entry holding the reason and the values it cleared. The completion evidence, criteria results, cost, notes and attempt count stay as the record of the earlier attempt; the next ` + "`" + `complete` + "`" + ` replaces the evidence. The ticket is ordinary ready work again, and blocks again whatever waits on it. A deleted ticket cannot be reopened.

Deleting (` + "`" + `DELETE /tickets/{id}` + "`" + `, ` + "`" + `DELETE /specs/{id}` + "`" + `) hides a record from lists, search, next and ignite. It can still be read by id, where it carries ` + "`" + `deleted_at` + "`" + `; any change to it is 409 ` + "`" + `DELETED` + "`" + `. Its display id is never reused, and a deleted blocker no longer blocks. To drop work, cancel it rather than delete it. A deleted memory is kept too, and can be restored: see "Coordinator's notes".

## Rules

1. ` + "`" + `ignite` + "`" + ` first, every session — it replaces several list calls.
2. Search before creating; link or update near-duplicates instead of filing new ones.
3. Always send Idempotency-Key when creating tickets.
4. Completion is an auditable claim: summary required, include commit SHA and how you verified.
5. Report cost after completing. Reports add up: send each amount once, and send "estimated": false only for measured usage; anything else counts as an estimate. When a coordinator records your work as an agent run, the run carries the cost: do not report it a second time.
6. ` + "`" + `remember` + "`" + ` durable conventions and gotchas — future sessions start with them.
7. Coordinating a lane: record as you go (runs, milestone events, ` + "`" + `next` + "`" + `), so that a session with no memory can carry on from ` + "`" + `ignite` + "`" + `. Ask the owner with a decision instead of guessing.
`

func (h *AgentAPIHandler) Get(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, r, http.StatusOK, models.MarkdownDocument{Content: agentAPIMarkdown, Format: "markdown"})
		return
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(agentAPIMarkdown))
}
