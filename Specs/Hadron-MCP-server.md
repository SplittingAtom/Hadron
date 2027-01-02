# Hadron MCP server

The requirement for Hadron's MCP server (HDN-110): the use cases, the tools, the measured token
cost of the old server with a target for the new one, and how the server runs. Approved by the
project's owner on 2026-12-28. Sources: Hadron v0.2.0 and MCP specification revision 2026-07-28.

## Why

The old server (`hadron mcp-server`, 16 tools) is a stdio process that wraps REST endpoints one to
one and returns their JSON pretty-printed. It was written against MCP revision 2024-11-05, before
Hadron v0.2. Three things are wrong with it:

- **It covers a fraction of Hadron.** v0.2 added lanes, waves, agent runs, milestone events and
  the stage they give a ticket, deploy records, gates, decisions and dependencies. The REST API
  has about 90 project routes; the 16 tools reach 16 of them, and none of the new ones. A
  coordinating agent cannot use it at all.
- **It costs too many tokens**, mostly in what it returns.
- **It needs the `hadron` binary and a key on the agent's own machine**, which an agent in a
  container or behind an agent platform does not have.

## What was measured

Measured on 2026-12-28 against a private instance with the v0.2.0 binary. Token counts use the
`o200k_base` tokenizer, so they are approximate for any one model; ratios are what matter.

| What | Tokens |
|---|---|
| Tool definitions, all 16 tools | 2,801 |
| Tool definitions, `worker` profile (12 tools) | 1,688 |
| Tool definitions, `planner` profile (9 tools) | 1,705 |
| `hadron_ignite` | about 2,500 |
| `hadron_next_ticket` | 733 |
| `hadron_get_ticket` | 670 to 1,860 |
| `hadron_get_spec`, a large spec | 12,000 to 13,000 |
| `hadron_list_tickets` with no filter (first page, 50 rows) | 29,500 to 61,300 |
| `hadron_list_tickets status=ready` | 2,431 |
| `hadron_search_tickets` | 330 to 380 |

Lanes have no tools in the old server, so a coordinator reads them over REST. One closed lane with
two waves and five tickets, as raw JSON:

| What | Tokens |
|---|---|
| The lane with its waves and tickets | 1,586 |
| The lane's log, 21 entries | 3,355 |
| The lane's runs, 5 | 1,688 |
| The lane's telemetry | 2,028 |
| The project's decisions, 12 | 3,678 |

Resuming that lane from its record is about 6,600 tokens, and the agent API reference's walkthrough
of one lane with two tickets is about 40 REST calls.

What the numbers say:

- **Responses cost far more than definitions.** One unfiltered list call costs ten to twenty times
  the whole tool list. A list row is about 1,000 tokens because it carries every field, including
  the description; the same 50 rows as one line each are about 1,340 tokens.
- **A ticket is returned whole four times in one work loop** (next, get, claim, complete), each time
  with three UUIDs, timestamps and the idempotency key, which the agent does not use.
- **The briefing is mostly remembered notes**, and that section grows without limit.
- **A spec is returned in full** every time.

**Old work loop, one ticket:** definitions 2,801, then ignite, next, get, claim, three log entries
and complete come to about 5,800 tokens of responses, so about 8,600 in total. The claim and
complete responses return the same ticket JSON as get, and are counted at that size.

## Target

| Measure | Old | Target | Measured |
|---|---|---|---|
| Tool definitions for a read-only key, 3 tools | not possible | 350 or less | 325 |
| Tool definitions for a worker key | 1,688 (2,801 by default) | 1,000 or less | 996 |
| Tool definitions for a coordinator key, every tool | not possible; 2,801 for 16 tools | 2,200 or less for 15 tools | 2,198 |
| Work loop responses, one ticket (brief, take, three reports, complete) | about 5,800 | 1,500 or less | 937 |
| Work loop in total | about 8,600 | 2,500 or less | 1,933 |
| Resuming a lane (its state, what is next, open runs, open decisions) | about 6,600 over REST | 800 or less | 568 |
| Calls to run one lane of two tickets | about 40 | 25 or less | 18 |
| The brief's line about benchmarks, when results are due or one is flagged | none | 40 or less | 24 |
| Any single response | up to 61,300 | 2,000 or less by default, with a way to ask for more | 1,607, one page of a long spec section |

The measured figures are from `test/mcp/measure.sh` on the project it seeds, with the `o200k_base`
tokenizer, on 2026-12-28; the definitions, and the brief's line about benchmarks, on
2027-01-02. CI measures them again on every change and fails when a target is exceeded.

The definitions target for all tools is a smaller cut than the others on purpose: 15 tools that
reach nearly all of Hadron, in fewer tokens than the 16 that reach a sixth of it.

