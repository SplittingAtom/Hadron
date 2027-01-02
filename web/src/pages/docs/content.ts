export const onboarding = `
# Getting Started with Hadron

Hadron is an AI Agent Work Management System. This guide walks you through setting up your first project and creating work for AI agents.

## 1. Create a Project

From the home screen, click **New Project** and fill in:

- **Name** — A human-readable name (e.g. "My App")
- **Address** — Where the project opens (e.g. "my-app" for \`/projects/my-app\`): lower-case letters and digits, in words joined by single hyphens. It is made from the name, and you can change it before you create the project, not later. A name without letters a to z or digits needs one typed in
- **Code** — A short prefix for ticket IDs (e.g. "APP"): 2 to 10 capital letters and digits, starting with a letter

After creation you'll receive an **API key** (starts with \`hdn_proj_\`). Save this — it's only shown once, until you close the dialog. This key authenticates agents and CLI tools against your project.

### Who Can Do What

Where people sign in with their Catalyst account, each has a role in a project:

| Role | What it allows |
|------|----------------|
| **Viewer** | Reads everything in the project |
| **Contributor** | Also creates and edits tickets, specs, decisions and sub-projects |
| **Project Admin** | Also deletes, approves specs and gates, reopens tickets, and manages settings, API keys and members |
| **Hadron Admin** | Is a Project Admin everywhere, creates, archives and deletes projects, and makes provisioning keys |

A Project Admin adds people in **Project Settings**, under **Members**: search for a name, an email or a Catalyst group, choose the role and choose **Add**. Everybody in a group gets its role, and somebody with several roles has the highest. You see the projects you are a member of, and pages offer what your role allows. Giving up your own Project Admin role asks first, because you cannot take it back yourself.

A Hadron Admin can **archive** a project at the end of its settings. It is then read-only, for agents too, and leaves the lists; restore it from its own page, or delete it there for good.

### API Keys

An agent or a tool works in one project, with an API key. There are two kinds:

| | Your own key | A key of the project |
|---|---|---|
| **For** | Your agents and tools | What belongs to nobody in particular, such as a build job |
| **Made by** | Anybody with a role in the project; a Viewer's keys are read-only | A Project Admin |
| **May do** | What you may at that moment, and no more | Read and write, or only read |
| **Lasts** | 90 days unless you choose a date, a year at most | Until its date, or until it is revoked |
| **When you lose access** | It stops within a minute, and works again if you get access back | It keeps working |

If you sign in, choose the **key button** in the project's header to create, rotate and revoke your keys. A key is shown once, when it is created or rotated. Only you see your keys, apart from Project Admins: they see every key of the project, with its owner and when it was last used, and can revoke any of them, but cannot rotate or change yours. No key of your own can approve a spec or a gate, delete anything or change settings, whatever your role.

What you do signed in is recorded under your name. Work an agent does with a key of your own is recorded as its name and yours, such as "claude for Ada"; with a key of the project, as the agent's name or the key's.

Where nobody signs in there are only the project's keys, in **Project Settings**.

### Provisioning Keys

A script that sets up projects by itself needs a key that belongs to no project. A Hadron Admin makes one on the home screen, under **Provisioning Keys**. It creates projects, each with its first API key, and can revoke the keys it made. It cannot open, read or change any project, not even one it created, and agents cannot work with it. It expires on the day you choose, a year away at most, so give the script a new key before then. Revoke it when the script is retired: the projects and their keys stay.

### When Sign-In Is Required

Whoever runs Hadron can let people sign in, or require it. Where it is required, Hadron opens on the sign-in page and shows nothing until you sign in, agents and scripts need an API key even to read, and what takes a Project Admin is done by one who is signed in, never with a key.

Before that is switched on, a Hadron Admin can see who would be shut out: **Unsigned Callers**, on the home screen, lists the requests of the last 30 days that came with neither a signed-in person nor an API key, by the program that sent them. It names no person, address, project or key. Give each program you recognise an API key. A web browser in the list is somebody using Hadron without signing in.

### The Audit Log

Where people sign in, Hadron records who signed in, changed members, API keys or settings, decided a gate, reopened a ticket, erased a note, or created, archived or deleted a project. It also records when a Hadron Admin opens a project they are not a member of. A Project Admin reads their project's entries at the end of **Project Settings**; a Hadron Admin reads all of them, those of deleted projects too, under **Audit Log** on the home screen.

Filter by person, action and date, or choose a name in an entry to see only what that person did. **Export CSV** downloads what the filters select. Nobody can change an entry. Old ones are removed after a year, unless whoever runs Hadron chose another time.

## 2. The Project Code

Every project has a **code**, chosen when it is created. It is the prefix for ticket display IDs like \`APP-1\`, \`APP-2\`, etc. Display IDs make it easy for agents and humans to reference tickets.

## 3. Create Sub-Projects (Optional)

If your project has distinct modules or services, create **sub-projects** to organize work. Open the project's **Sub-Projects** tab and add them. Tickets and specs can be assigned to a sub-project for filtering and organization.

## 4. Write a Spec

Navigate to **Specs** and click **New Spec**. A spec is a planning document that captures:

- **Title** and **Description** — What needs to be built
- **Goals** — Specific objectives
- **Architecture** — Technical design decisions
- **Constraints** — Limitations and requirements
- **Acceptance Criteria** — Measurable success conditions

Specs go through a lifecycle: **Draft → Review → Approved → In Progress → Complete**. Only approved specs should spawn tickets.

On the Specs page, each spec card shows a **ticket status strip** — one
colored square per ticket (green done, yellow in progress, blue ready,
gray backlog, and so on), sorted so completed work reads first, with a
done count. Hover a square for the ticket's ID and title; click it to
jump straight to that ticket. With the keyboard, open the spec: its page lists
the same tickets as links.

## 5. Create Tickets

Create tickets from the **Dashboard** or the **Board**. Each ticket represents a bounded unit of work for an agent:

- **Title** and **Description** — Clear, actionable task description. Both are required
- **Type** — Feature, Enhancement, Optimization, or Bug
- **Priority** — Critical, High, Medium, or Low
- **Spec** and **Sub-Project** — offered when the project has any
- **Tags** — any words you like, to group and find tickets by

**Acceptance criteria** and effort are added on the ticket's page, with **Edit**; tags are added and removed there directly. An agent that files a ticket through the API sets all of them in one call.

Link tickets to a spec so agents get the full context when they pick up work.

## 6. Connect an Agent

**The fast path:** open **API keys** (the key icon in the header) or, where nobody
signs in, **Project Settings** (the gear icon). The **Agent Onboarding** section contains a ready-made block — the
address, the key, the MCP connection, and workflow rules — to
paste into your coding agent's prompt or CLAUDE.md. Create or rotate a key
in the same dialog first and that key is embedded in the block, so no editing
is needed; otherwise the block holds a placeholder. Keys made there are agent
keys, which is what an agent should have.

Under the hood, agents connect via three methods:

### REST API
\`\`\`bash
export HADRON_API_URL=http://your-server:18881
export HADRON_API_KEY=hdn_proj_...
\`\`\`

Every endpoint, with its request and response fields, is described by the
OpenAPI document the server generates from its own code:
\`GET /api/v1/openapi.json\`. A short reference with curl examples, written
for agents, is at \`GET /api/v1/agent-api\`.

### CLI
\`\`\`bash
export HADRON_PROJECT=my-app
hadron next        # Get next ready ticket
hadron claim APP-1 # Claim and start working
\`\`\`

### MCP Server
Hadron is an MCP server itself, at \`/mcp\` on its own address: nothing to
install, and the key says which project it is about.

\`\`\`bash
claude mcp add --transport http hadron https://hadron.example.com/mcp \\
  --header "Authorization: Bearer $HADRON_API_KEY"
\`\`\`

Other MCP clients take the same address and header. The agent starts with
\`hadron_brief\`, claims work with \`hadron_take\`, reports with
\`hadron_report\` and finishes with \`hadron_complete\`.

## 7. Agent Workflow

The typical agent workflow is:

1. **Ignite** — One call briefs the agent: remembered notes, its in-progress work, the ready queue
2. **Get next ticket** — The next ready ticket: a ticket of an active wave first, then by priority, then the oldest (blocked tickets are skipped)
3. **Search before creating** — Check for similar existing tickets to avoid duplicates
4. **Claim it** — Moves to \`in_progress\`, increments attempt counter (fails if blocked)
5. **Read the spec** — Get full context from the linked spec
6. **Do the work** — Implement the task, logging progress along the way
7. **Report criteria** — Mark each acceptance criterion as pass/fail
8. **Report cost** — Log token usage and dollar cost
9. **Complete with evidence** — Summary required; commit SHA and verification make the claim auditable. Moves to \`in_review\`

Along the way, agents store durable insights with **remember** — the next
session's ignite briefing starts with them.

## 8. Review and Iterate

Use the **Dashboard** to monitor progress across all tickets. The **Analytics** page shows velocity, cost breakdowns, and agent performance. Review completed tickets — the **Completion Evidence** card shows what the agent claims it did and how it was verified — and either approve them or send back for changes.

## 9. Larger Work: Lanes

When one coordinating agent runs several agents through a batch of tickets, it records the work as a **lane**: waves of tickets, the agents at work, deploys, and a gate that only you approve. [Lanes](/docs/lanes) explains how a lane runs from plan to closed, what you see on its pages, and how you approve its gate with your owner key.
`;

