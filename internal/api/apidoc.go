package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/openapi"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/version"
)

// This file is where the OpenAPI document (GET /api/v1/openapi.json) is put
// together. Three things go into it, and only the third is written by hand:
//
//   - Paths, methods and who may call each come from walking the router
//     (Routes), so a route that is served is in the document and nothing else
//     is.
//   - Schemas come from the Go structs by reflection (internal/openapi).
//   - Which struct a route decodes and which it answers with cannot be read
//     off an http.HandlerFunc, so routeDocs says it, once per route.
//
// Tests hold routeDocs to the code: a route without an entry fails, an entry
// without a route fails, an entry whose Body is not the struct the handler
// decodes into fails, and every response the API test suite receives is
// checked against what the entry promises.

const (
	apiPrefix      = "/api/v1"
	projectPath    = apiPrefix + "/projects/{slug}"
	ticketPath     = projectPath + "/tickets/{ticketID}"
	decisionPath   = projectPath + "/decisions/{decisionID}"
	lanePath       = projectPath + "/lanes/{laneID}"
	wavePath       = projectPath + "/waves/{waveID}"
	gatePath       = projectPath + "/gates/{gateID}"
	acceptancePath = projectPath + "/gate-acceptance/{acceptanceID}"
	memoryPath     = projectPath + "/memories/{memoryID}"

	benchmarkPath    = projectPath + "/benchmarks/{benchmarkRef}"
	benchmarkRunPath = projectPath + "/benchmark-runs/{benchmarkRunID}"
)

// routeDoc is what the document says about one route beyond what the router
// and the structs already say.
type routeDoc struct {
	Summary     string
	Description string
	// Body is the struct the handler decodes the request body into.
	// OptionalBody says the handler also accepts a request without one.
	Body         reflect.Type
	OptionalBody bool
	// Data is what the handler writes under "data". With Page it is one item
	// of a paginated list. A route with neither Data nor Media answers 204.
	Data reflect.Type
	Page bool
	// Status is the success status; 200 when left out (204 without a body).
	Status      int
	AlsoSuccess []int
	Query       []openapi.Param
	Headers     []openapi.Param
	// Media are success bodies outside the JSON envelope.
	Media []openapi.Media
	// Errors are error statuses beyond the ones every route of its shape has
	// (see errorStatuses).
	Errors []int
}

func typeOf[T any]() reflect.Type { return openapi.TypeOf[T]() }

var (
	ticketType    = typeOf[models.Ticket]()
	markdownMedia = openapi.Media{ContentType: "text/markdown", Schema: &openapi.Schema{Type: "string"}}
	csvMedia      = []openapi.Media{{ContentType: "text/csv", Schema: &openapi.Schema{Type: "string"}}}
	formatQuery   = openapi.Param{Name: "format", Enum: []string{"json"}, Description: "json returns the document in the JSON envelope, as data.content, instead of as Markdown."}
	actorQuery    = openapi.Param{Name: "agent_id", Description: "Who is deleting it, kept on the record as deleted_by. The key's agent label or name when left out."}
)

// telemetryDefinitions says what the figures of a telemetry answer mean. The
// reference (GET /api/v1/agent-api, "Telemetry") says it at length.
const telemetryDefinitions = "A ticket is in a lane when a wave of the lane that is not cancelled holds it. " +
	"stages: each is the time from an instant to the first event of a kind at or after it, one sample per ticket at most, with count, p50_seconds and p90_seconds: " +
	"build (the claim or the first implementer run's start, whichever is earlier, to pr_opened), pr_to_ci_pass (first pr_opened to a ci pass), review (that ci pass to an approved review), " +
	"merge_queue (first merge_queued to merged), merged_to_deployed (first merged to deployed), lead_time (the build's start to merged). A ticket that lacks either end of an interval gives it no sample. " +
	"cost is the cost of agent runs, running ones included, with count the number of runs; cost reported on a ticket without a run is not in it. " +
	"The two series, progress.burn_up and concurrency.series, have a point every window.bucket_seconds, 60 buckets at most."

const bulkAnswer = "The answer is 200 with one result per ticket, also when some or all were refused: a refusal on one ticket does not stop or undo the others, so read failed and the results. A request that is wrong as a whole is 400 and changes nothing."

// The query parameters a route accepts are handlers.QueryParams, the table
// the server enforces: a name that is not there is refused with 400. That
// table gives the document each parameter's name, the range of an integer and
// the values of an enum. A Query list in routeDocs only describes those
// parameters (what one means, and a type the table does not hold: a UUID, a
// time, a comma-separated list); queryOf fails the build of the document when
// the two disagree about which parameters a route has.

// pageQuery describes the parameters of a paginated list.
var pageQuery = []openapi.Param{
	{Name: "page", Description: "The page to return. 1 when left out."},
	{Name: "per_page", Description: "Items per page. 50 when left out."},
}

// auditQuery describes the parameters handlers.auditFilter reads.
var auditQuery = []openapi.Param{
	{Name: "person", Description: "Entries of who did it: a user id, or a part of the name the entry has. At most 200 characters."},
	{Name: "action", Description: "Entries of this action."},
	{Name: "after", Type: typeOf[time.Time](), Description: "At or after this time: an RFC 3339 timestamp or a date (2026-01-31, midnight UTC)."},
	{Name: "before", Type: typeOf[time.Time](), Description: "Before this time."},
}

var auditProjectQuery = openapi.Param{Name: "project", Description: "Entries of this project, which may be deleted: its id, or its slug. Two projects may have had one slug, one after the other; the id tells them apart."}

const (
	auditSays = "It has what people do beyond the work itself: signing in and out, members, keys, settings, gate decisions, reopening, erasing notes, creating, archiving and deleting projects, and a Hadron Admin's visit to a project they are no member of. " +
		"An API key cannot read it. detail has ids, names and codes, and never a key or a token. "
	auditExportSays = "The columns are named as the fields are, and detail is JSON. A text that a spreadsheet would take for a formula has an apostrophe before it. " +
		"The entries come as they are read, however many there are; if reading fails half way the connection is cut, so a file that ends without an error is whole."
)

const (
	notesSay        = "In a project whose setting coordinator_notes is on, memories are coordinator's notes and carry the fields from display_id on; in any other those are left out. "
	onlyNotes       = "409 NOTES_OFF in a project whose setting coordinator_notes is off."
	coordinatorSays = "An API key must say that it is the coordinator's with as_coordinator, or gets 403 COORDINATOR_REQUIRED; a person in the web UI need not. "
)

const (
	looserSays = "Anyone who works in the project may make a baseline, a limit or a target stricter. What makes one looser is 403 APPROVAL_REQUIRED without approved_by, the Project Admin or owner who approved it. " +
		"The caller is kept beside it as entered_by. Somebody signed in approves in their own name, and has to be a Project Admin; with nobody signed in, a browser needs an owner key; a personal key cannot approve. "
	standingSays = "How it stands is worked out when it is read, from the benchmark's own newest result in the environment with the current method. A newer run without the benchmark says nothing about it. Voided runs and history are left out, and results with too few samples are passed over. worse_in and over_target_in name every environment where it is worse or over target, so that a newer run in another hides none; they do so for a benchmark that is switched off too. flags has the open flags of an active one: an environment where it is worse or over target, the decision that asks what to do, and the ticket or the acceptance it was answered with. "
)

// environmentQuery describes the environment parameter of a benchmark's reads.
func environmentQuery(says string) openapi.Param {
	return openapi.Param{Name: "environment", Description: says}
}

// ignoredPageQuery describes page and per_page where the server takes them
// and they change nothing.
var ignoredPageQuery = []openapi.Param{
	{Name: "page", Description: "Accepted, so that the query string of GET /tickets can be sent as it is. It does not change a count."},
	{Name: "per_page", Description: "Accepted, as page is. It does not change a count."},
}

// withPagination returns params followed by page and per_page, in a slice of
// its own.
func withPagination(params ...openapi.Param) []openapi.Param {
	out := make([]openapi.Param, 0, len(params)+len(pageQuery))
	return append(append(out, params...), pageQuery...)
}

// ticketFilterQuery describes the parameters handlers.parseTicketFilter
// reads, for GET /tickets, /tickets/count and /tickets/summary.
var ticketFilterQuery = []openapi.Param{
	{Name: "status", Type: typeOf[models.TicketStatus](), List: true, Description: "Tickets in any of these statuses."},
	{Name: "type", Type: typeOf[models.TicketType](), List: true, Description: "Tickets of any of these types."},
	{Name: "ticket_type", Type: typeOf[models.TicketType](), List: true, Description: "Another name for type."},
	{Name: "priority", Type: typeOf[models.Priority](), List: true, Description: "Tickets of any of these priorities."},
	{Name: "stage", Type: typeOf[models.Stage](), List: true, Description: "Tickets in any of these stages. The stage is derived from a ticket's latest milestone event and its open decisions; a ticket with no stage matches none."},
	{Name: "spec_id", Description: "Tickets of this spec: its display id, such as HDN-S3, or its UUID."},
	{Name: "sub_project_id", Type: typeOf[uuid.UUID](), Description: "Tickets of this sub-project."},
	{Name: "assigned_to", Description: "Tickets assigned to this agent, with a key of the project or a personal one."},
	{Name: "label", List: true, Description: "Tickets carrying every one of these labels."},
	{Name: "search", Description: "A plain substring of the title, the display id or the description."},
	{Name: "q", Description: "Free text, matched the way /tickets/search matches it. The list is not ranked by score."},
	{Name: "created_after", Type: typeOf[time.Time](), Description: "Created at or after this time. A time is an RFC 3339 timestamp or a date (2026-01-31, midnight UTC)."},
	{Name: "created_before", Type: typeOf[time.Time](), Description: "Created before this time."},
	{Name: "closed_after", Type: typeOf[time.Time](), Description: "Closed (done or cancelled) at or after this time."},
	{Name: "closed_before", Type: typeOf[time.Time](), Description: "Closed before this time."},
	{Name: "updated_after", Type: typeOf[time.Time](), Description: "Updated at or after this time."},
	{Name: "sort", Enum: ticketSortColumns(), Description: "The column to sort by; created_at when left out. Tickets without the sorted timestamp come last."},
	{Name: "order", Enum: []string{"asc", "desc"}, Description: "desc when left out."},
	{Name: "lane", Description: "Tickets held by any wave of this lane: its display id, such as HDN-L3, or its UUID. A lane the project does not have selects nothing."},
	{Name: "wave", Description: "Tickets held by this wave, whatever its status: its display id, such as HDN-L3-W2, or its UUID."},
}

// ticketSortColumns lists the columns GET /tickets can sort by.
func ticketSortColumns() []string {
	columns := make([]string, 0, len(models.TicketSortColumns))
	for c := range models.TicketSortColumns {
		columns = append(columns, c)
	}
	sort.Strings(columns)
	return columns
}

// queryOf returns the query parameters of a route: the ones the server
// accepts, each with the description routeDocs gives it. It also returns
// what is wrong: an accepted parameter with no description, and a described
// parameter the server refuses.
func queryOf(key string, described []openapi.Param) ([]openapi.Param, []string) {
	var out []openapi.Param
	var problems []string
	accepted := map[string]bool{}
	for _, allowed := range handlers.QueryParams[key] {
		accepted[allowed.Name] = true
		param := openapi.Param{Name: allowed.Name}
		found := false
		for _, d := range described {
			if d.Name == allowed.Name {
				param, found = d, true
			}
		}
		if !found {
			problems = append(problems, fmt.Sprintf("%s accepts the query parameter %s, which its entry in routeDocs does not describe", key, allowed.Name))
		}
		if allowed.Max > 0 {
			param.Type, param.Min, param.Max = nil, allowed.Min, allowed.Max
		}
		if allowed.Enum != nil {
			param.Type = reflect.TypeOf(allowed.Enum)
		}
		out = append(out, param)
	}
	for _, d := range described {
		if !accepted[d.Name] {
			problems = append(problems, fmt.Sprintf("routeDocs describes the query parameter %s of %s, which the server refuses", d.Name, key))
		}
	}
	return out, problems
}