The measurement is repeatable: `test/mcp/measure.sh` lists the tools and runs the work loop
against a seeded project, counts tokens and fails CI when a target is exceeded.

## Use cases

Hadron has four kinds of caller. The tools follow what each one does, in the order it does it.

**Worker: an agent doing one task.**

| Use case | Over REST | Tool |
|---|---|---|
| Orient at the start of a session | ignite | `hadron_brief` |
| Take the next task, or a named one, and start | next, get ticket, claim, get spec | `hadron_take` |
| Report while working: progress, a decision made, a criterion's result, cost, being blocked, and milestones (pull request opened, CI, review, merged) | log, notes, criteria, cost, transition, events | `hadron_report` |
| Finish with evidence. Evidence is not only a pull request: a deployed URL, a table or a statement of verification count, since Hadron records all agent work | complete, criteria, cost | `hadron_complete` |
| Ask the owner a question it must not settle itself, and read the answer | decisions | `hadron_decision` |
| Keep a fact for later sessions | memories | `hadron_remember` |

**Coordinator: an agent running a lane with sub-agents.**

| Use case | Over REST | Tool |
|---|---|---|
| Resume a lane in a fresh session | ignite, lane, lane log, runs, decisions | `hadron_brief` with the lane named |
| Plan a lane: its goal, its waves and each wave's tasks, and change the plan later with a reason | create lane, create wave (each), set wave tickets (each) | `hadron_lane` |
| Start, hold, close the lane; say what comes next; note something in its log | lane transition, next, heartbeat, log | `hadron_lane` |
| Advance a wave: active, merged, closed, cancelled; record its deploy | wave transition, deploy start, deploy finish | `hadron_wave` |
| Record each sub-agent: its launch, its usage so far, its end and outcome | run start, update, end | `hadron_run` |
| Report milestones on a task for a sub-agent | events | `hadron_report` |
| Close merged tasks with their evidence, several at once | bulk close | `hadron_update` |
| End the lane at the owner's gate: open it, add and resolve checklist items, write what people are to try, submit, withdraw | gates, gate items, gate acceptance | `hadron_gate` |
| Record the owner's answer to a question | decision answer | `hadron_decision` |

**Planner: an agent shaping work, or a reviewer.**