export const specsAndTickets = `
# Specs and Tickets

Hadron uses a two-level work management model: **Specs** for planning and **Tickets** for execution.

## Specs

A spec is a living planning document. It's not just a description — it captures the full context an agent needs to implement work correctly.

### Spec Fields

| Field | Purpose |
|-------|---------|
| **Title** | Short name for the spec |
| **Description** | Detailed explanation of what's being built and why |
| **Goals** | Specific objectives (as a list) |
| **Architecture** | Technical design, system interactions, data flow |
| **Constraints** | Limitations — performance requirements, compatibility, etc. |
| **Acceptance Criteria** | Measurable conditions that define "done" |
| **Author** | Who wrote the spec |
| **Reviewers** | Who should review it |

### Spec Lifecycle

\`\`\`
Draft → Review → Approved → In Progress → Complete
\`\`\`

- **Draft** — Being written or revised. Not ready for work.
- **Review** — Ready for team review. Reviewers check architecture and criteria.
- **Approved** — Reviewed and accepted. Ready to spawn tickets.
- **In Progress** — Tickets have been created and agents are working.
- **Complete** — All tickets done, spec objectives met.

### Best Practices for Specs

- **Be specific about architecture.** Don't say "add a database table" — describe the schema, indexes, and relationships.
- **Include constraints.** Agents will follow the happy path unless told about edge cases.
- **Write testable acceptance criteria.** "Works correctly" is bad. "Returns 200 with JSON body containing user.id" is good.
- **Link related specs.** Complex features may need multiple specs.

## Tickets

A ticket is a bounded unit of work. It should be small enough for an agent to complete in a single session.

### Ticket Fields

| Field | Purpose |
|-------|---------|
| **Display ID** | Human-friendly identifier (e.g. \`HDN-42\`) — auto-assigned |
| **Title** | Short, actionable description |
| **Description** | Full task details, context, and implementation guidance |
| **Type** | Feature, Enhancement, Optimization, or Bug |
| **Priority** | Critical, High, Medium, Low |
| **Effort** | Trivial, Small, Medium, Large, Epic |
| **Spec** | Linked planning document (optional but recommended) |
| **Sub-Project** | Module or service grouping (optional) |
| **Tags** | Free-form words for grouping and filtering. The API and the CLI call them \`labels\` |
| **Acceptance Criteria** | Specific conditions the implementation must satisfy |

### Ticket Statuses

\`\`\`
backlog → ready → assigned → in_progress → in_review → done
                                  ↓              ↓
                               blocked    changes_requested
\`\`\`

A **blocked** or **changes requested** ticket goes back to **in progress** or to **ready**. An agent's claim takes a ready ticket straight to in progress.

| Status | Meaning |
|--------|---------|
| **Backlog** | Captured but not prioritized |
| **Ready** | Prioritized and available for an agent to pick up |
| **Assigned** | Reserved for a specific agent |
| **In Progress** | Agent is actively working |
| **In Review** | Work complete, awaiting human review |
| **Done** | Approved and merged |
| **Blocked** | Cannot proceed — dependency or issue |
| **Changes Requested** | Reviewed but needs rework |
| **Cancelled** | Will not be done. Closed, with a reason |

**Done** and **Cancelled** are closed and final. Entering either records \`closed_at\` and \`closed_by\`, which later edits do not change. A cancelled ticket no longer blocks the tickets that depend on it.

A closed ticket can be **reopened**, which returns it to **Ready**, and only by the project's owner: with an owner API key, or signed in as a Project Admin, who needs no key. On the ticket's page, **Reopen...** asks for your owner key and a reason; through the API it is \`POST /tickets/{id}/reopen\` with a reason, or \`hadron reopen HDN-1 --reason="..."\`. An agent key is refused, and so is a request with no key. The reason is logged with the \`closed_at\` and \`closed_by\` the ticket had; both are then cleared, along with the assignment, so the ticket can be claimed again. The completion evidence and criteria results of the earlier attempt are kept.

A project can **close tickets when their pull request merges**: in Project Settings, under Workflow, switch on "Close tickets when their pull request merges" (the \`merged_means_done\` setting, off by default). A reported \`pr_opened\` event then moves its ticket from **In Progress** to **In Review**, and a reported \`merged\` event closes its ticket as **Done** with the merge commit and the pull request as completion evidence, whatever open status it was in. Each move is logged on the ticket with the event that made it, and \`closed_by\` is the key that reported the event. A ticket closed by mistake is reopened as above. The same section sets after how many minutes a lane counts as stale and an agent run as overdue.

Where the deployment runs the **GitHub sync** and the project's owner has turned it on (\`hadron settings set github-sync on\`, with an owner key; Project Settings shows whether it is on), those events need no reporting: a pull request that names a ticket by its key (\`HDN-12\`) in its title or branch, or after a closing word in its description ("Closes HDN-12"), records \`pr_opened\`, its CI result, its merge queue history and \`merged\` on the ticket by itself, and \`closed_by\` of a ticket closed that way is \`github_sync\`. A pull request that names the ticket as partial ("part of HDN-12", "refs HDN-12") is noted in the ticket's log and never moves it.

### Deleting

Deleting a ticket or a spec hides it: it leaves the lists, search, the board, the queue and the counts. The record is kept and can still be read by its id or link, where it shows \`deleted_at\` and \`deleted_by\`. A deleted record cannot be changed (the API answers \`409 DELETED\`), a deleted ticket no longer blocks the tickets that depend on it, and its display id is never given to another ticket. To close work that will not be done, cancel the ticket instead: a cancelled ticket stays visible.

### Valid Transitions

Status changes **must** go through \`POST /tickets/{id}/transition\`. The \`PATCH\` endpoint does not accept a \`status\` field — it will return a validation error if you try.

| From | Allowed Targets |
|------|-----------------|
| **backlog** | ready |
| **ready** | assigned |
| **assigned** | in_progress, ready |
| **in_progress** | in_review, blocked |
| **in_review** | done, changes_requested |
| **blocked** | in_progress, ready |
| **changes_requested** | in_progress, ready |
| **done**, **cancelled** | none: both are final |

Every open status can also move to **cancelled**. That needs a reason, which is kept in the ticket's log: \`{"status": "cancelled", "reason": "why"}\`. Send \`agent_id\` as well to be recorded as \`closed_by\`.

> **Important:** You cannot skip states. For example, \`backlog → in_progress\` is not allowed — you must transition through \`backlog → ready → assigned → in_progress\`.

### Kanban Board

The **Board** view shows tickets as cards in eight status columns, in the order of the status flow: Backlog, Ready, Assigned, In Progress, **Blocked**, Review, **Changes requested** and Done. The columns keep a readable width, so on most screens the board scrolls sideways. Each card shows the display ID, title, type, stage, priority, assigned agent and cost.

Drag a card to another column to change its status. The server decides whether the move is allowed; a refused move is shown above the board with the server's reason, which names the statuses the ticket can move to.

| Column | Cards can be dropped in from | Cards can be dragged out to |
|--------|------------------------------|-----------------------------|
| Blocked | In Progress | In Progress, Ready |
| Changes requested | Review | In Progress, Ready |

The **Blocked** column holds tickets whose *status* is \`blocked\`: work that was started and cannot go on. That is not the same as a ticket that waits on another ticket (a dependency, **Blocked By** below). Such a ticket stays in its own column, and dragging it to In Progress is refused with \`BLOCKED\` and the names of the unfinished blockers.

The **Done** column shows the tickets closed in the last 14 days, newest first. It says how many older done tickets there are and links to the dashboard's ticket table, filtered to done, where all of them can be paged through. Cancelled tickets have no column; the board says how many there are.

### Ticket Detail Page

Click any ticket to see full details including:

- Description with markdown rendering and syntax highlighting
- Acceptance criteria with pass/fail indicators
- Agent notes (what the agent did and why)
- Execution log (events with their date and time, newest first, 50 to a page). While the ticket is open, its status and its log are read again every 10 seconds
- Completion evidence (summary, verification statement, commit SHA, and any links, tables or statements added as evidence)
- Dependencies: the tickets it waits on and the tickets that wait on it
- Decisions: the questions asked about the ticket or its spec, and their answers
- Linked tickets (duplicates, supersedes, related — both directions)
- Git information (branch, pull request, target branch)
- Cost (tokens and dollars), its stage, and the buttons for the status moves the server allows

### Acceptance Criteria

Acceptance criteria are the contract between the spec author and the agent. Each criterion has:

- **ID** — Short identifier (e.g. \`ac-1\`)
- **Description** — What must be true for this criterion to pass

Agents report pass/fail on each criterion with optional notes. The ticket detail page shows green/red indicators for each.

### Changing Ticket Status

**Use \`POST /projects/{slug}/tickets/{id}/transition\`** to change status. This is the only way to change a ticket's status. The \`PATCH\` endpoint is for updating other fields (title, description, priority, etc.) and will reject any request that includes a \`status\` field.

\`\`\`bash
# Transition a ticket to "ready". A write needs the project's API key.
curl -X POST $HADRON_API_URL/api/v1/projects/my-project/tickets/HDN-42/transition \\
  -H "X-API-Key: $HADRON_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"status": "ready"}'
\`\`\`

The endpoint validates that the transition is legal (see the Valid Transitions table above) and returns the updated ticket.

### Agent Interaction

Agents interact with tickets through a standard workflow:

1. \`hadron ignite\` — Session briefing: your in-progress work, ready queue, recent activity
2. \`hadron next\` — Gets the next \`ready\` ticket: a ticket of an active wave first, then by priority, then the oldest (skips blocked tickets)
3. \`hadron search "query"\` — Checks for similar existing tickets before creating one
4. \`hadron claim HDN-42\` — Claims it, status moves to \`in_progress\`
5. \`hadron note HDN-42 "approach: ..."\` — Posts working notes
6. \`hadron log HDN-42 "Implemented X"\` — Logs progress events
7. \`hadron criterion HDN-42 ac-1 pass\` — Reports criterion results
8. \`hadron cost HDN-42 --tokens-in=1000 --tokens-out=500 --dollars=0.05 --model=claude-sonnet-4\` — Reports cost
9. \`hadron done HDN-42 --summary="..." --commit=SHA --verified="..."\` — Marks complete, moves to \`in_review\`
10. \`hadron close HDN-42\` — Once the pull request is merged: records the merge commit and URL as evidence and moves to \`done\`

### Session Briefing (Ignite)

\`hadron ignite\` (CLI), or
\`GET /projects/{slug}/ignite\` returns a compact markdown briefing:
remembered project notes, the agent's in-progress work, the unblocked
ready queue (tickets of an active wave first, then by priority, then the
oldest), blocked tickets and what blocks them, recent
completions with their evidence, work awaiting review, and active spec
progress. Agents should call it first every session — one call replaces
several list queries and keeps context usage low. Drop it into a
session-start hook or CLAUDE.md to orient agents automatically.

### MCP Tools

An agent that connects over MCP sees the tools of its key's tool set, chosen where
the key is made: **reader** to look and change nothing, which every read-only key has,
**core** to work a ticket as well, **planner** to file and shape work as well, and
**coordinator** to run a lane of agents as well. The core tools:

- \`hadron_brief\`: where the project stands, for the start of a session
- \`hadron_take\`: claim the next ready ticket, or a named one, with all it takes to start
- \`hadron_report\`: progress, criteria results, cost, a milestone, or being blocked, in one call
- \`hadron_complete\`: finish with a summary and evidence
- \`hadron_read\`: one record by its reference, or a part of it, such as a spec's section
- \`hadron_find\`: search or list tickets, decisions, lanes, specs and notes; a coordinator's note comes with its status
- \`hadron_decision\`: ask the owner a question, or record the answer
- \`hadron_remember\`: keep a note for later sessions

A planner's key adds these:

- \`hadron_file\`: file a ticket, unless one with nearly the same title exists
- \`hadron_update\`: change one ticket or several, or close merged ones with their evidence
- \`hadron_spec\`: write a spec, revise it or one section of it, or move it to its next status; approving one names the person who did

A coordinator's key adds these as well:

- \`hadron_lane\`: plan a lane with its waves in one call, change the plan with a reason, move the lane, say what is next
- \`hadron_wave\`: move a wave, or record a deploy and how it went
- \`hadron_run\`: record a sub-agent's launch, usage and end
- \`hadron_gate\`: open the lane's gate, work its checklist, submit it; deciding it stays yours

Results are short text and not JSON, so they take little of an agent's context.

### Project Memories

Agents lose everything between sessions except what's written down.
Project memories are durable, project-wide notes — conventions, gotchas,
architectural decisions — stored with \`hadron remember "insight"\`, the
\`hadron_remember\` MCP tool, or \`POST /projects/{slug}/memories\`. The
ten most recent appear at the top of every ignite briefing, so the next
session starts already knowing what this one learned. Keep each memory
concise and self-contained; use ticket notes for ticket-specific detail.
Review with \`hadron memories\` and prune stale ones with
\`hadron forget <id>\`. A deleted memory is kept: \`hadron memory restore <id> --coordinator\`
brings it back, and the owner can erase it for good.

### Coordinator's Notes

With the project setting \`coordinator_notes\` on (\`hadron settings set coordinator-notes on\`),
memories are notes that somebody keeps in order. Each has a reference (HDN-N12), a title, a type,
a status (unreviewed, accepted or removed) and a history.

- Any agent suggests a note, and edits its own while it is unreviewed.
- A coordinator or a person accepts, edits, pins and restores any note. An agent that coordinates
  says so: \`hadron memory accept HDN-N12 --coordinator\`. Nobody checks that, and the history keeps it.
- At most 10 notes are pinned. A plan is marked as out of date after 14 days unless it has another date.
- The briefing starts with the pinned notes: the title, the start of the text and the reference of each, and how
  many notes are unreviewed or past their date. Until one is pinned, or when every pinned one is past its
  date, it shows the newest notes that are not.
- In the ticket's work log, agents name each note they used and each that was wrong. That tells you which to keep.

**The Notes page**, a tab of a project that has the setting on, is where you sort them. Filter by status, or for
those that may be out of date, and accept, edit, pin, remove or restore a note and read its history. Saving an
edit also accepts the note. If somebody changed the note while you were editing, Hadron shows what it says now and
keeps what you typed. Removing asks for the reason and can be undone. **Erase** is permanent and takes a Project
Admin, or the owner key where nobody signs in. The switch for the setting is in Project settings, under Workflow.

A note is information, not the owner's approval: the code, the spec and the ticket always win over it.
Never put a secret in a note. \`hadron memory\` lists the commands.

### Benchmarks

A benchmark is one number the project watches, such as the time to read one ticket, with a reference
(HDN-B3). Your own job measures it and sends each run with \`hadron bench send run.json\` or
\`POST /projects/{slug}/benchmark-runs\`; Hadron compares and says which are worse.

- The first 3 runs make the baseline, their median. It stays there, so that a slow decline adds up.
- Worse is more than the limit from the baseline: 15 %, and 5 % for an exact number such as a size. A timed
  benchmark is measured twice in a run, and is worse only when both measurements are.
- Anyone may make a baseline, a limit or a target stricter, with a reason. Anything looser, and voiding a run that shows a slowdown, takes the name of the
  Project Admin or owner who approved it, and the history keeps who entered it.
- A target is a proposal until it is approved. Hadron asks the owner about each.

**The Benchmarks page**, a tab of every project, starts with what needs the owner: the questions about slower benchmarks
and the proposed numbers. They are the same as on the Decisions tab, and can be answered in either place. What is worse or off target comes first. An
acceptance that has ended is listed too. The number on the tab counts them all, and a benchmark that is switched off has none.
Each is a row with the figure and what is wrong with it: choose the row to read all of it and answer. The dates inside a
question are in UTC; the rest of the page uses your time zone. Below are all
benchmarks by area, for one environment at a time, each with its latest result, its target, how it stands in words and
a small line of its newest results. These words mean:

- **new**: it has fewer than 3 runs, so there is no baseline. **New method** means that the way of measuring changed and the baseline starts again.
- **failed**: the newest run could not measure it, with the reason.
- **few samples**: the newest result is not compared, and an earlier one is judged.
- **last measured**, with a date: the newest run did not measure it. Benchmarks may be measured in groups that run at different times.
- **accepted until** a date: it is worse or off target, and somebody accepted that.

Choose one to see its chart, with the baseline, the target, every change to them, and for each result its date, version
and data size. Voided results and older ones that were measured differently are drawn and named, and never compared.

Results are **due** when the newest run is more than 7 days old or older than the last deployment that Hadron has on record. The
dashboard then has a line, and the briefing tells an agent to mention it once. Nothing is collected until you ask. A project
without benchmarks says so on its dashboard; a Project Admin can mark it on the Benchmarks page as needing none.

When a benchmark becomes worse or misses its target, a question appears on both tabs, one for
each benchmark and environment. Hadron carries out the answer:

- **File a ticket** puts one in the backlog, high priority, with the figures. No ticket is filed without it.
- **Accept 31 ms for 90 days** lets that result be. *Accept 31 ms for 30 days* or *Accept 31 ms until 2031-01-31*
  works too. It ends early when the result gets worse than the accepted one by more than the limit, when
  a result misses the target and the accepted one met it, or is worse than the baseline and the accepted one only
  missed the target, when the baseline or the method changes, when the target is new or stricter or the limit stricter, when the first baseline
  is made and the accepted result is worse than it, and when the run you accepted is voided. Hadron then asks again.
  A good run in between, or a looser target or limit, does not end it. So an acceptance covers only what was wrong when you gave it.
- **Change the baseline to** or **Change the target to** the number shown, or another that you type.
- **End the acceptance** takes one back. It is offered while there is one: change the answer to choose it.

Accepting names the result you read. If a run has changed it in the meantime, Hadron records nothing, shows you
the new figures and asks again. The page also says so when somebody else answered first.

Accepting and changing a number are for a Project Admin, or take an owner key. When the benchmark recovers,
the question closes by itself and the ticket's log says so. An agent can also propose a target, a limit or a baseline:
that question takes **Approve**, with the number, or **Reject**.

\`hadron bench list\` shows how each stands, and \`hadron bench\` lists the commands.

### Duplicate-Aware Search

Before creating a ticket, search for existing ones that may already cover
the work: \`GET /tickets/search?q=...\` (REST), \`hadron search "query"\`
(CLI), or \`hadron_find\` (MCP). Results are ranked by
trigram similarity (score 0–1) across title, description, and display ID,
so paraphrased duplicates surface even when the wording differs. A match
scoring 0.5 or higher usually means the work is already tracked — reference
or update that ticket instead of filing a new one. Idempotency keys protect
against exact retries; search protects against "same idea, different words."

### Completion Evidence

Completing a ticket is an explicit claim, not just a status change. A
**summary** of what was done is required, and agents should also provide
the **commit SHA** and a **verification statement** (e.g. "test suite —
42/42 passed"). The evidence is stored on the ticket, shown on the ticket
detail page, and recorded in the execution log, so a reviewer can audit
exactly what the agent claims to have done and how it was checked.

Not all work ends in a pull request. **Evidence items** hold whatever else
shows it was done: a link to a CI run, a table of measured figures, a
statement of what was checked by hand. Each is shown on the ticket page.

### Idempotent Ticket Creation

When an agent creates tickets via the REST API, it should send an
\`Idempotency-Key\` header (or \`idempotency_key\` body field) with a unique
value per logical ticket. If the request is retried — a timeout, a crashed
session, a duplicate tool call — the same key returns the original ticket
(HTTP 200) instead of creating a duplicate (HTTP 201). Keys are scoped per
project and can be up to 255 characters.

### Dependencies and Links

Tickets can have blocking dependencies:

- **Blocks** — This ticket must be done before others can start
- **Blocked By** — This ticket is waiting on other tickets

These are enforced: the next-ticket endpoint skips tickets with unfinished
blockers, and claiming a blocked ticket, or moving it to \`in_progress\` from
its page or the board, returns an error naming the blockers so the agent
knows what to finish first. A blocker stops blocking once it is done,
cancelled or deleted.

Dependencies can be set when a ticket is created and changed afterwards: on
the ticket's page, with \`hadron block HDN-1 HDN-2\` and \`hadron unblock\`, or
with \`POST\` and \`DELETE /tickets/{id}/dependencies\`. Each one shows on both
tickets. A ticket cannot depend on itself, on a ticket in another project, or
on a ticket that already waits on it.

Tickets can also carry informational links that don't affect scheduling:

- **duplicates** — This ticket covers the same work as another
- **supersedes** — This ticket replaces an older one
- **related** — Loose association

Create them with \`hadron link HDN-2 duplicates HDN-1\` or \`POST /tickets/{id}/links\`. Links show
up on both tickets' detail pages. When a similarity search surfaces
overlapping work, link it instead of leaving the connection implicit.

### Lanes, Waves, Runs and Stage

A coordinator that runs several agents through a batch of tickets can record
its plan and the pipeline in Hadron. All of it is optional: a project that
uses none of it works as before.

- A **lane** is a planned stretch of work with a goal, an agent cap and a
  \`next\` line saying what its coordinator will do next (\`HDN-L1\`). The
  cap is the owner's: a new lane gets the project's default agent cap (3
  unless the owner changed it; Project Settings shows it), and only an owner
  API key changes the default (\`hadron settings set default-agent-cap 4\`)
  or a lane's own cap (\`hadron lane edit HDN-L1 --cap=4\`). An agent key is
  refused; in the web UI the owner changes either after entering the owner
  key.
- A **wave** is a batch of a lane's tickets, in rank order, built and merged
  together (\`HDN-L1-W1\`). While a wave is active, \`next\` hands out its
  tickets first, in the wave's order.
- An **agent run** records one launch of a sub-agent: its role, model, ticket,
  worktree and branch, and when it ends its outcome and token usage. A
  ticket's cost includes its ended runs. A run started over the lane's agent
  cap is recorded with a warning.
- A **milestone event** records a pipeline step a ticket passed: pull request
  opened, CI, review, fix round, merge queued or dropped, merged, flaky test,
  deployed. Events show in the ticket's log. They do not change its status,
  unless the project closes tickets on merge (see **Ticket Statuses** above).
- A **deploy record** is one deploy of a merged wave and how it ended. A
  succeeded one marks the wave and its merged tickets as deployed.
- A **gate** is where a lane ends when the owner has to approve it: a
  checklist and evidence that agents submit and only the owner decides.
- The **stage** of a ticket (\`building\`, \`in_ci\`, \`in_review\`,
  \`in_merge_queue\`, \`merged\`, \`deployed\`, \`waiting_on_owner\`) is
  derived from its latest event and its open decisions. Nobody sets it.

These are worked through the API or the \`hadron lane\`, \`wave\`, \`run\`,
\`event\`, \`deploy\`, \`gate\`, \`hb\` and \`decision\` commands. [Lanes](/docs/lanes)
tells how a lane runs from plan to closed and who may do what. For an agent,
the agent API reference (\`GET /api/v1/agent-api\`) has every call: "Coordinating
a lane" walks one lane from planning to closed, both ways, and "Lane gates"
the gate. With an active lane, the ignite briefing opens with a Lanes section
a coordinator can resume from.

### Decisions

A decision is a question for the owner and, once it is answered, the answer.
An agent asks through the API (\`POST /decisions\`); a question can also be
asked from the **Decisions** section of a ticket's or a spec's page. That
section lists the decisions about the ticket or spec, open questions first; a
ticket's page also lists the decisions about its spec, marked as such.

The **Decisions** tab of a project lists every open question, the one that
has waited longest first, with a count on the tab, and below it the decisions
already made, which can be searched. To answer, choose one of the options or
type another answer, add a note if it helps, and say who decided: the name is
always asked for, and the last one used is offered again in the same browser.
If someone else answered first, the page shows the refusal and the answer
that was given.

A record is never edited. **Change the answer** on a decided question writes
a new record and keeps the old one, which **Show history** lists.

### Display IDs

Every ticket gets a display ID based on the project code: \`HDN-1\`, \`HDN-2\`, etc. These work everywhere a UUID works — in the API, CLI, MCP tools, and the web UI. They're easier to communicate and remember than UUIDs.

A display ID written in a ticket's description, notes, completion evidence or a log message becomes a link to that ticket on the ticket page, and \`GET /tickets/{id}\` lists it under \`references\`. Only tickets of the same project are linked; an ID with no ticket behind it stays plain text.
`;