// routeDocs is keyed by method and route pattern, as the router has them.
var routeDocs = map[string]routeDoc{
	// Reference and instance-wide reads.
	"GET " + apiPrefix + "/version": {
		Summary: "The version and commit of the running server",
		Data:    typeOf[version.Info](),
	},
	"GET " + apiPrefix + "/me": {
		Summary: "Who is signed in to the web UI",
		Description: "For the web UI. sign_in is the server's sign-in mode: with off nobody signs in, and user is always absent. " +
			"With required, every other route but the references, /version and /metrics needs a session or a key. With a session cookie, user is the signed-in person. An API key is not a person, so with one user is absent.",
		Data: typeOf[handlers.Me](),
	},
	"GET " + apiPrefix + "/openapi.json": {
		Summary:     "This document",
		Description: "The OpenAPI description of every route under /api/v1, generated from the server's router and structs. It is not wrapped in the {data, meta} envelope.",
		Media:       []openapi.Media{{ContentType: "application/json", Schema: &openapi.Schema{Type: "object", AdditionalProperties: &openapi.Schema{}}}},
	},
	"GET " + apiPrefix + "/agent-api": {
		Summary: "The compact REST reference for agents, as Markdown",
		Query:   []openapi.Param{formatQuery},
		Data:    typeOf[models.MarkdownDocument](),
		Media:   []openapi.Media{markdownMedia},
	},
	"GET " + apiPrefix + "/onboarding": {
		Summary: "The getting-started guide, as Markdown",
		Query:   []openapi.Param{formatQuery},
		Data:    typeOf[models.MarkdownDocument](),
		Media:   []openapi.Media{markdownMedia},
	},
	"GET " + apiPrefix + "/activity": {
		Summary: "Recent agent activity across projects",
		Description: "events, active_tickets and agents are the recent log entries, the tickets being worked on and who is working. " +
			"timeline is the feed, newest first: log entries (without the ones that mirror a milestone event), milestone events, agent runs starting and ending with role and model, and the lane-log entries worth attention (a gate submitted, approved, rejected or withdrawn; a deploy succeeded, failed or rolled back; the coordinator changed; the agent cap exceeded). Each row names the ticket or the lane it links to. " +
			"Entries about one ticket, or one run with no ticket, that follow each other by no more than two minutes are one row, the newest, with the others in its earlier; lane rows are never folded. " +
			"attention lists what is wrong now: the stale lanes and the overdue runs, by each project's own thresholds. Somebody signed in to the web UI gets the projects they have a role in, and where sign-in is required an API key gets its own.",
		Query: []openapi.Param{
			{Name: "limit", Description: "How many events, tickets and timeline rows to return. 50 when left out."},
			{Name: "projects", List: true, Description: "Only these project slugs. Left out, every project."},
		},
		Data: typeOf[models.ActivityFeed](),
	},
	"GET " + apiPrefix + "/metrics": {
		Summary: "Prometheus metrics for every project, as text",
		Description: "The one success of this API that is not JSON: the answer is the Prometheus text exposition format (text/plain; version=0.0.4), with no {data, meta} envelope, for a Prometheus scrape. Its errors are the JSON error envelope. " +
			"The metrics are hadron_lanes, hadron_lane_stale, hadron_agent_runs_running, hadron_agent_runs_overdue, hadron_lane_agent_cap, hadron_gates_awaiting_owner, hadron_decisions_open, " +
			"hadron_agent_run_tokens_total, hadron_agent_run_dollars_total, hadron_ticket_events_total and hadron_stage_seconds (a summary over the last 7 days); each has a HELP line that defines it. " +
			"Labels are project (the slug), lane (the display id), status, role, model, type, result, stage and quantile: no ticket id, title or agent name. " +
			"It is open unless the server runs with HADRON_METRICS_TOKEN set; then it takes that token as Authorization: Bearer <token>, and anything else is 401. On a server that requires sign-in it is refused until a token is set. A project API key is not a metrics token. " +
			"One read of the database answers every scrape for 10 seconds, so scrape no more often than that. 503 METRICS_UNAVAILABLE when the figures cannot be read within 5 seconds.",
		Headers: []openapi.Param{{Name: "Authorization", Description: "Bearer <token>, only when the server runs with HADRON_METRICS_TOKEN. Without a token configured the header is refused, as it is everywhere else."}},
		Media:   []openapi.Media{{ContentType: "text/plain", Schema: &openapi.Schema{Type: "string"}}},
		Errors:  []int{http.StatusServiceUnavailable},
	},

	// Projects.
	"GET " + apiPrefix + "/projects": {
		Summary:     "List projects",
		Description: "Somebody signed in to the web UI gets the projects they have a role in, with that role in your_role, and a Hadron Admin gets every one. Where sign-in is required, an API key gets its own project. Archived projects are left out.",
		Query:       withPagination(openapi.Param{Name: "archived", Description: "true lists the archived projects, and only those."}),
		Data:        typeOf[models.Project](), Page: true,
	},
	"POST " + apiPrefix + "/projects": {
		Summary: "Create a project",
		Description: "The answer carries the project's first API key in api_key, and its id in key_id. The key is shown this once; it is an agent key, and it belongs to the project. A provisioning key may create a project too, and later revoke that key by its id. " +
			"settings takes what PATCH takes, but settings.default_agent_cap only as the default, 3: a new project has no owner key yet, so another number is 403 OWNER_KEY_REQUIRED and the owner sets it afterwards.",
		Body: typeOf[models.CreateProjectRequest](),
		Data: typeOf[models.ProjectWithKey](), Status: http.StatusCreated,
		Errors: []int{http.StatusForbidden, http.StatusConflict},
	},
	"GET " + projectPath: {
		Summary:     "Get a project",
		Description: "settings carries every setting with the value in effect: merged_means_done, github_sync, lane_stale_minutes, each role of run_overdue_minutes and default_agent_cap have their defaults when the project never set them.",
		Data:        typeOf[models.Project](),
	},
	"PATCH " + projectPath: {
		Summary: "Change a project",
		Description: "Only the fields sent change, and within settings only the settings sent: one that is left out is kept, and run_overdue_minutes is merged role by role. " +
			"A threshold outside 1 to 10080 minutes is 400 naming the setting. An agent key and the web UI may set merged_means_done and the thresholds; " +
			"settings.github_sync, which lets the GitHub sync job record this project's pull requests as events (and so, with merged_means_done, close its tickets), is the owner's: a value other than the one in effect takes an owner key (403 OWNER_KEY_REQUIRED otherwise). " +
			"settings.default_agent_cap, the agent cap a new lane gets (1 to 100, 3 by default), is the owner's: a number other than the one in effect takes an owner key (403 OWNER_KEY_REQUIRED otherwise, and nothing in the request is stored). " +
			"Changing it changes the lanes created afterwards and no lane that exists.",
		Body:   typeOf[models.UpdateProjectRequest](),
		Data:   typeOf[models.Project](),
		Errors: []int{http.StatusForbidden, http.StatusConflict},
	},
	"DELETE " + projectPath: {
		Summary: "Delete a project and everything in it",
		Description: "It cannot be undone. A Hadron Admin who is signed in deletes only an archived project (409 PROJECT_NOT_ARCHIVED otherwise) and sends its name in confirm. " +
			"With no session it is as it was: a key of the project, or the web UI, deletes it. On a server where people sign in, that no longer goes for an archived project (409 PROJECT_ARCHIVED).",
		Query:  []openapi.Param{{Name: "confirm", Description: "The project's name, exactly. Required of a signed-in person; when it is sent it must match."}},
		Errors: []int{http.StatusForbidden, http.StatusConflict},
	},
	"POST " + projectPath + "/archive": {
		Summary:     "Archive a project",
		Description: "It becomes read-only, over REST and MCP and for its own keys: a write is 409 PROJECT_ARCHIVED. It leaves the project list, the activity feed, the suggestions and the metrics, and is still read under its own address. Nothing in it changes. For a signed-in Hadron Admin; without sign-in, for a key of the project or the web UI.",
		Data:        typeOf[models.Project](),
		Errors:      []int{http.StatusForbidden, http.StatusConflict},
	},
	"POST " + projectPath + "/restore": {
		Summary:     "Restore an archived project",
		Description: "Everything is as it was when it was archived. For whoever may archive it.",
		Data:        typeOf[models.Project](),
		Errors:      []int{http.StatusForbidden, http.StatusConflict},
	},

	// Who still calls without signing in.
	"GET " + apiPrefix + "/unsigned-callers": {
		Summary: "List what requests with neither a session nor a key still get",
		Description: "For a signed-in Hadron Admin. While sign-in is optional, every such request that is served is counted by route and client; with HADRON_AUTH_MODE=required each would be refused. A request with a key that no longer works counts too, where the key is not looked at yet, and so does a scrape of /metrics while the server has no HADRON_METRICS_TOKEN. " +
			"The report has no address, person, project or key: client is the name of the program from its User-Agent header, or browser, unnamed or other. A client chooses that name, so it is a hint and not proof. " +
			"50 clients are told apart, about, and any more are counted as other. A row goes 30 days after the last such request.",
		Data: typeOf[handlers.UnsignedCallers](),
	},

	// The audit log.
	"GET " + apiPrefix + "/audit": {
		Summary: "List the audit log, the newest entry first",
		Description: "For a signed-in Hadron Admin: every entry, those of no project and of deleted projects included. " + auditSays +
			"Entries are removed once they are older than the server keeps them, 365 days unless its operator set another number.",
		Query: withPagination(append([]openapi.Param{auditProjectQuery}, auditQuery...)...),
		Data:  typeOf[models.AuditEntry](), Page: true,
	},
	"GET " + apiPrefix + "/audit/export": {
		Summary:     "Export the audit log as CSV",
		Description: "For a signed-in Hadron Admin, with the filters of GET /audit. " + auditExportSays,
		Query:       append([]openapi.Param{auditProjectQuery}, auditQuery...),
		Media:       csvMedia,
	},
	"GET " + projectPath + "/audit": {
		Summary: "List what the audit log has about the project, the newest entry first",
		Description: "For a signed-in Project Admin. Entries go by the project and not by its slug: those of a deleted project that had the same slug are not among them, and neither are those of no project, such as signing in. " +
			auditSays,
		Query: withPagination(auditQuery...),
		Data:  typeOf[models.AuditEntry](), Page: true,
	},
	"GET " + projectPath + "/audit/export": {
		Summary:     "Export what the audit log has about the project as CSV",
		Description: "For a signed-in Project Admin, with the filters of the project's /audit. " + auditExportSays,
		Query:       auditQuery,
		Media:       csvMedia,
	},

	// Provisioning keys.
	"GET " + apiPrefix + "/provisioning-keys": {
		Summary:     "List provisioning keys, by prefix; secrets are never returned",
		Description: "For a signed-in Hadron Admin.",
		Data:        typeOf[[]models.ProvisioningKey](),
		Errors:      []int{http.StatusForbidden},
	},
	"POST " + apiPrefix + "/provisioning-keys": {
		Summary: "Create a provisioning key",
		Description: "For a signed-in Hadron Admin. Such a key creates projects, each with its first API key, and revokes the keys it made. It does nothing else: any other request with it, a read or one to /mcp included, is 403 PROVISIONING_KEY_REFUSED. " +
			"The secret is in provisioning_key and is shown this once. expires_at is required, 365 days from now at most; make a new key before then.",
		Body: typeOf[models.CreateProvisioningKeyRequest](),
		Data: typeOf[models.ProvisioningKeyWithSecret](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"DELETE " + apiPrefix + "/provisioning-keys/{keyID}": {
		Summary:     "Revoke a provisioning key",
		Description: "For a signed-in Hadron Admin. The projects it created and their keys stay.",
	},
	"DELETE " + apiPrefix + "/provisioned-keys/{keyID}": {
		Summary:     "Revoke a project's API key with the provisioning key that made it",
		Description: "keyID is the key_id that creating the project returned. Any other key is 404. It may be the project's only key, and the project may be archived; a Project Admin makes the project another. Only a provisioning key may call this (403 PROVISIONING_KEY_REQUIRED).",
	},

	// API keys.
	"GET " + projectPath + "/members": {
		Summary:     "List who has which role in the project",
		Description: "People and Catalyst groups. A group that Catalyst no longer has is marked missing. For Project Admins.",
		Data:        typeOf[[]models.Member](),
	},
	"POST " + projectPath + "/members": {
		Summary:     "Give a person or a Catalyst group a role",
		Description: "principal_id is Catalyst's id, as the search returns it. A person's role is the highest of their own and their groups'.",
		Body:        typeOf[models.AddMemberRequest](),
		Data:        typeOf[models.Member](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/members/search": {
		Summary:     "Search Catalyst's people and groups by a part of a name or an email",
		Description: "At most 10 of each; more says there are others.",
		Query:       []openapi.Param{{Name: "q", Required: true, Description: "2 to 100 characters."}},
		Data:        typeOf[models.Candidates](),
	},
	"PATCH " + projectPath + "/members/{memberID}": {
		Summary: "Change a member's role",
		Body:    typeOf[models.UpdateMemberRequest](),
		Data:    typeOf[models.Member](),
	},
	"DELETE " + projectPath + "/members/{memberID}": {
		Summary:     "Take a member out of the project",
		Description: "The last Admin can be taken out too: Hadron Admins keep the project.",
	},
	"GET " + projectPath + "/keys": {
		Summary:     "List API keys, by prefix; secrets are never returned",
		Description: "Somebody signed in sees their own, and a Project Admin every key of the project. With an API key, or nobody signed in, it is the project's own keys.",
		Data:        typeOf[[]models.APIKey](),
	},
	"POST " + projectPath + "/keys": {
		Summary:     "Create an API key",
		Description: "The secret is in api_key and is shown this once. personal makes a key of your own, for somebody signed in: it never does more than they may, and expires after 90 days unless expires_at says otherwise, 365 at most. An owner key is created only with an owner key.",
		Body:        typeOf[models.CreateAPIKeyRequest](),
		Data:        typeOf[models.APIKeyWithSecret](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict, http.StatusServiceUnavailable},
	},
	"PATCH " + projectPath + "/keys/{keyID}": {
		Summary:     "Change the MCP tools a key sees",
		Description: "The secret, role, label and expiry stay. A read-only key has the reader tools and takes no others. An owner key is changed only with an owner key, and a personal key only by its owner.",
		Body:        typeOf[models.UpdateAPIKeyRequest](),
		Data:        typeOf[models.APIKey](),
	},
	"POST " + projectPath + "/keys/{keyID}/rotate": {
		Summary:     "Replace a key's secret",
		Description: "The new secret is in api_key and is shown this once. An owner key is rotated only with an owner key, and a personal key only by its owner.",
		Data:        typeOf[models.APIKeyWithSecret](),
	},
	"DELETE " + projectPath + "/keys/{keyID}": {
		Summary:     "Revoke a key",
		Description: "A project keeps at least one key of its own. An owner key is revoked only with an owner key or by a signed-in Project Admin, who may revoke any key.",
		Errors:      []int{http.StatusConflict},
	},

	// Sub-projects.
	"POST " + projectPath + "/sub-projects": {
		Summary:     "Create a sub-project",
		Description: "The slug is the sub-project's address under the project: " + models.SubProjectSlugRule + ". 409 DUPLICATE_SUB_PROJECT_SLUG when the project already has it.",
		Body:        typeOf[models.CreateSubProjectRequest](),
		Data:        typeOf[models.SubProject](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/sub-projects": {
		Summary: "List sub-projects",
		Query:   withPagination(),
		Data:    typeOf[models.SubProject](), Page: true,
	},
	"GET " + projectPath + "/sub-projects/{subSlug}": {
		Summary: "Get a sub-project",
		Data:    typeOf[models.SubProject](),
	},
	"PATCH " + projectPath + "/sub-projects/{subSlug}": {
		Summary:     "Change a sub-project",
		Description: "Only the fields sent change. The name cannot be emptied, and the slug does not change.",
		Body:        typeOf[models.UpdateSubProjectRequest](),
		Data:        typeOf[models.SubProject](),
	},
	"DELETE " + projectPath + "/sub-projects/{subSlug}": {
		Summary: "Delete a sub-project",
	},

	// Specs.
	"POST " + projectPath + "/specs": {
		Summary: "Create a spec",
		Body:    typeOf[models.CreateSpecRequest](),
		Data:    typeOf[models.Spec](), Status: http.StatusCreated,
	},
	"GET " + projectPath + "/specs": {
		Summary: "List specs",
		Query: withPagination(
			openapi.Param{Name: "status", Description: "Only specs in this status."},
		),
		Data: typeOf[models.Spec](), Page: true,
	},
	"GET " + projectPath + "/specs/{specID}": {
		Summary: "Get a spec",
		Data:    typeOf[models.Spec](),
	},
	"PATCH " + projectPath + "/specs/{specID}": {
		Summary: "Change a spec",
		Body:    typeOf[models.UpdateSpecRequest](),
		Data:    typeOf[models.Spec](),
		Errors:  []int{http.StatusConflict},
	},
	"POST " + projectPath + "/specs/{specID}/transition": {
		Summary: "Move a spec to another status",
		Body:    typeOf[models.TransitionSpecRequest](),
		Data:    typeOf[models.Spec](),
		Errors:  []int{http.StatusConflict},
	},
	"GET " + projectPath + "/specs/{specID}/tickets": {
		Summary: "List the tickets of a spec",
		Data:    typeOf[[]models.Ticket](),
	},
	"DELETE " + projectPath + "/specs/{specID}": {
		Summary:     "Delete a spec",
		Description: "The spec leaves lists and can still be read by id, where it carries deleted_at.",
		Query:       []openapi.Param{actorQuery},
	},

	// Briefing and memories.
	"GET " + projectPath + "/ignite": {
		Summary: "The session briefing, as Markdown in data.content",
		Description: "Project memories, the active lanes, the gates awaiting the owner, the open decisions, the caller's work in progress, the ready queue, blocked work and recent completions. " +
			"The memories are the ten newest. In a project with coordinator's notes they are the pinned ones, with the start of each and a count of those that are unreviewed or past their review date; until one is pinned they are the newest, and none past its review date is among them. " +
			"The Lanes section has, for each active lane, its goal, its waves, the tickets of the waves being worked on with the status, stage and latest milestone of each, the running runs with the last sign of life of each, next and the minutes since the lane was last written to, and closes with the coordinator's write calls. A stale lane is flagged STALE with what to do, an overdue run says by how much, and the section's heading counts both; a rejected gate leads its lane with what the owner asked for. A lane at its gate is there in a few lines, with what the gate waits for. A project with no lane that is active or at its gate has no such section. " +
			"The Open decisions section lists the questions nobody has answered, with what each is about, its options and how long it has waited; it is left out when there are none.",
		Query: []openapi.Param{
			{Name: "agent", Description: "The agent asking, so the briefing can show its own work in progress."},
			{Name: "format", Enum: []string{"json", "text", "markdown"}, Description: "text, or markdown, returns the briefing alone, as a Markdown body, instead of in the JSON envelope as data.content. Left out, or anything else, it is the envelope."},
		},
		Data:  typeOf[models.Briefing](),
		Media: []openapi.Media{markdownMedia},
	},
	"POST " + projectPath + "/memories": {
		Summary:     "Store a memory: one durable fact, shown in every later briefing",
		Description: notesSay + "A new note is unreviewed, and Hadron API keys are taken out of its text. In a project without them body and author are the only fields, and any other is 400.",
		Body:        typeOf[models.CreateMemoryRequest](),
		Data:        typeOf[models.ProjectMemory](), Status: http.StatusCreated,
	},
	"GET " + projectPath + "/memories": {
		Summary:     "List memories, newest first",
		Description: notesSay + "In a project without them status takes only removed and out_of_date is refused, both with 409 NOTES_OFF.",
		Query: []openapi.Param{
			{Name: "limit", Description: "How many to return. 50 when left out."},
			{Name: "page", Description: "The page to return, of limit memories each. 1 when left out. GET /memories/counts says how many there are."},
			{Name: "status", Description: "Notes with this status. All but the removed ones when left out."},
			{Name: "out_of_date", Description: "true for notes past their review date, false for the others."},
		},
		Data:   typeOf[[]models.ProjectMemory](),
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/memories/counts": {
		Summary:     "How many notes there are of each kind",
		Description: onlyNotes,
		Data:        typeOf[models.NoteCounts](),
		Errors:      []int{http.StatusConflict},
	},
	"GET " + memoryPath: {
		Summary:     "One note, a removed one too",
		Description: onlyNotes,
		Data:        typeOf[models.ProjectMemory](),
		Errors:      []int{http.StatusConflict},
	},
	"PATCH " + memoryPath: {
		Summary: "Edit a note",
		Description: "Takes at least one of title, body, type and review_on. " + coordinatorSays + "An agent needs no such claim to edit its own note, under the name it was suggested with, while that is unreviewed; the note stays so. An edit by a coordinator or a person accepts the note. " +
			"409 NOTE_CHANGED when the note has another version than the edit started from, and 409 DELETED for a removed note. " + onlyNotes,
		Body:   typeOf[models.UpdateMemoryRequest](),
		Data:   typeOf[models.ProjectMemory](),
		Errors: []int{http.StatusConflict},
	},
	"DELETE " + memoryPath: {
		Summary:     "Delete a memory; it can be restored",
		Description: "Whoever may work in the project may. The memory leaves lists, search and briefings in every project, and is kept: GET /memories?status=removed lists it. reason and agent_id take coordinator's notes, and are 409 NOTES_OFF without.",
		Query:       []openapi.Param{{Name: "reason", Description: "Why it is removed."}, actorQuery},
		Errors:      []int{http.StatusConflict},
	},
	"GET " + memoryPath + "/history": {
		Summary:     "Every version of a note, the one it has now first",
		Description: "Each says what made it, who did that and when, and whether they said they were the coordinator. " + onlyNotes,
		Data:        typeOf[[]models.NoteVersion](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + memoryPath + "/accept": {
		Summary:     "Accept a note",
		Description: coordinatorSays + onlyNotes,
		Body:        typeOf[models.NoteActionRequest](),
		Data:        typeOf[models.ProjectMemory](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + memoryPath + "/pin": {
		Summary:     "Pin an accepted note",
		Description: "409 NOTE_NOT_ACCEPTED for any other note, and 409 PIN_LIMIT_REACHED when the project has 10. " + coordinatorSays + onlyNotes,
		Body:        typeOf[models.NoteActionRequest](),
		Data:        typeOf[models.ProjectMemory](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + memoryPath + "/unpin": {
		Summary:     "Unpin a note",
		Description: coordinatorSays + onlyNotes,
		Body:        typeOf[models.NoteActionRequest](),
		Data:        typeOf[models.ProjectMemory](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + memoryPath + "/restore": {
		Summary:     "Bring a deleted memory back, in any project",
		Description: "The note has the status it had before, and is not pinned. " + coordinatorSays,
		Body:        typeOf[models.NoteActionRequest](),
		Data:        typeOf[models.ProjectMemory](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + memoryPath + "/erase": {
		Summary:     "Erase a memory and its history for good, in any project",
		Description: "For one that holds a secret, say. It cannot be undone. Takes a Project Admin who is signed in, or an owner key where sign-in is not required. The audit log keeps the note's reference and none of its text. A backup or an export made before still has it.",
	},

	// Benchmarks.
	"POST " + projectPath + "/benchmarks": {
		Summary: "Define a benchmark: one number the project watches",
		Description: "key, unit, better and kind never change. A target is a proposal and needs a reason; with approved_by it counts at once. Without, Hadron asks the owner about it with a decision, key <reference>-T1, which is answered Approve, with the number, or Reject. " +
			"A limit wider than the kind's default needs approved_by, or gets 403 APPROVAL_REQUIRED. A key that is taken is 409 DUPLICATE_BENCHMARK_KEY.",
		Body: typeOf[models.CreateBenchmarkRequest](),
		Data: typeOf[models.BenchmarkStatus](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/benchmarks": {
		Summary:     "List benchmarks by area, each with how it stands",
		Description: standingSays + "Those that are switched off are listed too, with active false.",
		Query: withPagination(environmentQuery("The environment to say how each stands in. When left out, for each that of its newest run."),
			openapi.Param{Name: "trend", Description: "Adds trend to each: this many of its newest values there, for a small line. Left out when this is."}),
		Data: typeOf[models.BenchmarkStatus](), Page: true,
	},
	"GET " + projectPath + "/benchmark-summary": {
		Summary: "Whether the project's benchmarks need somebody",
		Description: "Counts, whether results are due, what waits for the owner, which is the list on the Benchmarks page and the number on its tab, and whether the project is marked as not needing benchmarks. " +
			"Results are due when the newest run in the project's benchmark_environment was measured more than 7 days ago, when a deployment there that Hadron has on record ended after it, or when there is none. They are never due without active benchmarks. " +
			"A benchmark that is switched off is in none of it but total. The briefing has a line from it when results are due or something is flagged.",
		Data: typeOf[models.BenchmarkSummary](),
	},
	"GET " + benchmarkPath: {
		Summary:     "One benchmark, with how it stands",
		Description: standingSays,
		Query:       []openapi.Param{environmentQuery("The environment to say how it stands in. That of its newest run when left out.")},
		Data:        typeOf[models.BenchmarkStatus](),
	},
	"PATCH " + benchmarkPath: {
		Summary: "Change a benchmark's name, area, limit, target, how, method or active state",
		Description: "Takes at least one of them. A change to the limit, the target, the method or the active state needs a reason, and is kept in the history. " + looserSays +
			"Looser are a wider limit, an easier target in place of an approved one, switching the benchmark off, and a new method while it is worse or over target. " +
			"To approve a proposed target, answer its decision, or send it again with approved_by, which answers the decision. A target that is proposed anew replaces the question, and switching the benchmark off ends it. approved_by is for everything in the request.",
		Body: typeOf[models.UpdateBenchmarkRequest](),
		Data: typeOf[models.BenchmarkStatus](),
	},
	"GET " + benchmarkPath + "/history": {
		Summary:     "A benchmark's results with their runs, its baselines and its changes",
		Description: "What a chart is drawn from. Results of voided runs, history and earlier methods are there too, with compared false or their method.",
		Query: []openapi.Param{
			environmentQuery("Results and baselines of this environment. Of all when left out."),
			{Name: "limit", Description: "How many results, the newest measured first. 200 when left out."},
		},
		Data: typeOf[models.BenchmarkHistory](),
	},
	"POST " + benchmarkPath + "/baseline": {
		Summary: "Put another baseline in force, from a run or a value",
		Description: "Takes at least one of run_id and value, and not both, with a reason. It is for the benchmark's current method in one environment; the earlier baseline is kept. " + looserSays +
			"So is a baseline where there is none yet: the median of the first 3 runs makes that.",
		Body: typeOf[models.SetBenchmarkBaselineRequest](),
		Data: typeOf[models.BenchmarkStatus](),
	},
	"POST " + projectPath + "/benchmark-runs": {
		Summary: "Send a run: what a job measured",
		Description: "All or nothing. A run_key the project has already is 200 with the stored run, and stores nothing; when what was sent differs, warning says so. An unknown key, or a method that is not the benchmark's current one, refuses the whole run with 400, naming each. " +
			"The result that counts is the better of first and second. A timed result with fewer than 5 samples in either, and an observed one with fewer than 5 events, is stored and not compared. " +
			"The third compared run of a benchmark in an environment makes its baseline, the median of the first 3 by the time they were measured, which then stays: send runs in the order they were measured.",
		Body: typeOf[models.SendBenchmarkRunRequest](),
		Data: typeOf[models.BenchmarkRunDetail](), Status: http.StatusCreated, AlsoSuccess: []int{http.StatusOK},
	},
	"GET " + projectPath + "/benchmark-runs": {
		Summary:     "List runs, the newest measured first",
		Description: "Voided ones and history too. GET /benchmark-runs/{id} has the results.",
		Query:       withPagination(environmentQuery("Runs of this environment. Of all when left out.")),
		Data:        typeOf[models.BenchmarkRun](), Page: true,
	},
	"GET " + benchmarkRunPath: {
		Summary: "One run with its results, a voided one too",
		Data:    typeOf[models.BenchmarkRunDetail](),
	},
	"POST " + benchmarkRunPath + "/void": {
		Summary:     "Void a bad run",
		Description: "It stays to be seen, with the reason, and is not compared from now on. It is 403 APPROVAL_REQUIRED without approved_by when that would end or ease that a benchmark is worse or over target in the run's environment, or would remove a compared result while its benchmark has no baseline there for its method. Any other takes a reason only. A baseline that was made from it stays. Voiding cannot be undone; a run that is voided already stays as it is, with 200.",
		Body:        typeOf[models.VoidBenchmarkRunRequest](),
		Data:        typeOf[models.BenchmarkRunDetail](),
	},

	// Decisions.
	"POST " + projectPath + "/decisions": {
		Summary: "Ask a question for the owner, or record a decision with its answer",
		Description: "A decision is about exactly one thing: the request needs at least one of ticket_id, spec_id and lane_id, and takes no more than one. " +
			"Without chosen the record is an open question. With chosen it is recorded as decided, and decided_by is then required: who made the decision, which may not be who is entering it. " +
			"A key names one current decision of the project: a key that is taken is 409 DUPLICATE_DECISION_KEY. " +
			"supersedes names a decision this record replaces, by key or UUID; the old record is kept, marked superseded, and may hand its key on. " +
			"Any key may call this, and so may the web UI. When the decision is about a ticket, the ticket's log gets an entry of kind decision. When it is about a lane, the lane's log gets one, with decision_id, and the lane's heartbeat is set.",
		Body: typeOf[models.CreateDecisionRequest](),
		Data: typeOf[models.Decision](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/decisions": {
		Summary:     "List and search decisions, newest first",
		Description: "Superseded records are history and are listed only with status=superseded.",
		Query: withPagination(
			openapi.Param{Name: "q", Description: "Text to find, in any case, in the key, the question, the options, the chosen value or the note."},
			openapi.Param{Name: "status", Description: "open (no answer yet), decided, or superseded. Open and decided when left out."},
			openapi.Param{Name: "key", Description: "Decisions with exactly this key, in any case."},
			openapi.Param{Name: "ticket_id", Description: "Decisions about this ticket: its display id or its UUID."},
			openapi.Param{Name: "spec_id", Description: "Decisions about this spec: its display id or its UUID."},
			openapi.Param{Name: "lane_id", Description: "Decisions about this lane: its display id or its UUID."},
			openapi.Param{Name: "benchmark_id", Description: "Decisions about this benchmark: its reference, its key or its UUID."},
		),
		Data: typeOf[models.Decision](), Page: true,
	},
	"GET " + decisionPath: {
		Summary:     "One decision, with the records it replaced",
		Description: "history holds the superseded records behind this one, the most recent first; it is empty for a decision that replaced nothing.",
		Data:        typeOf[models.DecisionDetail](),
	},
	"POST " + decisionPath + "/answer": {
		Summary: "Record the answer to a decision",
		Description: "decided_by is who made the decision; who entered it is kept beside it as recorded_by (agent_id, or else the key's label or name, or web_ui). " +
			"An open decision is answered in place: 200. One that already has an answer is 409 DECISION_ANSWERED, quoting it, unless supersede is true: " +
			"then the answer is written as a new record with the same key, question, options and target, the old record is kept as history, and the status is 201. " +
			"A record that has itself been superseded is 409 DECISION_SUPERSEDED. Any key may call this, and so may the web UI. An answer to a decision about a lane, in place or superseding, writes an entry of kind decision to the lane's log. " +
			"Two kinds of decision about a benchmark take a fixed set of answers, which Hadron carries out in the same transaction; anything else is 400 and names them. " +
			"The question Hadron asks about a flag takes File a ticket; Accept <the result>, with for <n> days or until <YYYY-MM-DD>, for 90 days when it says neither; Change the baseline to <n>; Change the target to <n>; and End the acceptance. " +
			"A proposed number (benchmark_proposal) takes Approve <the number> or Reject. Accept and Approve name the number that was read: when it is another by now, the answer is 409 ANSWER_OUT_OF_DATE with the new one, and nothing is recorded. What accepts a flag or puts a number in force is a Project Admin's or the owner's: an API key's decided_by is taken for it, somebody signed in has to be a Project Admin, a browser with nobody signed in needs an owner key, and a personal key is 403 SIGN_IN_REQUIRED. " +
			"Once a flag is closed, its ticket is filed or a proposal is approved, what was carried out cannot be answered anew: 409 DECISION_SETTLED.",
		Body:        typeOf[models.AnswerDecisionRequest](),
		Data:        typeOf[models.Decision](),
		AlsoSuccess: []int{http.StatusCreated},
		Errors:      []int{http.StatusForbidden, http.StatusConflict},
	},

	// Lanes and waves.
	"POST " + projectPath + "/lanes": {
		Summary: "Create a lane: a planned stretch of work made of waves",
		Description: "The lane starts planned, with the project's next lane number: its display id is <CODE>-L<n>. The project needs a code. requires_gate_id names a gate of another lane that the owner must approve before this lane may start. " +
			"The agent cap is the owner's: the lane gets the project's settings.default_agent_cap, and agent_cap with any other number takes an owner key (403 OWNER_KEY_REQUIRED for an agent key and the web UI, naming the default).",
		Body: typeOf[models.CreateLaneRequest](),
		Data: typeOf[models.Lane](), Status: http.StatusCreated,
		Errors: []int{http.StatusForbidden},
	},
	"GET " + projectPath + "/lanes": {
		Summary:     "List lanes, in number order",
		Description: "Each lane without its waves; GET /lanes/{id} has them.",
		Query: withPagination(
			openapi.Param{Name: "status", Type: typeOf[models.LaneStatus](), List: true, Description: "Lanes in any of these statuses."},
		),
		Data: typeOf[models.Lane](), Page: true,
	},
	"GET " + lanePath: {
		Summary:     "A lane with its waves, each with its tickets in rank order, its gates, its deploy history and its current next",
		Description: "Deleted tickets are left out of a wave's tickets. gates are the lane's gates, each with its checklist, and requires_gate is the gate that must be approved before the lane may start. deploys is every deploy of the lane's waves, newest first, failed ones included.",
		Data:        typeOf[models.LaneDetail](),
	},
	"PATCH " + lanePath: {
		Summary: "Change a lane's name, goal, spec, agent cap, coordinator or required gate",
		Description: "Only the fields sent change. spec_id null takes the lane out of its spec. The status is changed by a transition and next by POST /lanes/{id}/next. " +
			"Any key and the web UI change the fields, except the agent cap: an agent_cap other than the lane's own takes an owner key (403 OWNER_KEY_REQUIRED otherwise, and nothing in the request is stored), and the change is written to the lane log as a plan_change entry with the old cap, the new one and who changed it. " +
			"requires_gate_id names a gate of another lane that must be approved before this lane may start, and null lifts the requirement; it changes only while the lane is planned, and a gate whose lane waits on this lane's gate is refused.",
		Body:   typeOf[models.UpdateLaneRequest](),
		Data:   typeOf[models.Lane](),
		Errors: []int{http.StatusForbidden},
	},
	"POST " + lanePath + "/transition": {
		Summary: "Move a lane to another status",
		Description: "planned -> active -> at_gate -> closed; active may also close, at_gate may return to active, and any of the three may be abandoned. closed and abandoned are final. " +
			"A move the flow does not allow is 400, naming the statuses the lane can move to. " +
			"Each refusal is 400 and names what is in the way by the id to act on it with. " +
			"A lane is closed only when each of its waves is closed or cancelled, no agent run and no deploy of it is running, and no decision about it or one of its tickets is open. " +
			"A lane that has a gate is not closed by hand: it closes when the owner approves the gate. " +
			"A lane is abandoned with a reason, once its waves are closed or cancelled and no run or deploy of it is running; a gate and decisions left open are named in the lane log entry. " +
			"It is not abandoned while a planned lane requires its gate, which would then never be approved: 400 names those lanes. " +
			"The move is written to the lane log as an entry of kind status. " +
			"A planned lane that requires a gate starts only once that gate is approved: 400 names the gate. While the lane's own gate is submitted the lane is not moved by hand: 400 names the gate, and the owner's decision or POST /gates/{id}/withdraw moves it.",
		Body: typeOf[models.TransitionLaneRequest](),
		Data: typeOf[models.Lane](),
	},
	"POST " + lanePath + "/next": {
		Summary:     "Say what the lane's coordinator will do next",
		Description: "Replaces the lane's next and writes the value to the lane log as an entry of kind next, so GET /lanes/{id}/log?kind=next is its history. A closed or abandoned lane is refused.",
		Body:        typeOf[models.SetLaneNextRequest](),
		Data:        typeOf[models.Lane](),
	},
	"POST " + lanePath + "/heartbeat": {
		Summary:     "Set a lane's heartbeat, for a wait in which nothing else is written",
		Description: "Takes no body. Every write on a lane or one of its waves sets last_heartbeat_at too.",
		Data:        typeOf[models.Lane](),
	},
	"GET " + lanePath + "/log": {
		Summary: "The lane's log, newest first",
		Query: withPagination(
			openapi.Param{Name: "kind", Type: typeOf[models.LaneLogKind](), List: true, Description: "Only entries of these kinds."},
		),
		Data: typeOf[models.LaneLogEntry](), Page: true,
	},
	"POST " + lanePath + "/log": {
		Summary: "Append a note, a plan change or a decision to the lane's log",
		Description: "kind is note (when left out), plan_change, which needs a reason, or decision, which needs decision_id: a decision record of the project, by UUID or key. " +
			"The server writes next, status and cap_exceeded entries itself and refuses them here. wave names a wave of this lane the entry is about.",
		Body: typeOf[models.AppendLaneLogRequest](),
		Data: typeOf[models.LaneLogEntry](), Status: http.StatusCreated,
	},
	"POST " + lanePath + "/waves": {
		Summary:     "Add a wave at the end of a lane",
		Description: "The wave starts planned and empty, with the lane's next seq: its display id is <CODE>-L<n>-W<m>. Send {} for a wave without a name. A closed or abandoned lane is refused, and so is a lane whose gate is submitted: 400 names the gate, which is withdrawn first.",
		Body:        typeOf[models.CreateWaveRequest](),
		Data:        typeOf[models.WaveDetail](), Status: http.StatusCreated,
	},
	"POST " + lanePath + "/gates": {
		Summary: "Open a gate on a lane: where the lane ends, for the owner to approve",
		Description: "The gate starts open, with no items, and the lane's next gate number: its display id is <CODE>-L<n>-G<m>. A lane has one gate at a time: 409 LANE_HAS_GATE names the one it has. A closed or abandoned lane is refused. " +
			"Writes a note to the lane log.",
		Body: typeOf[models.CreateGateRequest](),
		Data: typeOf[models.GateDetail](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + lanePath + "/gates": {
		Summary: "A lane's gates in seq order, each with its checklist",
		Data:    typeOf[[]models.GateDetail](),
	},
	"GET " + gatePath: {
		Summary:     "A gate with its checklist and the lanes that wait on it",
		Description: "items are in the order they were added. open_items counts the ones that are neither done nor waived. unblocks lists the lanes whose requires_gate_id is this gate. On a gate submitted again after a rejection, decided_by, decided_at and decision_notes are still the rejection's. acceptance is the user acceptance list, with counts and marks of the latest submission; submission counts every submission, withdrawn ones included.",
		Data:        typeOf[models.GateDetail](),
	},
	"POST " + gatePath + "/items": {
		Summary: "Add an item to a gate's checklist",
		Description: "Any key may add one, to an open or a rejected gate: an item says what must be done, checked or decided before the owner is asked. The item starts open. kind decision is free text and is not tied to a decision record. " +
			"A submitted or approved gate is 409 GATE_NOT_EDITABLE. Writes a note to the lane log.",
		Body: typeOf[models.AddGateItemRequest](),
		Data: typeOf[models.GateItem](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"PATCH " + projectPath + "/gate-items/{itemID}": {
		Summary: "Mark a checklist item done, waive it with a note, reopen it or correct it",
		Description: "The request needs at least one of state, text and kind. state done or waived records who resolved the item and when; waived needs waive_note; open reopens a resolved item. " +
			"An item of a submitted or approved gate is 409 GATE_NOT_EDITABLE. A waived and a reopened item are written to the lane log, the waive note as the entry's reason.",
		Body:   typeOf[models.UpdateGateItemRequest](),
		Data:   typeOf[models.GateItem](),
		Errors: []int{http.StatusConflict},
	},
	"POST " + gatePath + "/acceptance": {
		Summary: "Add an item to a gate's user acceptance list",
		Description: "Any key may add one, to an open or a rejected gate: what a person does in the running application and what they should then see. People mark the items while the gate is submitted, and it is approved only when each has passed or was skipped. " +
			"A submitted or approved gate is 409 GATE_NOT_EDITABLE.",
		Body: typeOf[models.AddAcceptanceItemRequest](),
		Data: typeOf[models.AcceptanceItem](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"PATCH " + acceptancePath: {
		Summary:     "Correct a user acceptance item",
		Description: "The request needs at least one of step, expect and url. An item of a submitted or approved gate is 409 GATE_NOT_EDITABLE.",
		Body:        typeOf[models.UpdateAcceptanceItemRequest](),
		Data:        typeOf[models.AcceptanceItem](),
		Errors:      []int{http.StatusConflict},
	},
	"DELETE " + acceptancePath: {
		Summary:     "Take an item off a gate's user acceptance list",
		Description: "The lane log keeps what it said and its last mark. An item of a submitted or approved gate is 409 GATE_NOT_EDITABLE.",
		Status:      http.StatusNoContent,
		Errors:      []int{http.StatusConflict},
	},
	"PUT " + acceptancePath + "/mark": {
		Summary: "Mark a user acceptance item passed, failed or skipped (a person only)",
		Description: "Takes somebody signed in to the web UI with the role Contributor, or an owner key of the project; skipped takes a Project Admin or an owner key. An agent key and a request with neither are refused with 403 OWNER_KEY_REQUIRED. marked_by is who the request comes from. failed and skipped need a note. " +
			"It replaces an earlier mark of the same submission. A gate that is not submitted is 409 GATE_NOT_SUBMITTED, and a submission that is not the gate's latest 409 SUBMISSION_CHANGED.",
		Body:   typeOf[models.MarkAcceptanceRequest](),
		Data:   typeOf[models.AcceptanceItem](),
		Errors: []int{http.StatusForbidden, http.StatusConflict},
	},
	"DELETE " + acceptancePath + "/mark": {
		Summary:     "Take back the mark of a user acceptance item (a person only)",
		Description: "Who may, and the refusals, are those of marking.",
		Query:       []openapi.Param{{Name: "submission", Description: "The gate's submission the mark is for. Required."}},
		Data:        typeOf[models.AcceptanceItem](),
		Errors:      []int{http.StatusForbidden, http.StatusConflict},
	},
	"POST " + gatePath + "/submit": {
		Summary: "Submit a gate: ask the owner to decide",
		Description: "Refused with 400 while an item is open, naming the open items; while the lane has a wave that is neither closed nor cancelled, an agent run that has not ended, a deploy that is still running, or an open decision about the lane or one of its tickets, naming each; and when the lane is not active. " +
			"The gate becomes submitted, its round goes up by one and the lane moves to at_gate. A rejected gate is submitted again the same way: it is the same gate, next round. " +
			"version names the commit or the release the gate is for, where the lane has no succeeded deploy to the project's benchmark_environment. " +
			"A gate that is already submitted, or approved, is 409 GATE_NOT_EDITABLE. Writes an entry of kind status to the lane log.",
		Body:   typeOf[models.SubmitGateRequest](),
		Data:   typeOf[models.GateDetail](),
		Errors: []int{http.StatusConflict},
	},
	"POST " + gatePath + "/withdraw": {
		Summary: "Take a submission back before the owner has decided",
		Description: "The gate returns to open (to rejected, if it was rejected before), its round goes down by one and the lane returns to active, so that the checklist or the evidence can be changed. Send {} for no reason. " +
			"A gate that is not submitted is 409 GATE_NOT_SUBMITTED. Writes an entry of kind status to the lane log.",
		Body:   typeOf[models.WithdrawGateRequest](),
		Data:   typeOf[models.GateDetail](),
		Errors: []int{http.StatusConflict},
	},
	"POST " + gatePath + "/decide": {
		Summary: "Approve or reject a submitted gate (owner key only)",
		Description: "Takes an owner key of the project. An agent key and the web UI are refused with 403 OWNER_KEY_REQUIRED. decided_by is the key, and decided_at the time. " +
			"approve closes the lane and is final; it is refused with 400, naming each, while the lane has a wave that is neither closed nor cancelled, an agent run that has not ended, a deploy that is still running, or an open decision about the lane or one of its tickets. It is refused with 409 ACCEPTANCE_INCOMPLETE, naming them, while an item of the user acceptance list is not marked or failed. " +
			"In a project with active benchmarks it is also refused with 409 BENCHMARK_FLAGGED while one is worse or over target in the project's benchmark_environment (in any other for one without results there) and not accepted, whether or not a ticket is filed; and with 409 BENCHMARK_RESULTS_MISSING, naming each, while one has no measured result there for the gate's version. " +
			"without_results, a reason, goes past the second and is kept with the gate; nothing goes past the first. " +
			"reject needs notes and returns the lane to active; the gate can then be changed and submitted again. " +
			"A gate that is not submitted is 409 GATE_NOT_SUBMITTED. Writes an entry of kind status to the lane log, with the notes as its reason.",
		Body:   typeOf[models.DecideGateRequest](),
		Data:   typeOf[models.GateDetail](),
		Errors: []int{http.StatusConflict},
	},
	"PATCH " + wavePath: {
		Summary: "Rename a wave",
		Body:    typeOf[models.UpdateWaveRequest](),
		Data:    typeOf[models.WaveDetail](),
	},
	"POST " + wavePath + "/transition": {
		Summary: "Move a wave to another status",
		Description: "planned -> active -> merged -> deployed -> closed; merged may also close, and planned or active may be cancelled. closed and cancelled are final. " +
			"A move the flow does not allow is 400, naming the statuses the wave can move to. The move is written to the lane log as an entry of kind status. " +
			"Each move is tied to the work, and a refusal is 400 naming what is in the way. active: the lane must be active. " +
			"merged, and deployed by hand: each ticket of the wave that is not cancelled is done or has a merged event; deployed by hand is also refused while a deploy of the wave runs and when the wave has deploy records of which none succeeded. " +
			"closed: each ticket is done or cancelled, and no deploy of the wave runs. cancelled: reason is required, and no agent run of the wave is running. " +
			"A ticket that will not finish in the wave is moved out of it with PUT /waves/{id}/tickets first. " +
			"The tickets of an active wave are offered first by GET /tickets/next, in the wave's order.",
		Body: typeOf[models.TransitionWaveRequest](),
		Data: typeOf[models.WaveDetail](),
	},
	"PUT " + wavePath + "/tickets": {
		Summary: "Replace a wave's tickets and their order",
		Description: "tickets is the whole wave in rank order; a ticket left out leaves the wave. A ticket that is in another open wave moves here and leaves that wave: a ticket is in one open wave at most. " +
			"What changed is written to the lane log as an entry of kind plan_change with the reason and, in metadata, the tickets added, removed and moved; a request that changes nothing writes no entry. " +
			"A closed or cancelled wave is refused.",
		Body:   typeOf[models.SetWaveTicketsRequest](),
		Data:   typeOf[models.WaveDetail](),
		Errors: []int{http.StatusConflict},
	},
	// Deploy records.
	"POST " + wavePath + "/deploys": {
		Summary: "Record that a deploy of a wave has begun",
		Description: "The deploy starts as running, with started_by from agent_id or the key. A deploy has no display id: keep the id from the answer, or finish it by its wave. " +
			"The wave must be merged, or deployed already (a redeploy, or another environment): any other status is 409 WAVE_NOT_MERGED. " +
			"A wave has one running deploy for each environment at most: a second is 409 DEPLOY_RUNNING, naming the one that runs. " +
			"The start is written to the lane log as an entry of kind status with metadata.event deploy_started, and is a heartbeat of the lane.",
		Body: typeOf[models.StartDeployRequest](),
		Data: typeOf[models.DeployDetail](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + wavePath + "/deploys": {
		Summary: "A wave's deploys, newest first",
		Query: withPagination(
			openapi.Param{Name: "status", Description: "Only deploys in one of these statuses, comma-separated: running, succeeded, failed, rolled_back."},
		),
		Data: typeOf[models.Deploy](), Page: true,
	},
	"GET " + lanePath + "/deploys": {
		Summary:     "A lane's deploy history: the deploys of its waves, newest first",
		Description: "GET /lanes/{id} carries the same list, whole, as deploys.",
		Query: withPagination(
			openapi.Param{Name: "status", Description: "Only deploys in one of these statuses, comma-separated: running, succeeded, failed, rolled_back."},
		),
		Data: typeOf[models.Deploy](), Page: true,
	},
	"GET " + projectPath + "/deploys/{deployID}": {
		Summary:     "One deploy, by its UUID",
		Description: "With wave_status, the wave's status now, and deployed_tickets, the tickets that hold a deployed event for this deploy.",
		Data:        typeOf[models.DeployDetail](),
	},
	"POST " + projectPath + "/deploys/{deployID}/finish": {
		Summary: "Finish a deploy: succeeded, failed or rolled_back",
		Description: "The path names the deploy by its UUID, or the wave whose deploy is running by its display id (with environment in the body when the wave has running deploys to several). " +
			"succeeded moves a merged wave to deployed and writes a deployed event, with the deploy's UUID as deploy_id and its environment, version and commit_sha, on each merged ticket of the wave: a ticket of the wave that is not deleted and is done or has a merged event. A wave that is not merged stays where it is, and the tickets get their events all the same. " +
			"failed and rolled_back leave the wave and the tickets as they are. " +
			"The deploy, the wave, the events and the lane log entry (kind status; metadata.event deploy_succeeded, deploy_failed or deploy_rolled_back; the notes as its reason when the deploy did not succeed) are one transaction, and the write is a heartbeat of the lane. " +
			"A deploy is finished once. Finishing it again with the status it already has is 200 with the record as it is and writes nothing, so a finish whose answer was lost can be sent again by the deploy's UUID. " +
			"A succeeded deploy can still be marked rolled_back, with notes only: the lane log says so, and the wave stays deployed and the tickets keep their events. Any other finish of a finished deploy is 409 DEPLOY_FINISHED; a wave with no running deploy is 409 DEPLOY_NOT_RUNNING.",
		Body:   typeOf[models.FinishDeployRequest](),
		Data:   typeOf[models.DeployDetail](),
		Errors: []int{http.StatusConflict},
	},

	// Telemetry.
	"GET " + lanePath + "/telemetry": {
		Summary: "A lane's telemetry: progress and burn-up, planned against added, stage durations, rework, cost, concurrency and health",
		Description: "Computed when it is read, over the lane's whole life: window.from is when the lane started (when it was created, for a lane that has not), window.to when it closed (now, for one that has not). " +
			"Every group is always present; one with nothing to count has zeros, empty lists and null quantiles. " + telemetryDefinitions,
		Data: typeOf[models.Telemetry](),
	},
	"GET " + projectPath + "/telemetry": {
		Summary: "The project's telemetry over the last days: the same groups as a lane's, across lanes",
		Description: "progress and plan cover the tickets of the project's lanes; stages, rework, cost and concurrency cover every ticket and run of the project, in a lane or not, and count what happened within the window: " +
			"an interval that ended in it, an event that occurred in it, a run that started in it. health.lanes has every lane that is planned, active or at its gate and every lane closed within the window, each with its tickets, done, running_runs, agent_cap and stale: what a list of lanes shows. " + telemetryDefinitions,
		Query: []openapi.Param{{Name: "days", Description: "The window, in days back from now. 30 when left out; 365 at most."}},
		Data:  typeOf[models.Telemetry](),
	},

	// Analytics.
	"GET " + projectPath + "/analytics": {
		Summary: "Counts, velocity, cost and agent figures for the project",
		Query:   []openapi.Param{{Name: "days", Description: "The window for velocity, in days. 30 when left out."}},
		Data:    typeOf[models.AnalyticsSummary](),
	},
	"GET " + projectPath + "/analytics/export": {
		Summary: "Every ticket of the project as CSV. Read it by column name",
		Media:   csvMedia,
	},

	// Suggestions.
	"GET " + apiPrefix + "/suggestions": {
		Summary:     "List suggestions across projects",
		Description: "Somebody signed in to the web UI gets those of the projects they have a role in, and where sign-in is required an API key gets its own project's.",
		Query: withPagination(
			openapi.Param{Name: "status", Description: "Only suggestions in this status."},
		),
		Data: typeOf[models.SuggestionWithProject](), Page: true,
	},
	"POST " + apiPrefix + "/suggestions": {
		Summary: "File a suggestion against a project",
		Body:    typeOf[models.CreateSuggestionRequest](),
		Data:    typeOf[models.Suggestion](), Status: http.StatusCreated,
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	},
	"PATCH " + apiPrefix + "/suggestions": {
		Summary: "Set a suggestion's status",
		Query:   []openapi.Param{{Name: "id", Type: typeOf[uuid.UUID](), Required: true, Description: "The suggestion."}},
		Body:    typeOf[models.UpdateSuggestionStatusRequest](),
		Data:    typeOf[models.StatusResponse](),
		Errors:  []int{http.StatusNotFound, http.StatusConflict},
	},

	// Tickets.
	"POST " + projectPath + "/tickets": {
		Summary:     "Create a ticket with its labels, criteria, status, links, dependencies and wave",
		Description: "All or nothing: after an error no ticket, link, dependency or wave placement exists. wave places the ticket in a wave that is not closed, last or at wave_position, and writes a plan_change entry to the lane log. Sending an idempotency key again returns the ticket it created, with 200, and writes nothing.",
		Headers:     []openapi.Param{{Name: "Idempotency-Key", Description: "A stable name for this logical ticket. It wins over idempotency_key in the body."}},
		Body:        typeOf[models.CreateTicketRequest](),
		Data:        ticketType, Status: http.StatusCreated, AlsoSuccess: []int{http.StatusOK},
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/tickets": {
		Summary:     "List tickets",
		Description: "Filters combine with AND. Deleted tickets are never listed.",
		Query:       withPagination(ticketFilterQuery...),
		Data:        ticketType, Page: true,
	},
	"GET " + projectPath + "/tickets/count": {
		Summary: "Count the tickets a filter selects",
		Query:   append(append([]openapi.Param{}, ticketFilterQuery...), ignoredPageQuery...),
		Data:    typeOf[models.TicketCount](),
	},
	"GET " + projectPath + "/tickets/summary": {
		Summary: "Count the tickets a filter selects, by status, by label, by lane and by wave",
		Query:   append(append([]openapi.Param{}, ticketFilterQuery...), ignoredPageQuery...),
		Data:    typeOf[models.TicketSummary](),
	},
	"GET " + projectPath + "/tickets/next": {
		Summary:     "The next ready ticket: the active wave's order first, then priority, then age",
		Description: "A ready ticket in an active wave comes before one that is not, in the wave's rank order; the rest follow by priority and then by age, which is the whole order for a project without lanes. Blocked tickets are skipped. 404 when the queue is empty.",
		Query: []openapi.Param{
			{Name: "type", Description: "Only a ticket of this type."},
			{Name: "priority", Description: "Only a ticket of this priority."},
		},
		Data:   ticketType,
		Errors: []int{http.StatusNotFound},
	},
	"GET " + projectPath + "/tickets/search": {
		Summary:     "Rank tickets by similarity to a text, to find duplicates before filing",
		Description: "A score of 0.5 or more usually means the work already exists.",
		Query: []openapi.Param{
			{Name: "q", Required: true, Description: "The text to match against titles and descriptions."},
			{Name: "limit", Description: "How many results. 10 when left out."},
		},
		Data: typeOf[models.TicketSearchResponse](),
	},
	"GET " + ticketPath: {
		Summary: "Get a ticket",
		Description: "The only ticket read that carries references, the tickets its text names by display id, and decisions: " +
			"every current decision, open and decided, about the ticket, about its spec, or about a lane that has the ticket in a wave that was not cancelled, oldest first. " +
			"Each says in about which of the three it is about. This is what an agent reads before it starts a ticket, so it holds every decision that bears on the work.",
		Data: ticketType,
	},
	"PATCH " + ticketPath: {
		Summary:     "Change a ticket's fields",
		Description: "Only the fields sent change. spec_id moves the ticket to another spec of the project; null takes it out of its spec. The status is changed by a transition, not here.",
		Body:        typeOf[models.UpdateTicketRequest](),
		Data:        ticketType,
		Errors:      []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/transition": {
		Summary:     "Move a ticket to another status",
		Description: "Cancelling needs a reason. done and cancelled are final.",
		Body:        typeOf[models.TransitionTicketRequest](),
		Data:        ticketType,
		Errors:      []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/reopen": {
		Summary:     "Reopen a closed ticket: done or cancelled becomes ready",
		Description: "Takes an owner key of the project. An agent key and the web UI are refused with 403 OWNER_KEY_REQUIRED.",
		Body:        typeOf[models.ReopenTicketRequest](),
		Data:        ticketType,
		Errors:      []int{http.StatusConflict},
	},
	"DELETE " + ticketPath: {
		Summary:     "Delete a ticket",
		Description: "The ticket leaves lists, search, next and ignite, keeps its display id, and can still be read by id. To drop work, cancel it instead.",
		Query:       []openapi.Param{actorQuery},
	},
	"POST " + ticketPath + "/links": {
		Summary: "Link a ticket to another: duplicates, supersedes or related",
		Body:    typeOf[models.LinkTicketRequest](),
		Data:    ticketType,
		Errors:  []int{http.StatusConflict},
	},
	"DELETE " + ticketPath + "/links/{linkType}/{targetID}": {
		Summary: "Remove a link",
		Errors:  []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/dependencies": {
		Summary:     "Add dependencies: tickets this one waits on, and tickets that wait on it",
		Description: "Name at least one ticket in blocked_by or blocks. One transaction: every dependency is added, or none. A cycle is refused.",
		Body:        typeOf[models.DependencyRequest](),
		Data:        ticketType,
		Errors:      []int{http.StatusConflict},
	},
	"DELETE " + ticketPath + "/dependencies": {
		Summary:     "Remove dependencies",
		Description: "The tickets are named in the body, as for the POST, or in the query, for a client that sends no body with DELETE. Name at least one.",
		Query: []openapi.Param{
			{Name: "blocked_by", List: true, Description: "Tickets this one no longer waits on: display ids or UUIDs."},
			{Name: "blocks", List: true, Description: "Tickets that no longer wait on this one."},
		},
		Body: typeOf[models.DependencyRequest](), OptionalBody: true,
		Data:   ticketType,
		Errors: []int{http.StatusConflict},
	},
	"POST " + projectPath + "/tickets/bulk/transition": {
		Summary:     "Move up to 100 tickets to one status",
		Description: bulkAnswer,
		Body:        typeOf[models.BulkTransitionRequest](),
		Data:        typeOf[models.BulkResponse](),
	},
	"POST " + projectPath + "/tickets/bulk/label": {
		Summary:     "Add labels to, and remove labels from, up to 100 tickets",
		Description: "Name at least one label, in add or remove. A ticket's other labels stay. " + bulkAnswer,
		Body:        typeOf[models.BulkLabelRequest](),
		Data:        typeOf[models.BulkResponse](),
	},
	"POST " + projectPath + "/tickets/bulk/link": {
		Summary:     "Link up to 100 tickets to one ticket",
		Description: "An unknown ticket_id is 404 and a deleted one 409, for the whole request. " + bulkAnswer,
		Body:        typeOf[models.BulkLinkRequest](),
		Data:        typeOf[models.BulkResponse](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + projectPath + "/tickets/bulk/close": {
		Summary:     "Close up to 100 tickets with completion evidence: in_progress or in_review becomes done",
		Description: "Every ticket needs commit_sha and pr_url, and a summary if it is still in_progress. Evidence in the body applies to every ticket; a ticket listed as an object carries its own, which wins field by field. " + bulkAnswer,
		Body:        typeOf[models.BulkCloseRequest](),
		Data:        typeOf[models.BulkResponse](),
	},
	"POST " + ticketPath + "/claim": {
		Summary: "Claim a ticket: ready, assigned or changes_requested becomes in_progress",
		Description: "409 CONFLICT names the holder when another agent has it; 400 when it is blocked or not claimable. " +
			"The ticket is assigned to agent_id; a claim that sends none is recorded under the key's agent label, or else its name.",
		Body:   typeOf[models.ClaimTicketRequest](),
		Data:   ticketType,
		Errors: []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/complete": {
		Summary:     "Complete a ticket with evidence: in_progress becomes in_review",
		Description: "Called again while in_review it replaces the evidence fields sent and leaves the status alone.",
		Body:        typeOf[models.CompleteTicketRequest](),
		Data:        ticketType,
		Errors:      []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/cost": {
		Summary:     "Report cost spent since the last report",
		Description: "Reports add up. The answer's cost is the ticket's total after this report, split into measured and estimated. On a ticket with agent runs a report adds to cost.reported, beside what the runs cost in cost.runs, and the totals are the sum of both.",
		Body:        typeOf[models.ReportCostRequest](),
		Data:        typeOf[models.CostReportResponse](),
		Errors:      []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/notes": {
		Summary: "Replace the ticket's agent notes",
		Body:    typeOf[models.PostNotesRequest](),
		Data:    typeOf[models.StatusResponse](),
		Errors:  []int{http.StatusConflict},
	},
	"POST " + ticketPath + "/criteria/{criterionID}": {
		Summary: "Record whether an acceptance criterion passed",
		Body:    typeOf[models.ReportCriterionRequest](),
		Data:    typeOf[models.StatusResponse](),
		Errors:  []int{http.StatusConflict},
	},
	"GET " + ticketPath + "/log": {
		Summary: "The ticket's execution log, newest first",
		Query: withPagination(
			openapi.Param{Name: "kind", Type: typeOf[models.LogKind](), List: true, Description: "Only entries of these kinds."},
		),
		Data: typeOf[models.ExecutionLogEntry](), Page: true,
	},
	"POST " + ticketPath + "/log": {
		Summary:     "Append an entry to the ticket's execution log",
		Description: "An entry says something: send at least one of message and metadata.",
		Body:        typeOf[models.AppendLogRequest](),
		Data:        typeOf[models.ExecutionLogEntry](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + ticketPath + "/events": {
		Summary:     "The ticket's milestone events, oldest first",
		Description: "The pipeline stages the ticket passed through: pull request opened, CI, review, fix round, merge queue, merged, flaky test, deployed.",
		Query: withPagination(
			openapi.Param{Name: "type", Description: "Only events of this type."},
		),
		Data: typeOf[models.TicketEvent](), Page: true,
	},
	"POST " + ticketPath + "/events": {
		Summary: "Record a milestone event on a ticket",
		Description: "data holds the fields of the event's type and is checked against them. " +
			"The event takes lane_id and wave_id from the open wave the ticket is in, or when it is in none from the closed wave it was put in last, so an event reported after its wave closed keeps that wave. It is written to the ticket's execution log as a milestone entry, and counts as a heartbeat for the lane unless its source is github_sync. It does not change the ticket's status. " +
			"An event the ticket already has is not stored again: the answer is 200 with the event stored first, where a new event is 201. " +
			"pr_opened and merged are the same event when they name the same pull request; ci when it names the same attempt of the same pull request; " +
			"merge_queued when it names the same pull request and no merge_dropped of it came in between; merge_dropped when it is of the same pull request and no merge_queued of it came in between. Every other event is stored. " +
			"A ci or fix_round event sent without pr_number gets the pr_number of the ticket's newest pr_opened event at or before it, so two pull requests of one ticket each record their own attempts; a ticket with no pr_opened event by then leaves it out, and its ci events are told apart by attempt alone. " +
			"A merge_dropped event sent without pr_number gets that of the ticket's newest merge_queued event at or before it. " +
			"The GitHub sync reports with source github_sync and cannot know a coordinator's attempt, so its ci events carry head_sha instead: two ci events of one pull request are also the same event when both name a commit and the first twelve characters and the results agree, " +
			"or when one names only a commit and the other only an attempt, the results agree, and the report by attempt is not older than the start of the run; the stored event then takes the field it lacked. " +
			"Once the sync has recorded a merge_queued or merge_dropped event of a pull request, a coordinator's event of that type for that pull request answers 200 with the newest of them.",
		Body: typeOf[models.CreateTicketEventRequest](),
		Data: typeOf[models.TicketEvent](), Status: http.StatusCreated, AlsoSuccess: []int{http.StatusOK},
		Errors: []int{http.StatusConflict},
	},

	// Agent runs.
	"POST " + projectPath + "/runs": {
		Summary:     "Record the launch of a sub-agent",
		Description: "The run starts as running. lane, wave and ticket name records of the project by display id or UUID; a run that names a wave and no lane is in the wave's lane, and a run that names a ticket and no wave is in the ticket's open wave and that wave's lane. A wave the ticket is not a ticket of, or a lane that is not the lane of the ticket's open wave, is 400 naming the field; a closed wave may be named for one of its tickets. resumed_from and parent_run_id are runs of the project. The run's figures count as estimated unless estimated is false. Starting a run in a lane is a heartbeat of the lane. A run started in a lane that is already at its agent cap is started all the same: the answer carries a warning beside the run's fields and in meta.warnings (over agent cap 3/2 in lane HDN-L1: 3 running, a cap of 2), and the lane's log gets a cap_exceeded entry. A run outside any lane has no cap. A lane whose gate is submitted takes no new run: 409 GATE_SUBMITTED names the gate.",
		Body:        typeOf[models.StartRunRequest](),
		Data:        typeOf[models.AgentRunView](), Status: http.StatusCreated,
		Errors: []int{http.StatusConflict},
	},
	"GET " + projectPath + "/runs": {
		Summary:     "The project's agent runs, newest first",
		Description: "Every run carries duration_seconds: how long it has been running, or how long it ran. It names its lane, wave and ticket by display id as well as by UUID: lane_display_id, wave_display_id and ticket_display_id, each left out when the run has no such record.",
		Query: withPagination(
			openapi.Param{Name: "status", Description: "Only runs in this status."},
			openapi.Param{Name: "lane", Description: "Only runs in this lane: its display id, such as HDN-L3, or its UUID."},
			openapi.Param{Name: "wave", Description: "Only runs in this wave: its display id, such as HDN-L3-W2, or its UUID."},
			openapi.Param{Name: "ticket", Description: "Only runs on this ticket: its display id or its UUID."},
		),
		Data: typeOf[models.AgentRunView](), Page: true,
	},
	"PATCH " + projectPath + "/runs/{runID}": {
		Summary:     "Change a run's label, model, worktree, branch or figures",
		Description: "Only the fields sent change. tokens_in, tokens_out and dollars are the run's totals so far and replace what it held; they do not add. A run that has ended can still be corrected, and its ticket's cost is then recomputed.",
		Body:        typeOf[models.UpdateRunRequest](),
		Data:        typeOf[models.AgentRunView](),
	},
	"POST " + projectPath + "/runs/{runID}/end": {
		Summary:     "End a running run",
		Description: "Sets the status (succeeded, failed or abandoned), the outcome, ended_at and the final figures; a figure left out stays as the run held it. When the run has a ticket, the ticket's cost is recomputed: its runs part becomes the sum of the ticket's ended runs, by model, beside what cost reports added, and the totals are the sum of both. A run ends once: ending it again is 409 RUN_ENDED.",
		Body:        typeOf[models.EndRunRequest](),
		Data:        typeOf[models.AgentRunView](),
		Errors:      []int{http.StatusConflict},
	},
}

// eventDataVariants are the structs an event's data is one of, in the order
// of models.EventTypes.
func eventDataVariants() []reflect.Type {
	variants := make([]reflect.Type, len(models.EventTypes))
	for i, eventType := range models.EventTypes {
		variants[i] = reflect.TypeOf(models.EventDataTypes[eventType])
	}
	return variants
}

// customSchemas are the structs that read their own JSON, with what they
// accept.
var customSchemas = map[reflect.Type]func(fields *openapi.Schema) *openapi.Schema{
	// An entry of a bulk close is a ticket reference alone, or an object with
	// the reference and that ticket's own evidence.
	typeOf[models.BulkCloseTicket](): func(fields *openapi.Schema) *openapi.Schema {
		return &openapi.Schema{OneOf: []*openapi.Schema{
			{Type: "string", Description: "A ticket: its display id or its UUID."},
			fields,
		}}
	},
}

// pathParams describes the path parameters by the name the router gives them.
var pathParams = map[string]string{
	"slug":           "The project's slug.",
	"ticketID":       "A ticket of the project: its display id, such as HDN-12, or its UUID.",
	"targetID":       "The ticket at the other end of the link: its display id or its UUID.",
	"linkType":       "duplicates, supersedes or related.",
	"criterionID":    "The id of one of the ticket's acceptance criteria, such as ac-1.",
	"specID":         "A spec of the project: its display id, such as HDN-S3, or its UUID.",
	"subSlug":        "The sub-project's slug.",
	"keyID":          "The key's UUID.",
	"memberID":       "The member's UUID, from the list of members.",
	"memoryID":       "The memory's UUID or, in a project with coordinator's notes, its display id, such as HDN-N12.",
	"benchmarkRef":   "A benchmark of the project: its display id, such as HDN-B3, its key or its UUID.",
	"benchmarkRunID": "The UUID of a benchmark run.",
	"runID":          "An agent run of the project: its display id, such as HDN-R12, or its UUID.",
	"decisionID":     "A decision of the project: its UUID, or its key, such as CR-4, which names the current record of that key.",
	"laneID":         "A lane of the project: its display id, such as HDN-L3, or its UUID.",
	"waveID":         "A wave of the project: its display id, such as HDN-L3-W2, or its UUID.",
	"gateID":         "A gate of the project: its display id, such as HDN-L3-G1, or its UUID.",
	"acceptanceID":   "The UUID of a user acceptance item, as GET /gates/{id} lists it.",
	"itemID":         "The UUID of a gate's checklist item, as GET /gates/{id} lists it.",
}

// errorCodes are the values of error.code. A test reads the handlers and the
// middleware and fails when one of them writes a code that is not here, or
// when a code here is written nowhere.
var errorCodes = []openapi.ErrorCode{
	{Code: "BAD_REQUEST", Status: http.StatusBadRequest, Meaning: "The body, a field or a parameter cannot be used. The message names it and says what is expected."},
	{Code: "REQUEST_TOO_LARGE", Status: http.StatusRequestEntityTooLarge, Meaning: "The request body is larger than 2 MiB, holds more than 50,000 JSON values or is nested more than 100 levels deep. Nothing of it was used."},
	{Code: "UNAUTHORIZED", Status: http.StatusUnauthorized, Meaning: "No valid key where one is needed, or a credential in a header other than X-API-Key."},
	{Code: "KEY_EXPIRED", Status: http.StatusUnauthorized, Meaning: "The key's expires_at has passed."},
	{Code: "KEY_SUSPENDED", Status: http.StatusForbidden, Meaning: "The person a personal key belongs to has no access to the project now. The key works again when they do."},
	{Code: "NOT_YOUR_KEY", Status: http.StatusForbidden, Meaning: "Only its owner changes or rotates a personal key. A Project Admin can revoke it."},
	{Code: "SIGN_IN_REQUIRED", Status: http.StatusForbidden, Meaning: "Only somebody signed in to the web UI can do this. An API key cannot."},
	{Code: "DUPLICATE_MEMBER", Status: http.StatusConflict, Meaning: "The person or group has a role in the project already."},
	{Code: "DIRECTORY_UNAVAILABLE", Status: http.StatusServiceUnavailable, Meaning: "Catalyst could not be asked about people and groups, or Hadron has no key for it."},
	{Code: "ROLE_REQUIRED", Status: http.StatusForbidden, Meaning: "Somebody signed in to the web UI needs a higher role in the project, or in Hadron, for this, or the API key may only read; the message names the role."},
	{Code: "SESSION_ENDED", Status: http.StatusUnauthorized, Meaning: "The web UI's session has ended; the person signs in again. An API key never gets it."},
	{Code: "CROSS_SITE_REQUEST", Status: http.StatusForbidden, Meaning: "A change made with a session did not come from Hadron's own pages. An API key never gets it."},
	{Code: "SIGN_IN_UNAVAILABLE", Status: http.StatusServiceUnavailable, Meaning: "Catalyst cannot be reached to check who is signed in, or whose personal API key this is."},
	{Code: middleware.ProvisioningRefusedCode, Status: http.StatusForbidden, Meaning: "A provisioning key was sent where it has no business: it creates projects and revokes the keys it made."},
	{Code: middleware.ProvisioningRequiredCode, Status: http.StatusForbidden, Meaning: "Only a provisioning key revokes a key here. Others revoke a key in its project."},
	{Code: "FORBIDDEN", Status: http.StatusForbidden, Meaning: "The key belongs to another project."},
	{Code: middleware.OwnerKeyRequiredCode, Status: http.StatusForbidden, Meaning: "The action takes an owner key of the project."},
	{Code: "NOT_FOUND", Status: http.StatusNotFound, Meaning: "No such project, ticket, spec or other record; or, for /tickets/next, no ready ticket."},
	{Code: "BLOCKED", Status: http.StatusBadRequest, Meaning: "The ticket cannot start: it has unfinished blockers. The message names them and their statuses."},
	{Code: "CONFLICT", Status: http.StatusConflict, Meaning: "Another agent holds the ticket. The message names it."},
	{Code: "DELETED", Status: http.StatusConflict, Meaning: "The record, or one the request names, was deleted and cannot be changed or used."},
	{Code: "DUPLICATE_PROJECT_SLUG", Status: http.StatusConflict, Meaning: "Another project has this slug."},
	{Code: "DUPLICATE_PROJECT_CODE", Status: http.StatusConflict, Meaning: "Another project has this code."},
	{Code: "DUPLICATE_SUB_PROJECT_SLUG", Status: http.StatusConflict, Meaning: "Another sub-project of the project has this slug."},
	{Code: "PROJECT_CODE_IN_USE", Status: http.StatusConflict, Meaning: "The project's tickets already use its code, so it cannot change."},
	{Code: "DUPLICATE_KEY_NAME", Status: http.StatusConflict, Meaning: "The project already has a key of this name."},
	{Code: "KEY_LIMIT_REACHED", Status: http.StatusConflict, Meaning: "The project has as many keys as it may hold."},
	{Code: "PROJECT_ARCHIVED", Status: http.StatusConflict, Meaning: "The project is archived and read-only. A Hadron Admin can restore it."},
	{Code: "PROJECT_NOT_ARCHIVED", Status: http.StatusConflict, Meaning: "A signed-in Hadron Admin deletes a project only once it is archived."},
	{Code: "LAST_KEY", Status: http.StatusConflict, Meaning: "The project's only key cannot be revoked."},
	{Code: "RUN_ENDED", Status: http.StatusConflict, Meaning: "The agent run has already ended. A run ends once."},
	{Code: "WAVE_NOT_MERGED", Status: http.StatusConflict, Meaning: "A deploy is started on a wave that is merged or deployed, and this wave is neither."},
	{Code: "DEPLOY_RUNNING", Status: http.StatusConflict, Meaning: "The wave already has a running deploy to this environment. The message names it; finish it first."},
	{Code: "DEPLOY_NOT_RUNNING", Status: http.StatusConflict, Meaning: "The wave named in place of a deploy has no running deploy to finish."},
	{Code: "DEPLOY_FINISHED", Status: http.StatusConflict, Meaning: "The deploy has finished with another status. A deploy is finished once; only a succeeded one can still be marked rolled_back."},
	{Code: "LANE_HAS_GATE", Status: http.StatusConflict, Meaning: "The lane already has a gate that is not approved. A lane has one gate at a time; the message names it."},
	{Code: "GATE_NOT_EDITABLE", Status: http.StatusConflict, Meaning: "The gate is submitted or approved: it takes no new item, no item change and no submission. A submitted gate can be withdrawn."},
	{Code: "GATE_SUBMITTED", Status: http.StatusConflict, Meaning: "The run's lane has a submitted gate: the owner is deciding on the lane as it stands, and it takes no new run. The message names the gate; withdraw it first."},
	{Code: "SUBMISSION_CHANGED", Status: http.StatusConflict, Meaning: "A user acceptance mark names a submission that is not the gate's latest. Read the gate and try the item again."},
	{Code: "ACCEPTANCE_INCOMPLETE", Status: http.StatusConflict, Meaning: "The gate cannot be approved: an item of its user acceptance list is not marked, or failed. The message names each."},
	{Code: "GATE_NOT_SUBMITTED", Status: http.StatusConflict, Meaning: "The gate is not submitted, so it cannot be decided, withdrawn or marked. Of two decisions sent at once, the second gets this."},
	{Code: "DUPLICATE_DECISION_KEY", Status: http.StatusConflict, Meaning: "Another current decision of the project has this key."},
	{Code: "DECISION_ANSWERED", Status: http.StatusConflict, Meaning: "The decision already has an answer. The message quotes it; send supersede to replace it."},
	{Code: "DECISION_SUPERSEDED", Status: http.StatusConflict, Meaning: "The decision record has been replaced by a newer one and cannot be changed."},
	{Code: "NOTES_OFF", Status: http.StatusConflict, Meaning: "The project does not use coordinator's notes: its setting coordinator_notes is off."},
	{Code: "COORDINATOR_REQUIRED", Status: http.StatusForbidden, Meaning: "An agent changes a note that is not its own unreviewed suggestion, and did not say that it is the coordinator. The message says how."},
	{Code: "NOTE_CHANGED", Status: http.StatusConflict, Meaning: "Somebody changed the note since the version the request names. Read it and try again."},
	{Code: "NOTE_NOT_ACCEPTED", Status: http.StatusConflict, Meaning: "Only an accepted note can be pinned."},
	{Code: "PIN_LIMIT_REACHED", Status: http.StatusConflict, Meaning: "The project has 10 pinned notes. Unpin one first."},
	{Code: "APPROVAL_REQUIRED", Status: http.StatusForbidden, Meaning: "The change makes a benchmark looser, or voids a run that shows a slowdown or a missed target, and the request does not say which Project Admin or owner approved it. The message says what it is."},
	{Code: "DUPLICATE_BENCHMARK_KEY", Status: http.StatusConflict, Meaning: "The project already has a benchmark with this key."},
	{Code: "BENCHMARK_FLAGGED", Status: http.StatusConflict, Meaning: "The gate cannot be approved: a benchmark is worse or over target in the project's benchmark_environment, or elsewhere when it has no results there, and that is not accepted. The message names each with its decision. A filed ticket does not change it."},
	{Code: "BENCHMARK_RESULTS_MISSING", Status: http.StatusConflict, Meaning: "The gate cannot be approved: an active benchmark has no measured result for the gate's version. The message names each. without_results, a reason, approves all the same."},
	{Code: "ANSWER_OUT_OF_DATE", Status: http.StatusConflict, Meaning: "The answer accepts a result, or approves a number, other than the one the decision is about now. Nothing was recorded. The message has the new figures: read the question again."},
	{Code: "DECISION_SETTLED", Status: http.StatusConflict, Meaning: "The decision about a benchmark was carried out, or the flag it was about is closed, so it takes no other answer. The message says which."},
	{Code: "METRICS_UNAVAILABLE", Status: http.StatusServiceUnavailable, Meaning: "GET /api/v1/metrics could not read its figures from the database in time. Scrape again."},
	{Code: "UNAVAILABLE", Status: http.StatusServiceUnavailable, Meaning: "The key, the project or the ticket could not be looked up, because the database did not answer or for another fault. It says nothing about the key or the record. Try again."},
	{Code: "INTERNAL_ERROR", Status: http.StatusInternalServerError, Meaning: "The server failed. The cause is in its log, not in the message."},
}

// Route is one route of the router under /api/v1.
type Route struct {
	Method string
	// Pattern is the route as the router has it, without a trailing slash:
	// /api/v1/projects/{slug}/tickets/{ticketID}.
	Pattern string
	// Handler names the handler method: TicketHandler.Create.
	Handler string
	// Access is who may call it, read off the middleware in front of it.
	Access openapi.Access
}

// Key is the route's key in routeDocs.
func (rt Route) Key() string { return rt.Method + " " + rt.Pattern }

// Routes walks the router and returns every route under /api/v1, in a stable
// order.
func Routes(router chi.Routes) []Route {
	var routes []Route
	// chi.Walk fails only when the callback does.
	_ = chi.Walk(router, func(method, pattern string, handler http.Handler, mws ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(pattern, apiPrefix+"/") {
			return nil
		}
		routes = append(routes, Route{
			Method:  method,
			Pattern: strings.TrimSuffix(pattern, "/"),
			Handler: handlerName(handler),
			Access:  accessOf(method, pattern, mws),
		})
		return nil
	})
	sort.Slice(routes, func(i, j int) bool { return routes[i].Key() < routes[j].Key() })
	return routes
}

// handlerName turns the runtime's name for a handler method, such as
// ".../handlers.(*TicketHandler).Create-fm", into TicketHandler.Create.
func handlerName(handler http.Handler) string {
	value := reflect.ValueOf(handler)
	if value.Kind() != reflect.Func {
		return ""
	}
	fn := runtime.FuncForPC(value.Pointer())
	if fn == nil {
		return ""
	}
	name := fn.Name()
	name = name[strings.LastIndexByte(name, '/')+1:]
	_, name, _ = strings.Cut(name, ".")
	name = strings.TrimSuffix(name, "-fm")
	return strings.NewReplacer("(", "", ")", "", "*", "").Replace(name)
}

// accessOf says who may call a route. The rules are the router's own:
//
//   - a route behind middleware.RequireOwnerKey or RequireTester takes an
//     owner key;
//   - a route behind middleware.RequirePerson takes somebody signed in;
//   - a route behind middleware.RequireProvisioningKey takes such a key;
//   - every other write takes a key or the web UI (RequireKeyOrBrowser and
//     RequireAnyKeyOrBrowser let reads pass and guard the rest);
//   - a read under a project is keyless unless REQUIRE_API_KEY is set
//     (APIKeyAuth);
//   - any other read is public when routeActions says so, and otherwise open
//     until sign-in is required (RequireCaller).
//
// Only those guards can be recognised as values: they are plain functions,
// and the others are closures, which cannot be compared. So the last three
// rules are restated here from the method and the path, and the auth matrix
// test holds them to the server by sending requests to every route.
func accessOf(method, pattern string, mws []func(http.Handler) http.Handler) openapi.Access {
	ownerGuard, personGuard := reflect.ValueOf(middleware.RequireOwnerKey).Pointer(), reflect.ValueOf(middleware.RequirePerson).Pointer()
	testerGuard := reflect.ValueOf(middleware.RequireTester).Pointer()
	provisioningGuard := reflect.ValueOf(middleware.RequireProvisioningKey).Pointer()
	for _, mw := range mws {
		if reflect.ValueOf(mw).Pointer() == provisioningGuard {
			return openapi.AccessProvisioning
		}
		if reflect.ValueOf(mw).Pointer() == personGuard {
			return openapi.AccessPerson
		}
		if at := reflect.ValueOf(mw).Pointer(); at == ownerGuard || at == testerGuard {
			return openapi.AccessOwner
		}
	}
	switch {
	case method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions:
		return openapi.AccessWrite
	case strings.HasPrefix(pattern, projectPath):
		return openapi.AccessRead
	case routeActions[method+" "+handlers.RouteKey(pattern)] == policy.Public:
		return openapi.AccessPublic
	}
	return openapi.AccessOpen
}

// operationID names an operation after its handler: TicketHandler.Create is
// ticketCreate.
func operationID(handler string) string {
	name := strings.ReplaceAll(strings.Replace(handler, "Handler.", "", 1), ".", "")
	runes := []rune(name)
	for i := 0; i < len(runes) && unicode.IsUpper(runes[i]); i++ {
		// Lower a leading run of capitals, but keep the capital that starts
		// the next word: APIKeyList is apiKeyList.
		if i > 0 && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
			break
		}
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

// tagOf groups operations the way the paths do: by the collection under the
// project, "project" for the project itself, and the first segment for
// routes outside a project.
func tagOf(pattern string) string {
	if rest, ok := strings.CutPrefix(pattern, projectPath); ok {
		if segment, _, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/"); segment != "" {
			return segment
		}
		return "project"
	}
	segment, _, _ := strings.Cut(strings.TrimPrefix(pattern, apiPrefix+"/"), "/")
	return segment
}

// errorStatuses are the error statuses a route answers with because of its
// shape, plus the ones its entry adds. Every route can be refused for a
// credential in the wrong header (401) and for a query parameter it does not
// take (400, from handlers.StrictQuery), and a signed-in person's when
// Catalyst cannot be asked about them, or any request's when its key cannot be
// looked up (503); a write, when it does not come
// from Hadron's own pages (403), and one with a body when it is too large (413).
// One under a project can be asked
// with another project's key (403) or for a project that does not exist (404),
// and a write there meets an archived project (409).
func errorStatuses(rt Route, doc routeDoc) []int {
	statuses := map[int]bool{http.StatusUnauthorized: true, http.StatusBadRequest: true, http.StatusServiceUnavailable: true}
	if rt.Access != openapi.AccessPublic {
		statuses[http.StatusForbidden] = true
	}
	if strings.Contains(rt.Pattern, "{") {
		statuses[http.StatusNotFound] = true
	}
	if rt.Access != openapi.AccessPublic && strings.HasPrefix(rt.Pattern, projectPath) {
		statuses[http.StatusForbidden] = true
		// A write to an archived project.
		if rt.Method != http.MethodGet {
			statuses[http.StatusConflict] = true
		}
	}
	if doc.Body != nil {
		statuses[http.StatusRequestEntityTooLarge] = true
	}
	for _, status := range doc.Errors {
		statuses[status] = true
	}
	out := make([]int, 0, len(statuses))
	for status := range statuses {
		out = append(out, status)
	}
	sort.Ints(out)
	return out
}

// Document builds the OpenAPI document for a router. The second result lists
// what is wrong with it: a route with no entry in routeDocs, an entry for a
// route that does not exist, and anything the reflector could not represent.
// The document is complete as far as the router goes either way: a route
// with no entry is still in it, without schemas.
func Document(router chi.Routes) (*openapi.Document, []string) {
	var problems []string
	var operations []openapi.Operation
	served := map[string]bool{}

	for _, rt := range Routes(router) {
		served[rt.Key()] = true
		doc, documented := routeDocs[rt.Key()]
		if !documented {
			problems = append(problems, fmt.Sprintf("%s is served and has no entry in routeDocs", rt.Key()))
		}
		status := doc.Status
		if status == 0 {
			status = http.StatusOK
			if doc.Data == nil && len(doc.Media) == 0 && documented {
				status = http.StatusNoContent
			}
		}
		query, wrong := queryOf(rt.Key(), doc.Query)
		if documented {
			problems = append(problems, wrong...)
		}
		operations = append(operations, openapi.Operation{
			Method:       rt.Method,
			Path:         rt.Pattern,
			ID:           operationID(rt.Handler),
			Summary:      doc.Summary,
			Description:  doc.Description,
			Tag:          tagOf(rt.Pattern),
			Access:       rt.Access,
			Query:        query,
			Headers:      doc.Headers,
			Body:         doc.Body,
			OptionalBody: doc.OptionalBody,
			Success:      status,
			AlsoSuccess:  doc.AlsoSuccess,
			Data:         doc.Data,
			Paginated:    doc.Page,
			Media:        doc.Media,
			Errors:       errorStatuses(rt, doc),
		})
	}
	for key := range routeDocs {
		if !served[key] {
			problems = append(problems, fmt.Sprintf("routeDocs has an entry for %s, which the router does not serve", key))
		}
	}

	build := version.Get()
	document, reflector := openapi.Build(openapi.Config{
		Title: "Hadron API",
		Description: "Ticketing for human and AI coding agents. This document is generated from the server's router and its Go structs, so it describes the build that served it.\n\n" +
			"Every JSON success is `{\"data\": ..., \"meta\": {...}}`; a list is `{\"data\": {\"items\": [...], \"pagination\": {...}}}`. " +
			"Every error is `{\"error\": {\"code\", \"message\"}, \"meta\": {...}}`.\n\n" +
			"Each operation says who may call it in `" + openapi.AccessExtension + "`: " +
			"`public` (anyone), `read` (no key needed unless the server runs with REQUIRE_API_KEY=true), " +
			"`write` (a key in X-API-Key, or the web UI in a browser: a request whose Origin is the server's own host or one listed in CORS_ORIGINS), `owner` (an owner key of the project), `person` (somebody signed in to the web UI, and no key) or `provisioning` (a provisioning key).\n\n" +
			"GET /api/v1/agent-api is the same API as a Markdown reference with curl examples.",
		Version:    build.Version,
		Commit:     build.Commit,
		Meta:       typeOf[models.ResponseMeta](),
		Error:      typeOf[models.APIError](),
		Pagination: typeOf[models.PaginationMeta](),
		ErrorCodes: errorCodes,
		PathParams: pathParams,
		Custom:     customSchemas,
		Variants:   map[reflect.Type][]reflect.Type{typeOf[models.EventData](): eventDataVariants()},
	}, operations)

	problems = append(problems, reflector.Problems...)
	for _, name := range reflector.UnlistedStrings {
		problems = append(problems, name+" is a named string type without EnumValues, so its values are not in the document")
	}
	sort.Strings(problems)
	return document, problems
}

// documentJSON is what GET /api/v1/openapi.json serves.
func documentJSON(router chi.Routes) ([]byte, error) {
	document, _ := Document(router)
	return json.Marshal(document)
}