| Use case | Over REST | Tool |
|---|---|---|
| Find tasks, decisions, lanes, specs or notes by text and filters | list, search, count, summary, decisions, lanes, specs, memories | `hadron_find` |
| Read one thing by its reference, or one part of it (a spec's section, a task's log, a lane's telemetry) | get ticket, spec, lane, gate, decision, logs, telemetry | `hadron_read` |
| File a task without duplicating one, with its links, blockers and spec | search, create, links, dependencies | `hadron_file` |
| Change tasks: status with a reason, fields, labels, links, blockers, one or many | patch, transition, bulk operations, links, dependencies | `hadron_update` |
| Write or revise a spec and move it through its statuses | spec create, update, transition | `hadron_spec` |

**A person, through an agent.** "What is in progress?", "What is waiting on me?", "What did this
lane cost?" are `hadron_brief`, `hadron_find` and `hadron_read`. The answer to a decision is
recorded with `hadron_decision`.

## Tools

Fifteen tools in four sets. A key carries one set, so an agent is shown only what its role needs.
Names keep the `hadron_` prefix so they stay distinct beside other servers' tools.

| Set | Tool | What one call does | Returns |
|---|---|---|---|
| Reader | `hadron_brief` | The project's briefing: in progress, ready, blocked, open decisions, gates waiting on the owner, active lanes. With a lane named, that lane's resume brief instead: status, what is next, waves and their tasks by stage, running agents against the cap, open decisions. Notes are capped to the newest few with a count of the rest; with coordinator's notes, see below. | Compact Markdown, 600 to 800 tokens |
| Core | `hadron_take` | Picks the next ready task, or takes the one named, and claims it in one transaction. | A working brief: reference, title, description, criteria, blockers, stage, its wave, the decisions that bear on it, the spec's title and reference |
| Core | `hadron_report` | On one task, any of: a message and its kind, criteria results, cost, blocked with a reason, one milestone event with its fields, the run it belongs to. | One line, with the task's stage when an event changed it |
| Core | `hadron_complete` | Summary, evidence items, criteria results and cost; the task moves to review. | One line |
| Reader | `hadron_read` | Reads a task, spec, lane, wave, gate, decision or coordinator's note by reference. A `part` argument asks for one piece: a spec section, a log, runs, telemetry. A spec answers with its outline first. | Compact text |
| Reader | `hadron_find` | Free text and filters together, over tasks by default, or decisions, lanes, specs, notes. 20 rows by default, with a cursor. | One line a row |
| Core | `hadron_decision` | Asks a question about a task, spec, lane or benchmark; records the answer with who decided; supersedes an answer. | One line with the decision's key |
| Core | `hadron_remember` | Stores a project note. | One line |
| Planner | `hadron_file` | Creates a task. If a close match exists it returns the matches and creates only when told to. Takes links, blockers and a spec. | One line, or the matches |
| Planner | `hadron_update` | For one task or several: a status change with its reason and evidence (which is how merged tasks are closed), field edits, labels, links, blockers. | One line a task |
| Planner | `hadron_spec` | Creates a spec, revises it or one section of it, moves it between statuses. | One line |
| Coordinator | `hadron_lane` | Creates or changes a lane from a plan: name, goal, waves in order and each wave's tasks with the reason. Also the lane's status, what is next, and a log note. | The lane in a few lines |
| Coordinator | `hadron_wave` | Moves a wave to active, merged, closed or cancelled, and records a deploy's start and result. | One line, with what the move was refused for when it was |
| Coordinator | `hadron_run` | Starts a run for a sub-agent, updates its usage, ends it with an outcome. | One line, with the agent-cap warning when over |
| Coordinator | `hadron_gate` | Opens the lane's gate, adds an item, marks an item done or waived, submits with evidence, withdraws. Before the submission it also writes the user acceptance list (`try`, `untry`); it marks none of it. | The gate's items and what people found, one line each |

Each set holds the one before it: a reader key sees 3 tools, a worker key those and the rest of core, 8
in all, a planner key 11, a coordinator key all 15.

**The `reader` set** (HDN-149) looks and changes nothing. A read-only key always has it and takes no
other. So does a personal key while its owner is a Viewer, whatever set it was given: it sees the
tools of its own set again when the owner may contribute again. A key that may write can be given the
set too, for an agent that has no use for the rest. Its instructions name its three tools only.

**Coordinator's notes** (HDN-169) change results only, in a project whose setting `coordinator_notes` is
on. There is no new tool and no new argument, so the definitions cost what they did.

| Tool | With the setting on |
|---|---|
| `hadron_brief` | Every pinned note that is not past its review date: reference, title, the start of its text. Ten of them share the room that the newest three have, with at least 70 characters each. Until one is pinned, or when all are past their date, the newest three, each with its reference and status. Then one line with how many notes are unreviewed and past review. It says that the code, the spec and the ticket win over a note, and asks the agent to name in the task's log each note it used and each that was wrong. The whole brief keeps its limit. |
| `hadron_find` in notes | Each note starts with its reference, its status, and whether it is pinned and may be out of date. A long text is cut, with the `hadron_read` that gives the rest. The words are looked for in the title too, and `status` takes unreviewed, accepted or removed. |
| `hadron_read` | Takes a note's reference (`HDN-N12`) and gives its status, type, author, dates and text. A removed note can be read and says that it is removed. |
| `hadron_remember` | Answers with the new note's reference, and that it is unreviewed. |

With the setting off all four answer as before.

**A tool set is not the control.** Every tool names its action, and the policy that answers for a REST
route is asked about it before the tool runs, whatever set the tool is in.

**Why these and not fewer.** One tool with an `action` argument for all of lanes was the first idea
and is cheaper in definitions. It was rejected: lanes, waves, runs and gates have different
arguments and different rules, and a tool whose arguments depend on an action gives a model a
schema that does not say what is required. Each tool here has one subject.

**Not offered through MCP.** These stay with a person in the web UI, or with the CLI on the server:

| What | Why |
|---|---|
| Deciding a gate, reopening a closed task, changing an agent cap | Owner-only by design: a coordinator must not approve its own work. See decision 2. |
| Keys, project creation, project settings, deleting a project, task or spec | Administration, rare, and destructive |
| Export and import of a project, the CSV export, Prometheus metrics | Operator tasks |
| Sub-projects and suggestions | Not part of any use case above; added when one needs them |

The GitHub sync, when a project has it on, records pull request, CI and merge events itself, so an
agent's `hadron_report` calls for those are only needed without it.

**Rules that keep it cheap.**

- **Text, not JSON.** Results are compact text written for a model. No `outputSchema` and no
  `structuredContent` in this version, because they would repeat every result and add to the
  definitions.
- **References, not UUIDs.** Tasks are `HDN-110`, lanes `HDN-L1`, waves `HDN-L1-W1`, gates
  `HDN-L1-G1`, decisions their key. Specs and runs were addressed by UUID only and get short
  references. Coordinator's notes have them too, `HDN-N12`.
- **A cap on every response**, 2,000 tokens by default, with a cursor or a `part` argument to get
  the rest. Nothing returns an unbounded list.
- **One call where the reference has several.** Planning a lane is one call instead of one per wave
  and one per wave's tasks. Taking a task is one call instead of four.
- **The project comes from the key.** No tool takes a project argument.
- **Workflow guidance lives in the server's instructions**, returned once by `server/discover`, not
  repeated in each tool's description.
- **Typed arguments.** Numbers and booleans are numbers and booleans.
- **Tools vary by key, not by connection.** Revision 2026-07-28 allows the tool list to vary by
  authorization and forbids varying it by connection, so the old `HADRON_MCP_TOOLSET` environment
  variable is replaced by a tool set stored on the key.
- **Annotations** (`readOnlyHint`, `destructiveHint`, `idempotentHint`) are set on every tool.
- **Refusals say what to do next**: which statuses a task may move to, which items keep a gate from
  being submitted.

## Protocol

The target is **MCP revision 2026-07-28**, the current stable release when this was written. It is
a breaking revision, and it suits Hadron:

- **No handshake and no sessions.** Every request stands alone and carries its protocol version;
  `server/discover` is mandatory and returns capabilities and instructions. This matches Hadron's
  rule of no state and no background work in the API process.
- **Streamable HTTP is one POST endpoint.** GET and DELETE answer 405. The request headers
  `MCP-Protocol-Version`, `Mcp-Method` and `Mcp-Name` are checked against the body.
- **Lists carry cache hints** (`ttlMs`, `cacheScope`) and a stable order, which helps a client's
  prompt cache.
- Hadron uses tools only: no resources, prompts, tasks extension or elicitation in this version.

**Older clients.** A server that speaks only 2026-07-28 fails a client that still opens with
`initialize`. The official Go SDK answers both in stateless mode, so the server does too
(decision 7).

**Conformance.** CI runs the official suite against a server started for the test:
`npx @modelcontextprotocol/conformance server --url <url> --spec-version 2026-07-28`.

## How it runs

- **Inside `hadron serve`, at `/mcp`.** The MCP handlers call the service layer directly, in the
  same process as the REST API. There is no second deployment, and Docker Compose and Kubernetes
  get the same server. In Kubernetes it is one more path on Hadron's existing Service and Ingress.
- **No local binary.** An agent needs a URL and a key.
- **Authentication is a Hadron key**, sent as `Authorization: Bearer <key>` or `X-API-Key`. Every
  MCP request needs a key; there are no keyless reads on `/mcp`. The key fixes the project, the
  role (`agent` or `owner`) and the tool set. An agent platform can hold the key for its agent, so
  the agent never sees it.
- **Who did the work.** The agent's name is the key's agent label, or the client's name from the
  request when the key has none.
- **Sign-in later.** The MCP specification makes authorization optional and, where implemented,
  OAuth 2.1 with protected resource metadata. Hadron may add that later; keys keep working beside
  it.
- **Atomic claim.** `hadron_take` picks and claims in one transaction.

## What changes in the repository

- A new package for the server, built on the official MCP Go SDK, and a mount in the router.
- The old server is deprecated first. The `hadron mcp-server` command and `internal/mcp` are deleted
  in the release that ships phase 1.
- A migration for the key's tool set, and short references for specs and runs.
- This work replaces decision D8 of `Specs/Hadron-v0.2.md` ("no new MCP tools"), which was made for
  v0.2.
- Documents: agent API reference, onboarding guide, README, in-app docs and `CHANGELOG.md`.
- REST does not change its behaviour; additions only.

## Phases

| Phase | Content | Proves |
|---|---|---|
| 1 | Transport, key authentication, the eight core tools, conformance in CI, the token measurement script. The old server is removed. | Conformance, the work loop and its targets |
| 2 | The four coordinator tools, the lane brief and the tool set on the key, proved by running one real lane through MCP alone | The lane targets |
| 3 | The three planner tools | Planning flows |

Coordinator tools come before planner tools because they are the larger gap: lanes have no tools in
the old server.

## Decisions

Settled with the owner on 2026-12-28.

| # | Decision |
|---|---|
| 1 | **Tool sets on the key.** A worker key sees the 8 core tools, a planner key 11, a coordinator key all 15. Since HDN-149 a read-only key sees 3: the `reader` set. |
| 2 | **Owner-only actions are not in MCP in this version**, so no agent can approve a gate. Marking its user acceptance list is a person's too (`Specs/Hadron-user-acceptance.md`). |
| 3 | **Agents write specs through MCP**: `hadron_spec` is in the planner set. |
| 4 | **Coordinator tools are phase 2**, planner tools phase 3. |
| 5 | **HTTP only.** No stdio transport. |
| 6 | **The old server is deprecated now and removed when phase 1 ships.** |
| 7 | **Older clients are answered too**, through the Go SDK. Conformance runs against 2026-07-28 only. |
| 8 | **Text results only.** No output schemas or structured content. A program that needs JSON uses REST. |
| 9 | **The official MCP Go SDK** is the base, as a new dependency. |
| 10 | **The server is the same however Hadron is deployed.** |