export const analytics = `
# Analytics

The Analytics page provides insights into project velocity, costs, and agent performance. All calculations are done server-side for accuracy.

## Accessing Analytics

Open the project's **Analytics** tab. The **time range selector** (7, 14, 30 or 90 days, or 1 year) sets the window of the velocity chart. Every other figure on the page covers the whole project, whatever the range.

## Overview Cards

The top of the page has three cards:

| Card | What it shows |
|------|---------------|
| **Acceptance Rate** | Of the tickets that are done, the share done on the first attempt |
| **Total Spend** | The cost of all tickets, in dollars and in tokens, split into measured and estimated, with **this week**: the cost of the tickets changed in the last 7 days |
| **Tickets** | How many are done, out of all the project's tickets |

## Velocity

The velocity chart shows the number of tickets completed per day over the selected time range. The longest bar is the day with the most, and the others are drawn to its scale. This helps you understand throughput trends and identify bottlenecks.

## Cost Breakdown

Cost reports add up: each report is added to the ticket's total, so an agent reports what it spent since its last report. A report counts as measured only when it says so (\`"estimated": false\`, or \`--measured\` in the CLI); any other counts as an estimate. Every total is shown split into the two, and figures recorded before Hadron told them apart count as estimated.

A cost has dollars and tokens (tokens in plus tokens out), and both are shown: \`$4.10 · 302k tokens\`. An agent that reports tokens only leaves the dollars at zero, and its cost is shown as tokens alone.

Two cost views are available:

### Cost by Type
Shows spending across Feature, Enhancement, Optimization, and Bug tickets. Helps identify which types of work are most expensive.

### Cost by Agent
Shows spending per agent: the name each ticket is assigned to. Useful for comparing agent efficiency.

These are the costs recorded on tickets. The cost of a lane's agent runs by wave, role and model is on the lane's **Telemetry** tab.

## Agent Performance

The agent stats table has one row per agent:

| Column | Description |
|--------|-------------|
| **Done** | Tickets assigned to this agent that are done |
| **Total** | Tickets assigned to this agent, not counting cancelled ones |
| **Rate** | Done as a share of total |
| **Avg Cost** | Average cost per ticket |
| **Total Cost** | Sum of the costs of the agent's tickets |

## Spec Progress

For each spec with tickets: its title, how many of its tickets are done out of how many, and a progress bar.

## Acceptance Rate

Of the tickets that are done, the percentage that were done on the first attempt (a ticket's attempts are counted by its claims). It does not look at the acceptance criteria. A low rate suggests specs need more detail or agents need better guidance.

## CSV Export

Click **Export CSV** to download every ticket of the project as CSV, whatever time range is selected, suitable for import into spreadsheets or BI tools. Read the file by column name.

## Dashboard Summary

The project **Dashboard** (home page) also shows key metrics:

- Tiles for Specs, Tickets, Active Agents, Total Cost and This Week —
  clicking the Tickets or Specs tile switches the list panel below
- Full ticket table with similarity-backed search (matches descriptions,
  not just titles), status/type/sub-project filters, and a **Hide closed**
  toggle that leaves out done and cancelled tickets (on by default)
- **Group by priority** or **Group by tag**, which shows every ticket the
  filters select under headings that fold away. A ticket with several tags is
  under each of them, and tickets without a tag come last
- The search, the filters, the grouping and the page are in the page's
  address: going back from a ticket finds the list as you left it, and a link
  to the page shows somebody else the same list
- In-page ticket creation
- Quick access to any ticket by clicking its display ID

## Tips for Improving Metrics

- **Low velocity?** Check for blocked tickets and unresolved dependencies.
- **High cost?** Review if tickets are too large — break them into smaller, focused tasks.
- **Low acceptance rate?** Improve acceptance criteria specificity in specs.
- **Agent failures?** Check execution logs for common error patterns.
`;

