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

Work Hadron tickets with plain HTTP. Same capabilities as the MCP server,
zero tool-schema overhead: fetch this document only when you need it.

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

- Success responses: ` + "`" + `{"data": <result>, "meta": {...}}` + "`" + `. List endpoints wrap further: ` + "`" + `{"data": {"items": [...], "pagination": {...}}}` + "`" + `.
- Errors: non-2xx with ` + "`" + `{"error": {"code": "...", "message": "..."}}` + "`" + ` — the message states what to fix (e.g. names the blockers preventing a claim).
- Auth: send the key as ` + "`" + `X-API-Key` + "`" + ` and nothing else. Every write (POST, PATCH, DELETE) without a valid key is 401. A credential in any other header, such as ` + "`" + `Authorization: Bearer` + "`" + `, is 401 too. Reads work without a key.
- Ticket IDs: display IDs (` + "`" + `CAT-7` + "`" + `) and UUIDs are interchangeable in every path below.
- Schemas: ` + "`" + `GET /api/v1/openapi.json` + "`" + ` is the OpenAPI 3.0 description of every endpoint, generated from the server's own router and structs: the exact request and response fields, the enum values, the status codes and who may call what. This reference is checked against it.
- Ticket JSON is large. Trim with jq to keep your context lean:
  ` + "`" + `| jq '.data | {display_id, title, status, priority, description, acceptance_criteria, spec_id}'` + "`" + `

## The work loop

` + "```" + `bash
# 1. Orient — start EVERY session here. Markdown briefing: project memories,
#    your in-progress work, ready queue, blocked work, recent completions.
curl -s -H "$AUTH" "$BASE/ignite?agent=my-agent" | jq -r .data.content

# 2. Next ready ticket, highest priority first. Blocked tickets are skipped.
#    404 = queue empty. Optional filters: ?type=bug&priority=high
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
  | jq '.data.items[] | {display_id, title, status, score}'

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

## Endpoint reference

Bodies shown are complete: every field the endpoint takes. A request without a field marked * is refused with 400. The server does not insist on the others, and a call that leaves out the one that carries its content (a log's message, a cost's figures) records nothing useful.