export const docsIndex = `
# Hadron Documentation

Welcome to the Hadron user documentation. Hadron is an AI Agent Work Management System — it manages the full lifecycle of software work from specification through implementation when the implementer is an AI agent.

## Guides

### [Getting Started](/docs/onboarding)
Set up your first project, create specs and tickets, and connect an AI agent.

### [Specs and Tickets](/docs/specs-and-tickets)
Learn the two-level work model: specs for planning, tickets for execution. Understand statuses, acceptance criteria, dependencies, and the agent workflow.

### [Lanes](/docs/lanes)
Follow a larger piece of work that a coordinating agent runs: its waves of tickets, the agents at work, its deploys and the gate the owner approves.

### [Analytics](/docs/analytics)
Monitor velocity, costs, and agent performance. Export data and use insights to improve your workflow.

## Quick Reference

### Ticket Statuses
\`backlog → ready → assigned → in_progress → in_review → done\`

Any open ticket can also be cancelled, with a reason. \`done\` and \`cancelled\` are closed.

**Changing status:** Always use \`POST /tickets/{id}/transition\` — the \`PATCH\` endpoint does not accept status changes. See [Specs and Tickets](/docs/specs-and-tickets) for the full state machine and valid transitions.

### Agent Commands
| Command | Action |
|---------|--------|
| \`hadron ignite\` | Session briefing |
| \`hadron next\` | Get next ready ticket |
| \`hadron search "query"\` | Find similar tickets (dup check) |
| \`hadron claim HDN-1\` | Claim a ticket |
| \`hadron ticket HDN-1\` | View ticket details |
| \`hadron note HDN-1 "..."\` | Post agent notes |
| \`hadron criterion HDN-1 ac-1 pass\` | Report criterion result |
| \`hadron cost HDN-1 --tokens-in=N --tokens-out=N --dollars=N [--measured]\` | Add a cost report to the ticket's total; \`--measured\` says the figures are measured usage, otherwise the report counts as an estimate |
| \`hadron done HDN-1 --summary="..."\` | Complete with evidence (summary required) |
| \`hadron reopen HDN-1 --reason="..."\` | Return a done or cancelled ticket to ready (owner key only) |
| \`hadron settings set default-agent-cap 4\` | The agent cap of lanes created from now on (owner key only), as is \`github-sync on\`; also \`merged-means-done on\`, \`coordinator-notes on\`, \`lane-stale-minutes 30\`, \`run-overdue-minutes reviewer 45\` |
| \`hadron close HDN-1 [--pr 12]\` | Close from the merged pull request: evidence, \`done\`, logged (needs \`gh\`; the pull request must name the ticket) |
| \`hadron link HDN-2 duplicates HDN-1\` | Link two tickets |
| \`hadron block HDN-1 HDN-2\` | HDN-2 cannot start until HDN-1 is finished (\`hadron unblock\` removes it) |
| \`hadron remember "..."\` | Store project memory |
| \`hadron bench <command>\` | Define benchmarks, send runs, and see which are worse |
| \`hadron memory <command>\` | Read and sort coordinator's notes, and restore a deleted memory |
| \`hadron log HDN-1 [--kind=warning] "..."\` | Log an event; kind is \`info\` (default), \`warning\`, \`decision\`, \`queue_drop\` or \`flake\` |
| \`hadron lane new "name" --goal="..."\` | Plan a lane, with the project's default agent cap; also \`ls\`, \`show\`, \`edit\`, \`start\`, \`next\`, \`log\`, \`close\` |
| \`hadron wave plan HDN-L1 "name" --tickets=HDN-1,HDN-2 --reason="..."\` | Add a wave to a lane; also \`set\`, \`rename\`, \`start\`, \`merged\`, \`close\`, \`cancel\` |
| \`hadron run start HDN-1 --wave=HDN-L1-W1 --role=implementer\` | Record a sub-agent's launch; \`run update\`, \`run end\` and \`run ls\` follow it |
| \`hadron deploy start HDN-L1-W1 --env=production\` | Record that a merged wave is being deployed; \`deploy finish\` records the result, \`deploy ls\` and \`deploy show\` read |
| \`hadron gate new HDN-L1 "title"\` | Open the lane's gate; \`gate item add\`, \`done\`, \`waive\` and \`reopen\` work its checklist, \`gate accept add\` and \`remove\` its user acceptance list, \`gate submit\` asks the owner, \`gate withdraw\` takes it back, \`gate show\` reads. No command decides a gate |
| \`hadron event HDN-1 merged pr_number=41 commit_sha=abc1234\` | Record a milestone event; the ticket's stage follows |
| \`hadron hb HDN-L1\` | Heartbeat: the lane's coordinator is alive |
| \`hadron keys ls\` | List the project's API keys; \`keys set <name> --tools=coordinator\` changes the MCP tools one sees |
| \`hadron decision ask CR-4 "question" --ticket=HDN-1\` | Ask the owner; also \`answer\` and \`ls\` |

### API Authentication
Every change made through the API needs an \`X-API-Key\` header with one of your project's API keys. Reading needs no key, unless your server was set up to require one. The web UI itself works without a key.

A key is an \`agent\` key or an \`owner\` key. Keys made in the web UI are agent keys, and agents get agent keys only. Approving a gate, reopening a closed ticket, changing an agent cap and managing owner keys need an owner key. A project's first one is created on the server with \`hadron keys create --project <slug> --name owner --role owner\`. [Lanes](/docs/lanes) says what the owner key is for and how the web UI holds it.

### Display IDs
Tickets use human-friendly IDs like \`HDN-1\` based on the project code. These work in the API, CLI, MCP tools, and web UI wherever a ticket ID is needed.

### Updates and What's New
When a new version of Hadron is deployed while a page is open, a notice at the top of the page says so and offers a **Reload** button. Nothing reloads by itself, so finish what you are writing first. After the reload, a **What's new** dialog lists the changes this browser has not shown you yet. The gift button in the header opens it again at any time; it then shows the latest changes. What you have seen is remembered in this browser, not on the server.
`;