| Endpoint | Body / params | Notes |
|---|---|---|
| GET /ignite?agent= | — | Briefing markdown in data.content. With an active lane it has a Lanes section, and with an unanswered decision an Open decisions section (see "The briefing" below) |
| GET /api/v1/version (not under a project) | — | {version, commit} of the running server |
| GET /tickets/next | ?type= ?priority= | 404 when queue empty; skips blocked. Tickets of an active wave come first, in the wave's order, then priority, then age |
| GET /tickets | ?status= ?type= ?priority= ?label= ?assigned_to= ?spec_id= ?sub_project_id= ?q= ?created_after= ?created_before= ?closed_after= ?closed_before= ?updated_after= ?lane= ?wave= ?sort= ?order= ?page= ?per_page= | See "Listing tickets" below |
| GET /tickets/count | Every filter of GET /tickets | {count} |
| GET /tickets/summary | Every filter of GET /tickets | {total, by_status, by_label, by_lane, by_wave} for the tickets selected |
| GET /tickets/search | ?q=* ?limit= (max 50) | Items ranked by score 0-1 |
| PATCH /tickets/{id} | {title, description, ticket_type, priority, effort, labels, acceptance_criteria, spec_id, sub_project_id, target_branch, repository, reviewer, review_notes} | Only the fields sent change. spec_id (a spec UUID of this project) moves the ticket to that spec; null takes it out of its spec. sub_project_id works the same way: a sub-project UUID moves the ticket, null takes it out of its sub-project. Not status: use transition |
| POST /tickets | See "Creating a ticket" below + Idempotency-Key header | 201 created / 200 idempotent replay. One call sets up the whole ticket, or nothing |
| GET /tickets/{id} | — | Full detail incl. criteria, dependencies, links, evidence, references (see "Ticket references" below) and decisions: every decision that bears on the ticket (see "Decisions") |
| POST /tickets/{id}/claim | {agent_id, agent_provider} | ready/assigned/changes_requested -> in_progress. 409 CONFLICT naming the holder if another agent has it; 400 BLOCKED naming the blockers; 400 if not claimable |
| POST /tickets/{id}/transition | {status*, reason, agent_id} | See status flow below. reason is required to cancel; agent_id names who made the change. 400 BLOCKED naming the blockers when the move is to in_progress and a blocker is unfinished |
| POST /tickets/{id}/dependencies | {blocked_by, blocks} | Add dependencies. Lists of display IDs or UUIDs; at least one entry. Returns the ticket. See "Dependencies" below |
| DELETE /tickets/{id}/dependencies | {blocked_by, blocks} or ?blocked_by= ?blocks= | Remove dependencies. Returns the ticket |
| POST /tickets/{id}/notes | {notes} | Markdown; overwrites agent_notes |
| POST /tickets/{id}/log | {event_type, kind, message, metadata} | event_type: started, progress, thought, error, completed. kind: info (default), warning, decision, queue_drop, flake; any other kind is refused |
| GET /tickets/{id}/log | — | Newest first, paginated. ?kind=warning (or a comma-separated list) returns only those kinds. Each entry carries the references of its message |
| POST /tickets/{id}/events | {type*, data*, occurred_at, source, run_id} | Record a milestone event. 201 new / 200 already known. See "Milestone events" below |
| GET /tickets/{id}/events | ?type= ?page= ?per_page= | Oldest first, paginated |
| POST /tickets/{id}/criteria/{ac-id} | {passed, notes} | passed is boolean; left out, it counts as false |
| POST /tickets/{id}/complete | {summary*, branch, pr_url, commit_sha, verification} | in_progress -> in_review |
| POST /tickets/{id}/cost | {tokens_in, tokens_out, dollars, model, estimated} | Numbers, not strings, zero or more; one left out counts as zero. Each report ADDS to the ticket's total: send what was spent since your last report, and do not resend one that succeeded. estimated: false says the figures are measured usage; a report without it counts as an estimate (default true). Returns the new total in cost, split into measured and estimated |
| POST /tickets/{id}/reopen | {reason*, agent_id} | Owner key only. done/cancelled -> ready. 403 OWNER_KEY_REQUIRED for an agent key or no key |
| POST /tickets/{id}/links | {ticket_id*, link_type*} | link_type: duplicates, supersedes, related |
| DELETE /tickets/{id}/links/{type}/{target} | — | Remove a link |
| POST /tickets/bulk/transition | {tickets*, status*, reason, agent_id} | See "Bulk operations" below |
| POST /tickets/bulk/label | {tickets*, add, remove} | Adds and removes labels; the other labels stay |
| POST /tickets/bulk/link | {tickets*, ticket_id*, link_type*} | Links every listed ticket to ticket_id |
| POST /tickets/bulk/close | {tickets*, summary, branch, pr_url, commit_sha, verification, agent_id} | in_progress or in_review -> done, with evidence: every ticket needs pr_url and commit_sha, here or on its own entry, or that ticket is refused in its result |
| GET /specs/{uuid} | — | Goals, architecture, constraints, criteria |
| GET /specs | ?status= | List specs |
| POST /memories | {body*, author} | Max 4000 chars, one fact each |
| GET /memories | — | List project memories |
| POST /decisions | {key*, question*, options, ticket_id, spec_id, lane_id, supersedes, chosen, note, decided_by, decided_at, agent_id} | Ask the owner a question, or record a decision with its answer. Exactly one of ticket_id, spec_id, lane_id. See "Decisions" below |
| GET /decisions | ?q= ?status= ?key= ?ticket_id= ?spec_id= ?lane_id= ?page= ?per_page= | Newest first. q searches key, question, options, chosen and note. status: open, decided, superseded |
| GET /decisions/{id} | — | One decision by key or UUID, with history: the records it replaced |
| POST /decisions/{id}/answer | {chosen*, decided_by*, note, decided_at, supersede, agent_id} | Record the answer. 409 DECISION_ANSWERED if it has one, unless supersede is true |
| POST /lanes | {name*, goal, spec_id, agent_cap, coordinator} | A lane: a planned stretch of work made of waves. Starts planned; display id CODE-Ln. agent_cap is 2 when left out |
| GET /lanes | ?status= ?page= ?per_page= | Lanes in number order, without their waves. status: planned, active, at_gate, closed, abandoned (comma-separated) |
| GET /lanes/{id} | — | The lane with its waves, each with its tickets in rank order, and its current next |
| PATCH /lanes/{id} | {name, goal, spec_id, agent_cap, coordinator} | Only the fields sent change. spec_id null takes the lane out of its spec |
| POST /lanes/{id}/transition | {status*, reason, agent_id} | planned -> active -> at_gate -> closed, or abandoned. 400 naming the allowed statuses otherwise. Closing or abandoning needs every wave closed or cancelled |
| POST /lanes/{id}/next | {next*, agent_id} | What the coordinator will do next. The earlier values stay in the lane log as entries of kind next |
| POST /lanes/{id}/heartbeat | — | No body. Says the coordinator is alive; every other write on the lane or its waves does too |
| POST /lanes/{id}/log | {kind, message*, reason, wave, decision_id, metadata, agent_id} | kind: note (default), plan_change (needs reason) or decision (needs decision_id, a decision's key or UUID) |
| GET /lanes/{id}/log | ?kind= ?page= ?per_page= | Newest first. kind: note, plan_change, next, status, decision, cap_exceeded (comma-separated) |
| POST /lanes/{id}/waves | {name} | Adds a planned, empty wave at the end of the lane; display id CODE-Ln-Wm. Send {} for no name |
| PATCH /waves/{id} | {name} | Rename a wave |
| POST /waves/{id}/transition | {status*, reason, agent_id} | planned -> active -> merged -> deployed -> closed, or cancelled from planned or active. 400 naming the allowed statuses otherwise |
| PUT /waves/{id}/tickets | {tickets*, reason*, agent_id} | The whole wave in rank order, by display id or UUID. A ticket in another open wave moves here. Writes a plan_change entry with what was added, removed and moved |

## Everything else

Outside the work loop, in the same notation. A path that starts with /api/v1 is not under a project. Nested objects (a project's settings, a spec's criteria) and every response are spelled out in ` + "`" + `GET /api/v1/openapi.json` + "`" + `.

| Endpoint | Body / params | Notes |
|---|---|---|
| GET /api/v1/openapi.json | — | The OpenAPI 3.0 document, as plain JSON (no data envelope) |
| GET /api/v1/agent-api | ?format= | This document. format=json returns it in the envelope as data.content |
| GET /api/v1/onboarding | ?format= | The getting-started guide |
| GET /api/v1/activity | ?limit= ?projects= | Recent events, tickets and active agents across projects |
| GET /api/v1/projects | ?page= ?per_page= | List projects |
| POST /api/v1/projects | {name*, slug*, code*, description, repository, default_branch, settings} | Returns the first key in api_key, once. 409 if the slug or code is taken |
| GET /api/v1/projects/{slug} | — | One project |
| PATCH /api/v1/projects/{slug} | {name, code, description, repository, default_branch, settings} | The code cannot change once tickets use it (409) |
| DELETE /api/v1/projects/{slug} | — | Deletes the project and everything in it |
| GET /keys | — | Keys by prefix; secrets are never returned |
| POST /keys | {name*, role, agent_id, expires_at} | role: agent (default) or owner, which takes an owner key. The secret is in api_key, once |
| POST /keys/{uuid}/rotate | — | New secret in api_key, once |
| DELETE /keys/{uuid} | — | Revoke. A project keeps at least one key |
| POST /sub-projects | {name, slug, description, path} | Create a sub-project |
| GET /sub-projects | ?page= ?per_page= | List sub-projects |
| GET /sub-projects/{slug} | — | One sub-project |
| PATCH /sub-projects/{slug} | {name, description, path} | Only the fields sent change |
| DELETE /sub-projects/{slug} | — | Delete a sub-project |
| POST /specs | {title*, description*, author*, sub_project_id, goals, architecture, constraints, acceptance_criteria, reviewers} | Created as draft |
| PATCH /specs/{uuid} | {title, description, goals, architecture, constraints, acceptance_criteria, reviewers} | Only the fields sent change |
| POST /specs/{uuid}/transition | {status*, approved_by} | draft -> review -> approved -> in_progress -> complete; approved needs approved_by |
| GET /specs/{uuid}/tickets | — | The spec's tickets, as a plain array in data |
| DELETE /specs/{uuid} | ?agent_id= | See "Status flow" for what deleting does |
| DELETE /tickets/{id} | ?agent_id= | See "Status flow" for what deleting does |
| DELETE /memories/{uuid} | — | Delete a memory |
| GET /analytics | ?days= | Counts, velocity, cost and agent figures |
| GET /analytics/export | — | Every ticket as CSV; read it by column name |
| GET /api/v1/suggestions | ?status= ?page= ?per_page= | status: open, accepted, dismissed |
| POST /api/v1/suggestions | {project_slug*, body*, author} | File a suggestion against a project |
| PATCH /api/v1/suggestions | ?id= {status*} | Set a suggestion's status |
| POST /runs | {role, model, label, lane, wave, ticket, resumed_from, parent_run_id, worktree, branch, estimated} | Record the launch of a sub-agent; 201 with the run, status running. role: implementer (default), reviewer, chore, other. lane, wave, ticket: a display id (HDN-L3, HDN-L3-W2, HDN-12) or a UUID of this project; a wave without a lane puts the run in the wave's lane. resumed_from, parent_run_id: UUIDs of runs of this project. estimated: false says the run's figures will be measured usage; left out, they count as an estimate (default true). A heartbeat of the lane. At the lane's agent cap the run still starts, with a warning in the answer |
| PATCH /runs/{uuid} | {model, label, worktree, branch, tokens_in, tokens_out, dollars, estimated} | Only the fields sent change. tokens_in, tokens_out, dollars: numbers, zero or more, the run's totals so far; they REPLACE what the run held. Works on an ended run too, and its ticket's cost follows |
| POST /runs/{uuid}/end | {status*, outcome, model, tokens_in, tokens_out, dollars, estimated} | status: succeeded, failed or abandoned. Sets ended_at and the final figures; one left out stays as it was. Ending twice is 409 RUN_ENDED. With a ticket, the ticket's cost is recomputed: cost.runs is the sum of its ended runs (by model in cost.runs.by_model), cost.reported is what POST /tickets/{id}/cost added, and the totals and the measured/estimated split are the sum of both |
| GET /runs | ?status= ?lane= ?wave= ?ticket= ?page= ?per_page= | Newest first. status: running, succeeded, failed, abandoned. Each run has duration_seconds: so far for a running run, start to end for an ended one. Every run answer, here and from the three calls above, also names its lane, wave and ticket by display id: lane_display_id, wave_display_id, ticket_display_id, beside the UUIDs |

## Decisions

A decision is a question for the owner and, once it is answered, the answer. It is a record, not a log line, so a brief or a review can find it. A decision with no answer is an open question.

` + "```" + `bash
# Ask. The decision is about one ticket, spec or lane.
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

- **Target.** Exactly one of ` + "`" + `ticket_id` + "`" + ` (display ID or UUID), ` + "`" + `spec_id` + "`" + ` (UUID) and ` + "`" + `lane_id` + "`" + ` (display ID or UUID). None or more than one: 400. A deleted ticket or spec: 409 ` + "`" + `DELETED` + "`" + `.
- **Key.** Letters, digits, dots, hyphens and underscores, up to 64 characters. One current decision per key in a project, whatever its case: a taken key is 409 ` + "`" + `DUPLICATE_DECISION_KEY` + "`" + `. ` + "`" + `{id}` + "`" + ` in a path is the key or the UUID; a key names the current record.
- **Who.** Any key may ask and answer, and so may the web UI. ` + "`" + `asked_by` + "`" + ` is who created the record and ` + "`" + `recorded_by` + "`" + ` who entered the answer: ` + "`" + `agent_id` + "`" + ` when sent, otherwise the key's agent label or name, and ` + "`" + `web_ui` + "`" + ` for the web UI. ` + "`" + `decided_by` + "`" + ` is who made the decision and is always required with an answer; it is never guessed.
- **Asking with the answer.** ` + "`" + `POST /decisions` + "`" + ` with ` + "`" + `chosen` + "`" + ` and ` + "`" + `decided_by` + "`" + ` records a decision that is already made. ` + "`" + `note` + "`" + `, ` + "`" + `decided_by` + "`" + ` and ` + "`" + `decided_at` + "`" + ` without ` + "`" + `chosen` + "`" + ` are refused. ` + "`" + `decided_at` + "`" + ` is now when left out. ` + "`" + `chosen` + "`" + ` is free text and need not be one of ` + "`" + `options` + "`" + `.
- **Status.** ` + "`" + `open` + "`" + `, ` + "`" + `decided` + "`" + ` or ` + "`" + `superseded` + "`" + `, read off the record. ` + "`" + `GET /decisions` + "`" + ` lists open and decided; ` + "`" + `?status=superseded` + "`" + ` lists history.
- **Nothing is edited or deleted.** An open decision is answered once. Answering one that has an answer is 409 ` + "`" + `DECISION_ANSWERED` + "`" + `, with the answer in the message, so two agents cannot overwrite one another unnoticed; ` + "`" + `"supersede": true` + "`" + ` writes the new answer as a new record (201) and keeps the old one. To reword a question or move it to another target, ` + "`" + `POST /decisions` + "`" + ` with ` + "`" + `supersedes` + "`" + ` naming the old record. A superseded record cannot be answered or superseded again: 409 ` + "`" + `DECISION_SUPERSEDED` + "`" + `. There is no delete.
- **On a ticket.** Asking, answering or superseding a decision about a ticket writes an entry of kind ` + "`" + `decision` + "`" + ` to that ticket's log, with ` + "`" + `decision_id` + "`" + ` in its metadata.

- **In a ticket's brief.** ` + "`" + `GET /tickets/{id}` + "`" + ` carries ` + "`" + `decisions` + "`" + `: every current decision, open and decided, about the ticket, about its spec, or about a lane that has the ticket in a wave that was not cancelled, oldest first. Each is the whole record plus ` + "`" + `about` + "`" + `: ` + "`" + `ticket` + "`" + `, ` + "`" + `spec` + "`" + ` or ` + "`" + `lane` + "`" + `. Read the ticket before starting it and you have every decision that bears on it; nobody has to paste them. The lists of tickets do not carry them.
- **In the briefing.** ` + "`" + `ignite` + "`" + ` lists the open decisions of the project.

## The briefing

` + "`" + `GET /ignite` + "`" + ` is Markdown for an agent that knows nothing else about the project. Sections with nothing in them are left out. In order: project notes; Lanes; Open decisions; In progress; Ready now; Blocked; Recently closed; In review; Active specs; Workflow reminders.

**Lanes** is there when the project has an active lane, and a coordinator can resume a lane from it. For each active lane, in number order:

- its display id, name, status, coordinator, and the minutes since its last heartbeat;
- ` + "`" + `Goal:` + "`" + ` what the lane is for;
- ` + "`" + `Waves:` + "`" + ` every wave with its status, the current one marked. The current wave is the active one (each, if several are); failing that the first that is merged or deployed and still to be closed; failing that the first planned;
- ` + "`" + `Current wave` + "`" + `: its tickets in rank order, each with its status, its stage when it has one (` + "`" + `[in_progress, in_ci]` + "`" + `), and its latest milestone event and how many minutes ago it was (` + "`" + `merged #41, 12 min ago` + "`" + `), or ` + "`" + `no milestone yet` + "`" + `. A ` + "`" + `flaky_test` + "`" + ` event is not a milestone. At most 12 are shown;
- ` + "`" + `Running:` + "`" + ` the lane's runs that have not ended, with the agent cap, and for each its role, model, ticket and minutes running. At most 10 are shown;
- ` + "`" + `Next:` + "`" + ` the lane's ` + "`" + `next` + "`" + ` and when it was said;
- ` + "`" + `Waiting on open decisions:` + "`" + ` the keys of the unanswered decisions about the lane.

A lane that is planned, at its gate, closed or abandoned is not listed, and a project with no active lane gets the briefing it would get without lanes.

**Open decisions** lists up to 10 unanswered decisions, oldest first: the key, what it is about (a ticket, a lane or a spec), the question, the options, who asked and how long it has waited. An open question is not decided: do not act on a guess.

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

- **Request.** ` + "`" + `blocked_by` + "`" + ` and ` + "`" + `blocks` + "`" + ` are lists of display IDs or UUIDs; send either or both. A request is one transaction: every dependency in it is added (or removed), or none is. Both calls answer with the ticket.
- **On the ticket.** ` + "`" + `blocked_by` + "`" + ` and ` + "`" + `blocks` + "`" + ` are lists of UUIDs, as before. ` + "`" + `dependencies` + "`" + ` describes the same tickets: ` + "`" + `{direction: "blocked_by" | "blocks", ticket_id, display_id, title, status, blocking, deleted}` + "`" + `. ` + "`" + `blocking` + "`" + ` is true while that dependency holds the blocked ticket up. A list (` + "`" + `GET /tickets` + "`" + `) does not carry dependencies; read the ticket.
- **What blocks.** A blocker holds a ticket up until it is ` + "`" + `done` + "`" + ` or ` + "`" + `cancelled` + "`" + `. A deleted blocker does not block. The dependency stays on both tickets afterwards, with ` + "`" + `blocking: false` + "`" + `.
- **What a blocked ticket cannot do.** It cannot be started: ` + "`" + `next` + "`" + ` skips it, and ` + "`" + `claim` + "`" + ` and a transition to ` + "`" + `in_progress` + "`" + ` answer 400 ` + "`" + `BLOCKED` + "`" + ` with a message naming the unfinished blockers and their statuses. It can still move between ` + "`" + `backlog` + "`" + `, ` + "`" + `ready` + "`" + ` and ` + "`" + `assigned` + "`" + `, and be cancelled. A ticket already in progress when it gains a blocker carries on.
- **Refused.** A ticket depending on itself, and a dependency that would close a cycle (A waits on B, B waits on A, directly or through other tickets): 400. A ticket named in the request that is unknown or in another project: 400 as well. Each of these messages starts with the field and its index, as in ` + "`" + `blocked_by[1]: no ticket CAT-999` + "`" + `. A deleted ticket at either end: 409 ` + "`" + `DELETED` + "`" + `. The ticket in the path that does not exist: 404. The same rules apply to ` + "`" + `blocks` + "`" + ` and ` + "`" + `blocked_by` + "`" + ` on ` + "`" + `POST /tickets` + "`" + `.
- **Repeats are safe.** Adding a dependency that exists, or removing one that does not, answers 200 and changes nothing.
- **Removing.** The other end may be deleted, so a stale dependency can always be taken off. Each change is written to the log of both tickets.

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
| spec_id, sub_project_id | The UUID of a spec or sub-project of this project |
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
| assigned_to, spec_id, sub_project_id | The exact value |
| q | Free text, matched the way ` + "`" + `/tickets/search` + "`" + ` matches it: a similar title or description, or the start of a display id. The list is not ranked by score; use ` + "`" + `/tickets/search` + "`" + ` for that |
| created_after, closed_after, updated_after | At or after the time (inclusive) |
| created_before, closed_before | Before the time (exclusive) |
| lane, wave | Tickets held by any wave of the lane, or by the wave, whatever its status: a display id (` + "`" + `CAT-L1` + "`" + `, ` + "`" + `CAT-L1-W2` + "`" + `) or a UUID. One the project does not have matches nothing |

A time is an RFC 3339 timestamp (` + "`" + `2026-01-31T09:00:00Z` + "`" + `) or a date (` + "`" + `2026-01-31` + "`" + `, meaning midnight UTC). ` + "`" + `closed_at` + "`" + ` is set when a ticket becomes done or cancelled, so an open ticket never matches a closed filter. Closed today is one call: ` + "`" + `GET /tickets?closed_after=2026-01-31` + "`" + ` with today's date. One whole day is ` + "`" + `closed_after=2026-01-31&closed_before=2026-02-01` + "`" + `.

` + "`" + `sort` + "`" + ` is created_at (default), updated_at, closed_at, started_at, completed_at, priority, status, ticket_type, display_id or title. ` + "`" + `order` + "`" + ` is desc (default) or asc. Tickets without the sorted timestamp come last.

A value a filter cannot use is 400, with a message naming the parameter and what it expects.

` + "`" + `GET /tickets/count` + "`" + ` takes the same filters and returns ` + "`" + `{"count": n}` + "`" + `: how many were closed today is ` + "`" + `GET /tickets/count?closed_after=2026-01-31` + "`" + `. ` + "`" + `GET /tickets/summary` + "`" + ` returns, in one call, ` + "`" + `total` + "`" + `, ` + "`" + `by_status` + "`" + ` (every status, zero included) and ` + "`" + `by_label` + "`" + ` (each label in use; a ticket with two labels counts under both). It takes the same filters too, so ` + "`" + `/tickets/summary?label=p1` + "`" + ` summarises one label's tickets. ` + "`" + `by_lane` + "`" + ` and ` + "`" + `by_wave` + "`" + ` count the same tickets by the lanes and waves that hold them, keyed by display id: open by wave is ` + "`" + `GET /tickets/summary?status=ready,in_progress,in_review` + "`" + `. A ticket in no wave is in neither, and both are empty for a project without lanes. Both leave deleted tickets out.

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

` + "`" + `ref` + "`" + ` is the ticket as you sent it. ` + "`" + `error` + "`" + ` holds the code and message the single-ticket endpoint gives: ` + "`" + `NOT_FOUND` + "`" + ` for a ticket this project does not have, ` + "`" + `DELETED` + "`" + ` for a deleted one, ` + "`" + `BAD_REQUEST` + "`" + ` for anything the rules refuse. A ticket listed twice (by display id, UUID or both) is handled once and has one result. A request that is wrong as a whole is 400 and changes nothing: no tickets, more than 100, an unknown field, or a value no ticket could accept.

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

## Milestone events

A milestone event records a pipeline stage a ticket passed through. It never changes the ticket's status.

` + "```bash" + `
curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
  "$BASE/tickets/CAT-7/events" -d '{"type": "pr_opened", "data": {"pr_number": 41, "pr_url": "https://example.com/pulls/41", "branch": "cat-7-auth"}}'
` + "```" + `

data holds the fields of the event's type and no others. A field marked * is required; a wrong or unknown one is 400 naming it, as in ` + "`data.pr_number: expected an integer, got a string`" + `.

| type | data | Notes |
|---|---|---|
| pr_opened | pr_number*, pr_url*, branch | pr_number is a whole number from 1 |
| ci | result*, minutes, attempt | result: pass or fail. attempt counts the ticket's CI runs from 1 |
| review | verdict*, run_id, fix_now, follow_up, dropped | verdict: approved, changes_requested or rejected. run_id is the reviewer's agent run. The three counts are whole numbers, 0 when left out |
| fix_round | round*, reason | round counts from 1 |
| merge_queued | pr_number* | |
| merge_dropped | reason* | reason: conflict, flaky or failure |
| merged | pr_number*, commit_sha* | |
| flaky_test | test*, ticket | ticket is the follow-up ticket: a display id or UUID of this project |
| deployed | deploy_id* | |

- occurred_at is when it happened: now when left out, an earlier RFC 3339 time when you report late, never a time in the future (400; a clock up to a minute ahead of the server is let through).
- source is coordinator (default) or github_sync. run_id is the agent run the event belongs to and must be a run of this project (400 otherwise).
- The event takes lane_id and wave_id from the wave the ticket is in, and counts as a heartbeat for that lane.
- Each event is also written to the ticket's log as an entry with event_type milestone (kind queue_drop for merge_dropped, flake for flaky_test, otherwise info), so it shows in GET /tickets/{id}/log and in the activity feed. The entry's metadata.event is the event.
- Reporting an event the ticket already has stores nothing and answers 200 with the event stored first, so a coordinator and a GitHub sync can both report. The same event is: pr_opened or merged for the same pr_number; ci for the same attempt; merge_queued for the same pr_number with no merge_dropped in between (queueing again after a drop is a new event); merge_dropped with no merge_queued in between. Anything else is always stored.

### Stage

A ticket's ` + "`" + `stage` + "`" + ` says where it stands in the pipeline. Nobody sets it: Hadron derives it each time the ticket is read, so a create or a PATCH that sends ` + "`" + `stage` + "`" + ` is refused as an unknown field. Report milestone events and the stage follows. It is on the ticket wherever a ticket is returned, and GET /tickets, /tickets/count and /tickets/summary filter by it (` + "`" + `stage=in_review,in_merge_queue` + "`" + `).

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
- The stage is separate from the status: events never change the status, and a done ticket whose pull request was merged has stage merged until a deployed event arrives.

## Errors and strict inputs

An error is ` + "`" + `{"error": {"code", "message"}}` + "`" + `. A request the server cannot accept is 400 ` + "`" + `BAD_REQUEST` + "`" + `, and the message starts with the field or parameter at fault and says what it expects:

- A body field of the wrong shape: ` + "`" + `acceptance_criteria[0]: expected {id, description, passed?}, got a string` + "`" + ` (a question mark marks a field that may be left out).
- A value outside an enum lists the valid ones: ` + "`" + `priority: "urgent" is not a valid priority; valid values are critical, high, medium, low` + "`" + `.
- A body field or query parameter the endpoint does not take is refused, not ignored, and the message lists the ones it takes: ` + "`" + `colour: unknown field; accepted fields are ...` + "`" + `. Names are case-sensitive.
- ` + "`" + `per_page` + "`" + ` is 1 to 200 and ` + "`" + `page` + "`" + ` starts at 1; a value outside a range is refused, not replaced by a default.
- A body that is empty, not JSON (the message gives the line and column) or more than one JSON value is refused. ` + "`" + `null` + "`" + ` for a field is the same as leaving it out, except ` + "`" + `spec_id` + "`" + ` in a PATCH.

Fix what the message names and send the request again; nothing was written.

## Status flow

` + "```" + `
backlog -> ready -> assigned -> in_progress -> in_review -> done
                                in_progress -> blocked -> in_progress | ready
                                in_review -> changes_requested -> in_progress | ready
` + "```" + `

Agents pick up ` + "`" + `ready` + "`" + ` tickets only; humans promote backlog -> ready and review in_review -> done.

Any open ticket can be cancelled: ` + "`" + `POST /tickets/{id}/transition` + "`" + ` with ` + "`" + `{"status":"cancelled","reason":"why","agent_id":"you"}` + "`" + `. The reason is required.
` + "`" + `done` + "`" + ` and ` + "`" + `cancelled` + "`" + ` are closed and final; entering either sets ` + "`" + `closed_at` + "`" + ` and ` + "`" + `closed_by` + "`" + `. A cancelled blocker no longer blocks.

The one way back is a reopen, and it takes an owner key: ` + "`" + `POST /tickets/{id}/reopen` + "`" + ` with ` + "`" + `{"reason":"why","agent_id":"who"}` + "`" + ` returns a ` + "`" + `done` + "`" + ` or ` + "`" + `cancelled` + "`" + ` ticket to ` + "`" + `ready` + "`" + `. The reason is required. An agent key, and a request with no key, get 403 ` + "`" + `OWNER_KEY_REQUIRED` + "`" + `; ` + "`" + `transition` + "`" + ` and ` + "`" + `PATCH` + "`" + ` do not reopen for any key. A reopen clears ` + "`" + `closed_at` + "`" + `, ` + "`" + `closed_by` + "`" + `, ` + "`" + `completed_at` + "`" + ` and the assignment, and writes a ` + "`" + `reopened` + "`" + ` log entry holding the reason and the values it cleared. The completion evidence, criteria results, cost, notes and attempt count stay as the record of the earlier attempt; the next ` + "`" + `complete` + "`" + ` replaces the evidence. The ticket is ordinary ready work again, and blocks again whatever waits on it. A deleted ticket cannot be reopened.

Deleting (` + "`" + `DELETE /tickets/{id}` + "`" + `, ` + "`" + `DELETE /specs/{uuid}` + "`" + `) hides a record from lists, search, next and ignite. It can still be read by id, where it carries ` + "`" + `deleted_at` + "`" + `; any change to it is 409 ` + "`" + `DELETED` + "`" + `. Its display id is never reused, and a deleted blocker no longer blocks. To drop work, cancel it rather than delete it.

## Rules

1. ` + "`" + `ignite` + "`" + ` first, every session — it replaces several list calls.
2. Search before creating; link or update near-duplicates instead of filing new ones.
3. Always send Idempotency-Key when creating tickets.
4. Completion is an auditable claim: summary required, include commit SHA and how you verified.
5. Report cost after completing. Reports add up: send each amount once, and send "estimated": false only for measured usage; anything else counts as an estimate.
6. ` + "`" + `remember` + "`" + ` durable conventions and gotchas — future sessions start with them.
`

func (h *AgentAPIHandler) Get(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, r, http.StatusOK, models.MarkdownDocument{Content: agentAPIMarkdown, Format: "markdown"})
		return
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(agentAPIMarkdown))
}