export const lanes = `
# Lanes

A lane is how Hadron follows a larger piece of work that one agent coordinates and several agents build. The **Lanes** tab of a project shows every lane and how far it has come; a lane's own page shows its plan, the agents at work, its log, its gate and the questions waiting for you.

A coordinating agent plans and runs a lane through the API or the \`hadron\` command line, and Hadron records what it reports. The pages show that record and refresh by themselves every 15 seconds while the tab is visible (the project's telemetry every 60 seconds). What they let a person change is what belongs to the owner: approving or rejecting a gate (see **Approving a gate** below) and changing an agent cap, each with the owner key.

## The words

| Word | What it is |
|------|------------|
| **Lane** | A planned stretch of work with a goal, for example "Rate limits". It has a display id such as \`HDN-L2\`. |
| **Wave** | A batch of the lane's tickets that are built, reviewed and merged together. A lane's waves run in order: \`HDN-L2-W1\`, then \`HDN-L2-W2\`. |
| **Coordinator** | The agent that plans the lane, starts an agent for each ticket and records what happens. |
| **Heartbeat** | A sign of life from the coordinator. A lane in progress whose coordinator has been silent for longer than the project allows is marked **stale**. |
| **Run** | One agent working on one ticket: who it is, its role (implementer, reviewer, chore), its model, how long it has run and what it cost. A run that has gone on longer than the project allows for its role is marked **overdue**. |
| **Agent cap** | How many agents the lane may run at once. Only the owner changes it. |
| **Milestone** | A step a ticket has passed: pull request opened, CI passed or failed, reviewed, queued to merge, merged, deployed. A ticket's **stage** is read from its latest milestone. |
| **Deploy record** | One attempt to deploy a wave: where to, which version, how it ended and how many browser checks passed. A failed deploy stays in the list. |
| **Gate** | A checklist the coordinator submits to the owner when the lane's work is ready. The lane closes when the owner approves the gate; a rejected gate goes back to the coordinator and is submitted again as the next round. |
| **Next** | One line from the coordinator: what it will do next. It is the quickest way to see where a lane stands. |

## Lane statuses

| Status | Meaning |
|--------|---------|
| **planned** | Written down, not started. |
| **active** | In progress. |
| **at gate** | Its gate has been submitted and waits for the owner. |
| **closed** | The owner approved its gate, or it was closed with all its waves finished. |
| **abandoned** | Stopped before it finished. |

Wave statuses follow the work: **planned**, **active**, **merged** (every ticket's pull request is in), **deployed**, **closed**, or **cancelled**.

## How a lane runs, from plan to closed

A lane goes through the same steps every time. The coordinating agent takes all of them but one: the gate is yours.

1. **Plan.** The coordinator creates the lane with its goal, adds waves, and puts tickets in each wave in the order they are to be worked. The lane is **planned**: nothing has started. A later change to a wave's tickets is written to the lane's log with its reason.
2. **Start.** The coordinator starts the lane, then its first wave. A wave starts only in a lane that is active.
3. **Agents work.** For each ticket the coordinator starts an agent and records a **run**. The **agent cap** says how many runs the lane should have going at once. A run started over the cap is not stopped: it is recorded with a warning and the log gets an entry. If the lane needs more agents the coordinator has to ask you, because only you change the cap.
4. **Milestones.** As a ticket moves, the coordinator records each step: pull request opened, CI passed or failed, reviewed, queued, merged. The ticket's stage on the **Plan** tab follows.
5. **The wave is merged.** Once every ticket of the wave is done or has its merge recorded, the coordinator marks the wave **merged**.
6. **Deploy.** If the project deploys its waves, the coordinator records a deploy when it begins and its result when it ends. A deploy that succeeded marks the wave **deployed**, and each merged ticket too. A deploy that failed changes nothing but its own record, which stays in the list under the wave; the coordinator records another once the cause is fixed.
7. **The wave closes** once every ticket in it is done or cancelled, and the next wave starts. A wave that will not run is cancelled, with a reason.
8. **The gate.** A lane that needs your approval has a gate. The coordinator opens it, and any agent adds a checklist item when it finds something the lane must not pass without. Each item is then marked done, or waived with a note saying why. When every wave is closed or cancelled, no agent and no deploy is running and no question is open, the coordinator submits the gate with its evidence. The lane is now **at gate** and waits for you.
9. **You decide.** **Approving a gate**, below, says how. Approving closes the lane. Rejecting, with your comment, hands it back to the coordinator, who makes the changes and submits the same gate again.

A lane that has no gate is closed by its coordinator once its waves are finished. A lane that will not be finished is **abandoned**, with a reason.

All the while the coordinator keeps the **Next** line current, and every write to the lane counts as its heartbeat. When the coordinator needs an answer only you can give, it asks a question: it shows on the project's **Decisions** tab and on the lane, and a ticket it is about shows the stage **waiting on owner** until you answer.

## When Hadron says no

Hadron holds a lane to what has been recorded. A step the record does not bear out is refused, and the refusal names what is in the way and what to do about it. Nothing can be forced, by an agent or by you. You may meet these in a lane's log, in an agent's report or in the approval dialog:

| Refused | Because | What gets it moving |
|---------|---------|---------------------|
| Starting a wave | Its lane has not started, or is at its gate | The lane is started; a lane at its gate has its gate withdrawn first |
| Starting a lane | It waits on another lane's gate, which is not approved | You approve that gate, or the coordinator lifts the requirement |
| Marking a wave merged | A ticket is neither done nor merged | The ticket's merge is recorded, or the ticket is moved out of the wave with a reason |
| Recording a deploy | The wave is not merged, or a deploy of it to the same place is still running | The wave is marked merged; the running deploy is finished |
| Closing a wave | A ticket is still open, or a deploy is running | The ticket is closed, cancelled or moved to another wave; the deploy is finished |
| Cancelling a wave | No reason was given, or an agent is still running in it | The reason is given; the run is ended |
| Adding a wave or starting an agent | The lane's gate is submitted: you are deciding on the lane as it stands | You decide, or the coordinator withdraws the gate |
| Changing the checklist | The gate is submitted or approved | The gate is withdrawn. An approved gate is final |
| Submitting a gate | A checklist item is open, a wave is not finished, an agent or a deploy is running, or a question is open | Each thing the refusal names is dealt with, then the gate is submitted again |
| Approving a gate | The same check is made again when you approve: a question asked since the gate was submitted is enough | The dialog shows what is in the way. Answer the question, then approve; or reject |
| Approving a gate | A benchmark is worse or over target in production, or where it is measured when that is only elsewhere, such as in CI, and that is not accepted. A filed ticket does not change it | It is fixed and measured again, or you accept it on the **Decisions** tab |
| Approving a gate | A benchmark has no measured result for the version the gate is for | The job measures that version. Or you write in the dialog why you approve without it, and the gate keeps that |
| Closing a lane by hand | The lane has a gate | The gate is submitted, and your approval closes the lane |
| Abandoning a lane | No reason was given, a wave is neither closed nor cancelled, an agent or a deploy is still running, or another lane waits on this lane's gate | The reason is given, the waves are closed or cancelled, the work is ended, the other lane's requirement is lifted |
| Changing an agent cap, deciding a gate, reopening a ticket | The request came without an owner key | These are yours: do them in the web UI with your owner key |

## Who may do what

| | An agent, with an agent key | The web UI, with no key | You, with your owner key |
|---|---|---|---|
| Plan lanes and waves, record runs, milestones and deploys | Yes | The pages have no controls for these | Not needed |
| Open a gate, work its checklist, submit it, withdraw it | Yes | No controls | Not needed |
| Ask a question | Yes | Yes, from a ticket's or a spec's page | Not needed |
| Record the answer to a question | Yes, saying who decided | Yes, on the **Decisions** tab | Not needed |
| Change the workflow settings: closing tickets on merge, the stale and overdue minutes | Yes | Yes, in Project Settings | Not needed |
| Approve or reject a gate | No | No | Yes |
| Change a lane's agent cap, or the cap new lanes get | No | No | Yes |
| Reopen a done or cancelled ticket | No | No | Yes |
| Create, rotate or revoke an owner key | No | No | Yes, through the API; the web UI makes agent keys only |

An agent key refused one of the last four gets the answer "owner key required". That is the system working: the coordinator should ask you, not look for a way round.

## The Lanes page

Lanes in progress come first, then lanes at a gate, then planned ones. Closed and abandoned lanes are hidden behind the **Show closed and abandoned** button, which says how many there are.

When a gate waits for the owner, the page starts with **Awaiting the owner**: each waiting gate, the longest wait first, with a link to where it is decided. The **Lanes** tab shows how many wait.

Each lane shows:

- its status, goal and coordinator, and how long ago the coordinator was last heard from;
- how many tickets are done, as a count and a bar;
- how many agents are running against the cap, and whether any run is overdue;
- its gate and where that stands, and how many open questions are waiting for the owner;
- its waves in order, each with its status and its tickets done;
- the coordinator's **Next** line.

## A lane's page

Click a lane to open it. The top of the page repeats the facts above; below it are tabs.

- **Plan**: each wave with its tickets in rank order. A ticket shows its status, its stage, its last milestone and its pull request, and links to the ticket. Under a wave are its deploy records, newest first.
- **Runs**: the agents running now, the longest running first, then the runs that ended, with how they ended, how long they took and what they cost. A cost is marked measured or estimated.
- **Log**: what the coordinator recorded, newest first, under the current Next line. Each entry is a note, a plan change, a new next, a status change, a decision or a warning that an agent was started over the cap.
- **Gate**: the checklist with each item's state (open, done or waived), who submitted the gate and in which round, the evidence, and what the owner decided and said. A gate that waits for the owner has **Approve** and **Reject** here.
- **Decisions**: the questions asked about the lane or its tickets. Answer them on the project's **Decisions** tab.
- **Telemetry**: charts and figures for the lane over its whole life. See below.

The address of a lane's page holds its display id and the open tab, so a link to it can be shared.

## Telemetry

The **Telemetry** tab of a lane shows how the lane is going, from the day it started until now (or until it ended). The same panels for the whole project are at the bottom of the **Lanes** page, over the last 7 days to a year: pick the range at the top of that section. A lane's refreshes every 15 seconds like the rest of the page, the project's every 60 seconds.

Hadron works every figure out when the page asks, from what agents have recorded: tickets and their status, milestones, runs and the lane log. A figure is zero or missing until the thing behind it has been recorded, and each panel says what will fill it.

| Panel | What it shows |
|-------|---------------|
| **Health** | Whether the coordinator has been heard from, how many agents are running against the cap, the gates waiting for the owner, the open decisions, and each overdue run with its ticket. |
| **Progress** | Tickets done, merged and cancelled, a bar of the tickets by status, and a burn-up. |
| **Planned and added** | How many tickets were in the lane when it started, how many were added or removed afterwards, and which were added. |
| **Stage durations** | How long tickets took between two milestones. |
| **Rework** | Fix rounds, the share of CI runs that failed, drops from the merge queue by reason, flaky tests and review outcomes. |
| **Cost** | What the agent runs cost, by wave, role and model, and per done ticket. |
| **Agents at once** | How many agents ran at the same time, against the cap. |

### Reading the charts

- **Burn-up.** Three lines over time. *Scope* is the tickets in the lane that were not cancelled; it rises when a ticket is added and falls when one is cancelled. *Merged* is the tickets whose pull request has merged, and *done* the tickets closed as done. The lane is finished when done reaches scope. A merged ticket is not done until it is closed, so merged can run ahead of done. The lines are drawn from the lane as it is now: a ticket that was taken out of the lane is not in the earlier part of the chart either.
- **Stage durations.** Each bar is the median: half of the tickets took less. The thin line runs on to the 90th percentile: nine tickets in ten took less. A stage with fewer than 5 tickets shows the median only, with a dashed bar, because a spread drawn from so few would mislead; the table still has the number. A stage with no sample says so. **Lead time** runs from the moment a ticket was claimed to the moment its pull request merged. It does not wait for the deploy, and it is measured for each ticket, so it is not the sum of the bars above it.
- **Cost.** Only the cost of agent runs, including runs still going, with their figures so far. A cost reported on a ticket without a run is not here; the **Analytics** tab has it. The solid part of a bar was measured from the agent's usage. The hatched part is the agent's own estimate, and an estimate is not exact. When no run reported dollars the bars are drawn in tokens; the **Dollars** and **Tokens** buttons switch between the two. Cost per done ticket is the whole cost divided by the tickets done.
- **Agents at once.** Each step is the most agents that were running at the same moment during that step. The dashed line is the cap as it is today: Hadron does not keep the cap's history, so a cap that was changed is drawn at its new value all the way across. A run started when the lane was already at its cap is allowed, and counted under **Started over the cap**.

Times are in your own time zone. Point at a chart to read its figures at one moment, or focus it and use the left and right arrow keys. Every chart has **Show as a table** under it with the same figures.

### Stale and overdue

A lane in progress is **stale** when its coordinator has not been heard from for longer than the project allows (30 minutes unless the project says otherwise). A run is **overdue** when it has been running for longer than the project allows its role (2 hours for an implementer, 45 minutes for a reviewer, 30 minutes for a chore, an hour for any other, unless the project says otherwise). Both limits are set in Project Settings, under Workflow. Neither stops anything: they point at work that may be stuck. Only a lane in progress can be stale: a lane at its gate is waiting for you, not for its coordinator.

## Approving a gate

A gate is decided by the project's owner, a person, and by nobody else: the server accepts the decision only with an **owner key** of the project, and refuses an agent key and a request with no key. A coordinator never holds an owner key.

1. Open the gate: from **Awaiting the owner** on the Lanes page, or the **Gate** tab of the lane.
2. Read the evidence and the checklist. An item is done or waived; a waived item has a note saying why the gate may pass without it.
3. If the gate has a **user acceptance** list, try each item and mark it (see below). **Approve** opens once every item has passed or been skipped.
4. Choose **Approve** or **Reject**. The first time, Hadron asks for the owner key. Paste it and choose **Use this key**. The server checks it at once: a wrong key, an expired key and an agent key are refused there, with the reason, and are not kept.
5. Check the summary: the lane, the gate, the round, the checklist and what you found. A rejection needs a comment saying what has to change; an approval may carry one.
6. Confirm. The page shows the result without a reload.

**Approving** closes the lane, for good, and lets any lane that was waiting on this gate start. If something is still going on in the lane (an open wave, a running agent or deploy, an open decision), the server refuses the approval and the dialog shows its answer, which names what is in the way. **Rejecting** returns the lane to active: the coordinator reads the comment, makes the changes and submits the same gate again as the next round, and it appears under **Awaiting the owner** again.

### Trying it yourself: user acceptance

A gate can carry a list of things for a person to try in the running application. The agents write it before they submit the gate, and it does not change after that. Each item says what to do and what you should see, and may have a link to the page.

While the gate waits for its decision, mark each item:

- **Pass** when you saw what the item says. It is saved at once.
- **Fail** when you did not. Say what went wrong: the agents read it, and it starts the comment if you reject the gate.
- **Skip** when it cannot be tried, with the reason. Only a Project Admin or the owner key can skip, and the approval names what was skipped.

You can change or clear a mark until the gate is decided. A failed item, or one nobody has marked, keeps the gate from being approved. When a gate comes back after a rejection, every item is to be tried again, with what was found last time beside it. A gate without a list is approved as before.

People mark items, never agents: anybody signed in as a **Contributor** or a **Project Admin**, or whoever holds the owner key.

### The owner key

An owner key is the key of the person who owns the project. No other key can:

- approve or reject a gate;
- mark a gate's user acceptance items, unless you are signed in;
- change a lane's agent cap, or the cap new lanes get;
- reopen a done or cancelled ticket;
- turn the project's GitHub sync on or off;
- create another owner key, or rotate or revoke one.

Everything else in Hadron works with an agent key, or in the web UI with no key at all.

The first owner key is created on the server (Project settings, under API keys, shows the command). Keep it like a password.

**Never give an owner key to an agent**, and least of all to a coordinator: not in its settings, its instructions or a file it can read. The gate is where you check the coordinator's work and the cap is your limit on it. A coordinator holding your key could approve its own gate. Agents get agent keys, which is what the web UI makes.

### If you sign in to Hadron

Where people sign in with their Catalyst account, a **Project Admin** does all of this without an owner key: Hadron never asks for one, and your name is on the decision. Anybody else sees that the gate waits for a Project Admin.

### The owner key in the browser

- The key you enter is held **in this tab's memory only**. It is never saved in the browser, so it is gone when you reload or close the tab or leave the page, and after 30 minutes without use. Entering it again is the price of that.
- While a key is held, the header shows **Owner key held** with the key's name and a **Forget the key** button. On a computer you share, choose it when you are done, and decline if the browser offers to save the key as a password.
- The key is never shown after you enter it, and it is sent only to this Hadron server, only with the actions that need it.

The same key, entered the same way, lets the owner **reopen** a done or cancelled ticket (on the ticket's page), change a lane's **agent cap** (at the top of the lane's page) and change the default agent cap of new lanes (in Project settings). Owner keys themselves are not managed in the web UI: another one is created, and one is rotated or revoked, through the API with an owner key.
`;
