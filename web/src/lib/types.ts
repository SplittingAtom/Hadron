/** What a person may do in a project: read; also create and edit; everything. */
export type ProjectRole = "viewer" | "contributor" | "admin";

/** A person or a Catalyst group with a role in a project. */
export interface Member {
  id: string;
  kind: "person" | "group";
  principal_id: string;
  role: ProjectRole;
  name: string;
  email?: string;
  /** A group that Catalyst no longer has. */
  missing?: boolean;
  created_at: string;
  updated_at: string;
}

/** Somebody, or a group, that a search of Catalyst found. */
export type MemberCandidate = Pick<Member, "kind" | "principal_id" | "name" | "email">;
export type MemberAddRequest = Pick<Member, "kind" | "principal_id" | "role">;

export interface Project {
  id: string;
  name: string;
  slug: string;
  code?: string;
  description?: string;
  repository?: string;
  default_branch: string;
  settings?: ProjectSettings;
  created_at: string;
  updated_at: string;
  /** Read-only, and left out of lists, since then. */
  archived_at?: string;
  /** The role of whoever is signed in; absent with nobody signed in. */
  your_role?: ProjectRole;
  /** Told to a Hadron Admin: nobody was made an Admin of it. */
  no_admin?: boolean;
}

// ProjectSettings. The server returns every setting below agent_defaults with
// its value in effect, the default when the project never set it. In an
// update, a setting that is left out is kept.
export interface ProjectSettings {
  labels?: string[];
  default_branch?: string;
  agent_defaults?: AgentDefaults;
  /** Events move tickets: pr_opened to in review, merged to done. */
  merged_means_done?: boolean;
  /** Minutes after a lane's last heartbeat at which the lane is stale. */
  lane_stale_minutes?: number;
  /** Minutes an agent run may be running before it is overdue, by role. */
  run_overdue_minutes?: RunOverdueMinutes;
  /** The agent cap a new lane gets, 3 by default. Only an owner key changes it. */
  default_agent_cap?: number;
  /** The GitHub sync job records this project's pull requests as events. Only an owner key changes it. */
  github_sync?: boolean;
  /** The project's memories are coordinator's notes. */
  coordinator_notes?: boolean;
  /** The environment gates and the Benchmarks page look at. Only an owner key changes it. */
  benchmark_environment?: string;
  /** The project has no benchmarks on purpose, and the dashboard does not remind anybody. */
  benchmarks_not_needed?: boolean;
}

export type NoteStatus = "unreviewed" | "accepted" | "removed";
export type NoteType = "fact" | "definition" | "convention" | "howto" | "warning" | "plan";
export type NoteRemovalReason = "wrong" | "out_of_date" | "duplicate" | "other";

/** What a note says, and what each of its versions said. */
interface NoteContent {
  title: string;
  body: string;
  type: NoteType;
  status: NoteStatus;
  pinned: boolean;
  /** A date, such as 2026-01-31, after which the note may be out of date. */
  review_on?: string;
  removal_reason?: NoteRemovalReason;
}

/** A memory of a project with coordinator's notes. */
export interface Note extends NoteContent {
  id: string;
  /** The note's reference, HDN-N12. */
  display_id: string;
  author?: string;
  created_at: string;
  out_of_date: boolean;
  /** An edit names the version it started from. */
  version: number;
  updated_by?: string;
  updated_at: string;
}

export interface NoteVersion extends NoteContent {
  version: number;
  change: "created" | "edited" | "accepted" | "pinned" | "unpinned" | "removed" | "restored";
  changed_by?: string;
  changed_at: string;
  /** Whoever made the change said they coordinate. */
  as_coordinator: boolean;
}

export interface NoteCounts {
  unreviewed: number;
  accepted: number;
  removed: number;
  pinned: number;
  out_of_date: number;
}

/** Without a status the removed ones are left out. */
export interface NoteFilter {
  status?: NoteStatus;
  out_of_date?: "true";
}

export interface NoteUpdateRequest extends Partial<Pick<NoteContent, "title" | "body" | "type" | "review_on">> {
  version: number;
}

export interface NoteActionRequest {
  version: number;
}

export interface RunOverdueMinutes {
  implementer?: number;
  reviewer?: number;
  chore?: number;
  other?: number;
}

export interface AgentDefaults {
  provider?: string;
  max_attempts?: number;
  timeout_minutes?: number;
}

export interface SubProject {
  id: string;
  project_id: string;
  name: string;
  slug: string;
  description?: string;
  path?: string;
  created_at: string;
  updated_at: string;
}

export type SpecStatus = "draft" | "review" | "approved" | "in_progress" | "complete";

export interface AcceptanceCriterion {
  id: string;
  description: string;
  passed?: boolean;
}

export interface Spec {
  id: string;
  /** The spec's short reference, HDN-S3. */
  display_id: string;
  project_id: string;
  sub_project_id?: string;
  title: string;
  description: string;
  goals: string[];
  architecture: string;
  constraints?: string[];
  acceptance_criteria: AcceptanceCriterion[];
  status: SpecStatus;
  author: string;
  reviewers?: string[];
  approved_by?: string;
  approved_at?: string;
  created_at: string;
  updated_at: string;
  // Set when the spec has been deleted: it is still readable by its link.
  deleted_at?: string;
  deleted_by?: string;
}

export type TicketStatus =
  | "backlog"
  | "ready"
  | "assigned"
  | "in_progress"
  | "in_review"
  | "done"
  | "blocked"
  | "changes_requested"
  | "cancelled";

export type TicketType = "feature" | "enhancement" | "optimization" | "bug";
export type PriorityLevel = "critical" | "high" | "medium" | "low";
export type EffortLevel = "trivial" | "small" | "medium" | "large" | "epic";

// One side of a cost: the measured figures or the estimated ones.
export interface CostPart {
  tokens_in: number;
  tokens_out: number;
  dollars: number;
}

// What the ended agent runs of one model cost a ticket.
export interface ModelCost extends CostPart {
  model: string;
  runs: number;
  measured: CostPart;
  estimated: CostPart;
}

// tokens_in, tokens_out and dollars are the totals; measured and estimated
// add up to them. A ticket with agent runs also says where its cost came
// from: reported is what cost reports added, runs the sum of its ended runs.
// The totals and the two sides are the sum of both, so nothing that shows a
// cost has to add them.
export interface AgentCost {
  tokens_in: number;
  tokens_out: number;
  dollars: number;
  model?: string;
  measured?: CostPart;
  estimated?: CostPart;
  reported?: { measured: CostPart; estimated: CostPart };
  runs?: { count: number; measured: CostPart; estimated: CostPart; by_model: ModelCost[] };
}

// How much of a total, in dollars or in tokens, was measured and how much estimated.
export interface CostSplit {
  measured: number;
  estimated: number;
}

export interface CriterionResult {
  criterion_id: string;
  passed: boolean;
  notes?: string;
}

export type TicketLinkType = "duplicates" | "supersedes" | "related";

export interface TicketLink {
  type: TicketLinkType;
  direction: "out" | "in";
  ticket_id: string;
  display_id?: string;
  title: string;
  status: TicketStatus;
  // True when the ticket at the other end has been deleted.
  deleted?: boolean;
}

// One dependency, seen from the ticket it is listed on: "blocked_by" means the
// other ticket must be finished first, "blocks" means the other ticket waits
// on this one.
export interface TicketDependency {
  direction: "blocked_by" | "blocks";
  ticket_id: string;
  display_id?: string;
  title: string;
  status: TicketStatus;
  // True while the dependency holds the blocked ticket up.
  blocking: boolean;
  // True when the ticket at the other end has been deleted.
  deleted?: boolean;
}

// A ticket that a text names by its display id, such as HDN-12. The server
// works these out when the text is read.
export interface TicketReference {
  display_id: string;
  ticket_id: string;
  title: string;
  status: TicketStatus;
  // True when the ticket referred to has been deleted.
  deleted?: boolean;
}

// The pipeline stages, in order, and waiting_on_owner, which a ticket shows
// while it has an open decision.
export type TicketStage =
  | "building"
  | "in_ci"
  | "in_review"
  | "in_merge_queue"
  | "merged"
  | "deployed"
  | "waiting_on_owner";

export interface Ticket {
  id: string;
  display_id?: string;
  project_id: string;
  sub_project_id?: string;
  spec_id?: string;
  parent_ticket_id?: string;
  title: string;
  description: string;
  acceptance_criteria: AcceptanceCriterion[];
  ticket_type: TicketType;
  priority: PriorityLevel;
  effort?: EffortLevel;
  labels?: string[];
  branch?: string;
  pull_request_url?: string;
  target_branch?: string;
  repository?: string;
  status: TicketStatus;
  // Where the ticket stands in the pipeline. Derived by the server from the
  // latest milestone event and open decisions; never sent in a request.
  stage?: TicketStage;
  assigned_to?: string;
  agent_provider?: string;
  started_at?: string;
  completed_at?: string;
  closed_at?: string;
  closed_by?: string;
  agent_notes?: string;
  attempts: number;
  cost?: AgentCost;
  criteria_results?: CriterionResult[];
  reviewer?: string;
  review_notes?: string;
  blocks?: string[];
  blocked_by?: string[];
  dependencies?: TicketDependency[];
  links?: TicketLink[];
  // Tickets named in the description, notes and evidence. Read by id only.
  references?: TicketReference[];
  // Set when the ticket has been deleted: it is still readable by its link.
  deleted_at?: string;
  deleted_by?: string;
  idempotency_key?: string;
  completion_summary?: string;
  commit_sha?: string;
  verification?: string;
  // What else shows the work was done: each item a URL or Markdown.
  evidence?: string[];
  created_at: string;
  updated_at: string;
}

// What sort of note a log entry is. Separate from event_type, which says what
// happened in the ticket's lifecycle.
export type LogKind = "info" | "warning" | "decision" | "queue_drop" | "flake";

export interface ExecutionLogEntry {
  id: string;
  ticket_id: string;
  attempt: number;
  timestamp: string;
  event_type: string;
  kind: LogKind;
  message: string;
  metadata?: Record<string, unknown>;
  references?: TicketReference[];
}

// Cross-project agent activity feed
export interface ActivityEvent {
  id: string;
  ticket_id: string;
  attempt: number;
  timestamp: string;
  event_type: string;
  message: string;
  metadata?: Record<string, unknown>;
  ticket_display_id?: string;
  ticket_title: string;
  ticket_status: TicketStatus;
  assigned_to?: string;
  project_slug: string;
  project_name: string;
}

export interface ActivityTicket {
  id: string;
  display_id?: string;
  title: string;
  status: TicketStatus;
  priority: PriorityLevel;
  ticket_type: TicketType;
  assigned_to?: string;
  updated_at: string;
  project_slug: string;
  project_name: string;
  cost?: AgentCost;
}

export interface ActiveAgent {
  name: string;
  project_slug: string;
  project_name: string;
  active_tickets: number;
  last_activity: string;
}

// One row of the feed's timeline. `event` says what happened within the
// kind: a log entry's event_type, a milestone's type, a run's status, or a
// lane entry's event (gate_rejected, deploy_failed, cap_exceeded, ...).
export type ActivityKind = "log" | "milestone" | "run_started" | "run_ended" | "lane";

export interface ActivityRun {
  id: string;
  role: string;
  model?: string;
  label?: string;
  status: string;
  started_at: string;
  ended_at?: string;
  duration_seconds: number;
  overdue: boolean;
}

export interface ActivityItem {
  id: string;
  kind: ActivityKind;
  at: string;
  event: string;
  summary: string;
  detail?: string;
  attention: boolean;
  project_slug: string;
  project_name: string;
  ticket_id?: string;
  ticket_display_id?: string;
  ticket_title?: string;
  ticket_status?: TicketStatus;
  lane_display_id?: string;
  lane_name?: string;
  wave_display_id?: string;
  run?: ActivityRun;
  actor?: string;
  // The rest of a burst about the same ticket or run, newest first.
  earlier?: ActivityItem[];
}

export interface ActivityStaleLane {
  project_slug: string;
  project_name: string;
  display_id: string;
  name: string;
  coordinator?: string;
  last_heartbeat_at?: string;
  heartbeat_age_seconds?: number;
  stale_after_seconds: number;
}

export interface ActivityOverdueRun {
  project_slug: string;
  project_name: string;
  id: string;
  role: string;
  model?: string;
  label?: string;
  lane_display_id?: string;
  ticket_display_id?: string;
  ticket_title?: string;
  started_at: string;
  running_seconds: number;
  overdue_after_seconds: number;
  overdue_by_seconds: number;
}

export interface ActivityAttention {
  stale_lanes: ActivityStaleLane[];
  overdue_runs: ActivityOverdueRun[];
}

export interface ActivityFeed {
  events: ActivityEvent[];
  tickets: ActivityTicket[];
  agents: ActiveAgent[];
  timeline: ActivityItem[];
  attention: ActivityAttention;
}

export interface PaginatedResponse<T> {
  data: T[];
  total: number;
  page: number;
  limit: number;
}

export interface StatusCount {
  status: string;
  count: number;
}

export interface AnalyticsOverview {
  tickets_open: number;
  tickets_done: number;
  tickets_cancelled: number;
  tickets_total: number;
  tickets_by_status: StatusCount[] | null;
  specs_active: number;
  specs_draft: number;
  specs_total: number;
  active_agents: number;
  total_cost: number;
  total_cost_split?: CostSplit;
  total_cost_by_type: CostBreakdown[] | null;
  weekly_cost: number;
  weekly_cost_split?: CostSplit;
  weekly_cost_by_type: CostBreakdown[] | null;
  weekly_cost_by_day: DailyCostPoint[] | null;
  // Tokens in plus tokens out, beside the dollar totals.
  total_tokens?: number;
  total_tokens_split?: CostSplit;
  weekly_tokens?: number;
  weekly_tokens_split?: CostSplit;
}

export interface DailyCostPoint {
  date: string;
  dollars: number;
  tokens?: number;
}

export interface VelocityPoint {
  date: string;
  count: number;
}

export interface CostBreakdown {
  label: string;
  dollars: number;
  measured_dollars?: number;
  estimated_dollars?: number;
  count: number;
  tokens?: number;
  measured_tokens?: number;
  estimated_tokens?: number;
}

export interface AgentStats {
  agent: string;
  total: number;
  done: number;
  success_rate: number;
  total_cost: number;
  total_cost_split?: CostSplit;
  avg_cost: number;
  total_tokens?: number;
  total_tokens_split?: CostSplit;
}

export interface SpecProgress {
  spec_id: string;
  title: string;
  status: string;
  total: number;
  done: number;
  progress: number;
}

export interface AnalyticsSummary {
  overview: AnalyticsOverview;
  velocity: VelocityPoint[] | null;
  cost_by_type: CostBreakdown[] | null;
  cost_by_agent: CostBreakdown[] | null;
  agents: AgentStats[] | null;
  spec_progress: SpecProgress[] | null;
  acceptance_rate: number;
  total_done: number;
  first_attempt_done: number;
}

export interface Suggestion {
  id: string;
  project_id: string;
  project_name: string;
  project_slug: string;
  body: string;
  author?: string;
  status: "open" | "accepted" | "dismissed";
  created_at: string;
  updated_at: string;
}

// A question put to the owner and, once it is answered, the answer. A record
// is about exactly one of a ticket, a spec or a lane, and is never edited: a
// changed answer is a new record that supersedes the old one.
export type DecisionStatus = "open" | "decided" | "superseded";

export interface Decision {
  id: string;
  project_id: string;
  key: string;
  question: string;
  options: string[] | null;
  status: DecisionStatus;
  chosen?: string;
  note?: string;
  // decided_by is who made the decision, recorded_by who entered the answer
  // and asked_by who created the record.
  decided_by?: string;
  decided_at?: string;
  asked_by: string;
  recorded_by?: string;
  ticket_id?: string;
  ticket_display_id?: string;
  spec_id?: string;
  lane_id?: string;
  lane_display_id?: string;
  benchmark_id?: string;
  benchmark_display_id?: string;
  benchmark_environment?: string;
  // Set on the question Hadron asks about a flag, whose answer it carries out.
  benchmark_flag_id?: string;
  // A number to approve. Hadron puts it in force.
  benchmark_proposal?: { field: string; value: number };
  // The ticket that was filed for the flag.
  benchmark_ticket?: string;
  supersedes_id?: string;
  superseded_by_id?: string;
  superseded_at?: string;
  created_at: string;
  updated_at: string;
}

// One decision with the records it replaced, the most recent first.
export interface DecisionDetail extends Decision {
  history: Decision[] | null;
}

// Request bodies and query strings.
//
// The server refuses a body field or a query parameter it does not know, so
// each type below lists exactly what one endpoint takes and nothing else: it
// mirrors the Go request struct named beside it (internal/models), and an
// object literal with any other field does not compile. That check is made
// for a literal only: build a body field by field, and do not pass a record
// read from the server back as one. The types are written by hand; when a
// struct changes, its type here changes with it.

// CreateProjectRequest.
export interface ProjectCreateRequest {
  name: string;
  slug: string;
  code: string;
  description?: string;
  repository?: string;
  default_branch?: string;
  settings?: ProjectSettings;
}

// UpdateProjectRequest: only the fields sent change.
export interface ProjectUpdateRequest {
  name?: string;
  code?: string;
  description?: string;
  repository?: string;
  default_branch?: string;
  settings?: ProjectSettings;
}

// CreateSubProjectRequest.
export interface SubProjectCreateRequest {
  name: string;
  slug: string;
  description?: string;
  path?: string;
}

// UpdateSubProjectRequest. A sub-project's slug does not change.
export interface SubProjectUpdateRequest {
  name?: string;
  description?: string;
  path?: string;
}

// CreateSpecRequest.
export interface SpecCreateRequest {
  sub_project_id?: string;
  title: string;
  description: string;
  goals?: string[];
  architecture?: string;
  constraints?: string[];
  acceptance_criteria?: AcceptanceCriterion[];
  author: string;
  reviewers?: string[];
}

// UpdateSpecRequest. The status changes through a transition.
export interface SpecUpdateRequest {
  title?: string;
  description?: string;
  goals?: string[];
  architecture?: string;
  constraints?: string[];
  acceptance_criteria?: AcceptanceCriterion[];
  reviewers?: string[];
}

// TransitionSpecRequest. approved_by is required to approve.
export interface SpecTransitionRequest {
  status: SpecStatus;
  approved_by?: string;
}

// The query of GET /specs, without the paging.
export interface SpecListParams {
  status?: SpecStatus;
}

// LinkTicketRequest. ticket_id is a UUID or a display id.
export interface TicketLinkRequest {
  ticket_id: string;
  link_type: TicketLinkType;
}

// CreateTicketRequest. parent_ticket_id, blocks, blocked_by and the links name
// tickets by UUID or display id.
export interface TicketCreateRequest {
  sub_project_id?: string;
  spec_id?: string;
  parent_ticket_id?: string;
  title: string;
  description: string;
  acceptance_criteria?: AcceptanceCriterion[];
  ticket_type?: TicketType;
  priority?: PriorityLevel;
  effort?: EffortLevel;
  labels?: string[];
  target_branch?: string;
  repository?: string;
  status?: "backlog" | "ready";
  blocks?: string[];
  blocked_by?: string[];
  links?: TicketLinkRequest[];
  idempotency_key?: string;
}

// UpdateTicketRequest: only the fields sent change. A spec_id or a
// sub_project_id moves the ticket there, and null takes it out. The status is
// not here: it changes through a transition.
export interface TicketUpdateRequest {
  sub_project_id?: string | null;
  spec_id?: string | null;
  title?: string;
  description?: string;
  acceptance_criteria?: AcceptanceCriterion[];
  ticket_type?: TicketType;
  priority?: PriorityLevel;
  effort?: EffortLevel;
  labels?: string[];
  target_branch?: string;
  repository?: string;
  reviewer?: string;
  review_notes?: string;
}

// BulkLabelRequest: the ticket's other labels stay.
export interface BulkLabelRequest {
  tickets: string[];
  add?: string[];
  remove?: string[];
}

// BulkResponse, as far as the web UI reads it.
export interface BulkResponse {
  results: { ref: string; ok: boolean; error?: { code: string; message: string } }[];
}

// TransitionTicketRequest. reason is required to cancel.
export interface TicketTransitionRequest {
  status: TicketStatus;
  reason?: string;
  agent_id?: string;
}

// ReopenTicketRequest. Sent with an owner key.
export interface TicketReopenRequest {
  reason: string;
}

// DecideGateRequest. Sent with an owner key. A rejection needs notes.
export interface GateDecideRequest {
  decision: "approve" | "reject";
  notes?: string;
  without_results?: string;
}

// The one field of UpdateLaneRequest the web UI sends, with an owner key.
export interface LaneCapRequest {
  agent_cap: number;
}

// DependencyRequest: tickets by UUID or display id.
export interface TicketDependencyRequest {
  blocked_by?: string[];
  blocks?: string[];
}

// CompleteTicketRequest.
export interface TicketCompleteRequest {
  summary: string;
  branch?: string;
  pr_url?: string;
  commit_sha?: string;
  verification?: string;
}

// ReportCostRequest: what was spent since the last report. A report that
// does not say "estimated": false counts as an estimate.
export interface CostReportRequest {
  tokens_in: number;
  tokens_out: number;
  dollars: number;
  model?: string;
  estimated?: boolean;
}

// ReportCriterionRequest.
export interface CriterionReportRequest {
  passed: boolean;
  notes?: string;
}

// PostNotesRequest.
export interface NotesRequest {
  notes: string;
}

// AppendLogRequest.
export interface LogAppendRequest {
  event_type: string;
  kind?: LogKind;
  message: string;
  metadata?: Record<string, unknown>;
}

// CreateSuggestionRequest.
export interface SuggestionCreateRequest {
  project_slug: string;
  body: string;
  author?: string;
}

// The body of PATCH /suggestions.
export interface SuggestionStatusRequest {
  status: Suggestion["status"];
}

// The filters and the sort of GET /tickets, /tickets/count and
// /tickets/summary (ticketFilterParams in internal/api/handlers). status,
// type, ticket_type, priority and label take a comma-separated list.
export interface TicketFilterParams {
  status?: string;
  type?: string;
  ticket_type?: string;
  priority?: string;
  spec_id?: string;
  sub_project_id?: string;
  assigned_to?: string;
  label?: string;
  search?: string;
  q?: string;
  created_after?: string;
  created_before?: string;
  closed_after?: string;
  closed_before?: string;
  updated_after?: string;
  sort?: TicketSortColumn;
  order?: "asc" | "desc";
}

export type TicketSortColumn =
  | "created_at"
  | "updated_at"
  | "closed_at"
  | "started_at"
  | "completed_at"
  | "priority"
  | "status"
  | "ticket_type"
  | "display_id"
  | "title";

// The query of GET /tickets: the filters and one page. per_page is at most
// 200 and is 50 when left out.
export interface TicketListParams extends TicketFilterParams {
  page?: string;
  per_page?: string;
}

// The answer of GET /tickets/summary: the tickets a filter selects, counted.
// by_status has every status, zero included.
export interface TicketSummary {
  total: number;
  by_status: Record<TicketStatus, number>;
  by_label: Record<string, number>;
  // Keyed by display id (HDN-L3, HDN-L3-W2); empty without lanes.
  by_lane: Record<string, number>;
  by_wave: Record<string, number>;
}

export interface ProjectCreateResponse {
  project: Project;
  api_key: string;
}

export type ApiKeyRole = "agent" | "owner";

// The most a key may do. No key has a Project Admin's rights.
export type KeyAccess = "viewer" | "contributor";

export type ToolSet = "reader" | "core" | "planner" | "coordinator";

export interface ApiKey {
  id: string;
  project_id: string;
  name: string;
  key_prefix: string;
  role: ApiKeyRole;
  access: KeyAccess;
  // Whose personal key it is. A key of the project has neither.
  owner_id?: string;
  owner_name?: string;
  // A label naming the agent the key was issued to.
  agent_id?: string;
  // The MCP tools the key sees.
  tool_set: ToolSet;
  // After this moment the key is refused.
  expires_at?: string;
  last_used_at?: string;
  created_at: string;
}

// Returned only on create/rotate — includes the plaintext secret once.
export interface ApiKeyWithSecret extends ApiKey {
  api_key: string;
}

// CreateAPIKeyRequest. role is agent unless an owner key asks for owner.
export interface ApiKeyCreateRequest {
  name: string;
  role?: ApiKeyRole;
  access?: KeyAccess;
  // A key of their own, for whoever is signed in.
  personal?: boolean;
  agent_id?: string;
  tool_set?: ToolSet;
  expires_at?: string;
}

// UpdateAPIKeyRequest.
export interface ApiKeyUpdateRequest {
  tool_set: ToolSet;
}

// A key of no project, which creates projects and revokes the keys it made.
export interface ProvisioningKey {
  id: string;
  name: string;
  key_prefix: string;
  created_by?: string;
  created_by_name?: string;
  expires_at: string;
  last_used_at?: string;
  created_at: string;
}

// The secret is in the answer to creating the key, and in no other.
export interface ProvisioningKeyWithSecret extends ProvisioningKey {
  provisioning_key: string;
}

/** One kind of request that came with neither a session nor a key. */
export interface UnsignedCaller {
  method: string;
  // The route's pattern: /api/v1/projects/{slug}/tickets.
  route: string;
  // The program's name, or browser, unnamed or other.
  client: string;
  requests: number;
  first_seen: string;
  last_seen: string;
}

export interface UnsignedCallersReport {
  sign_in: Me["sign_in"];
  days: number;
  // callers has the latest 500 of them.
  total: number;
  callers: UnsignedCaller[];
}

/** What an entry of the audit log records (models.AuditActions). */
export type AuditAction =
  | "sign_in"
  | "sign_in_refused"
  | "sign_out"
  | "session_ended"
  | "admin_recovered"
  | "admin_visit"
  | "gate_decided"
  | "ticket_reopened"
  | "note_erased"
  | "settings_changed"
  | "project_created"
  | "project_archived"
  | "project_restored"
  | "project_deleted"
  | "member_added"
  | "member_changed"
  | "member_removed"
  | "key_created"
  | "key_changed"
  | "key_rotated"
  | "key_revoked"
  | "provisioning_key_created"
  | "provisioning_key_revoked";

export interface AuditEntry {
  id: number;
  at: string;
  action: AuditAction;
  // Who did it, by name; empty for a refused sign-in of nobody known.
  actor: string;
  // Absent when it was no person who is known.
  user_id?: string;
  project_id?: string;
  // The project may be deleted since.
  project_slug?: string;
  detail: Record<string, unknown>;
}

export interface AuditFilter {
  // A user id, or a part of a name.
  person?: string;
  action?: AuditAction;
  after?: string;
  before?: string;
  // An id or a slug; of the whole log only.
  project?: string;
}

// CreateProvisioningKeyRequest.
export interface ProvisioningKeyCreateRequest {
  name: string;
  // At most 365 days from now.
  expires_at: string;
}

// CreateDecisionRequest. Exactly one of ticket_id, spec_id and lane_id says
// what the decision is about; chosen and decided_by go together.
export interface DecisionCreateRequest {
  key: string;
  question: string;
  options?: string[];
  ticket_id?: string;
  spec_id?: string;
  lane_id?: string;
  supersedes?: string;
  chosen?: string;
  note?: string;
  decided_by?: string;
  decided_at?: string;
  agent_id?: string;
}

// AnswerDecisionRequest. supersede lets the answer replace one already given.
export interface DecisionAnswerRequest {
  chosen: string;
  decided_by: string;
  note?: string;
  decided_at?: string;
  supersede?: boolean;
  agent_id?: string;
}

// The query of GET /decisions, without the paging. Without a status the list
// holds the current records, open and decided.
export interface DecisionListParams {
  q?: string;
  status?: DecisionStatus;
  key?: string;
  ticket_id?: string;
  spec_id?: string;
  lane_id?: string;
}

// Lanes, waves, runs, gates and deploys, as the lane pages read them.

export type LaneStatus = "planned" | "active" | "at_gate" | "closed" | "abandoned";
export type WaveStatus = "planned" | "active" | "merged" | "deployed" | "closed" | "cancelled";
export type LaneLogEntryKind = "note" | "plan_change" | "next" | "status" | "decision" | "cap_exceeded";
export type GateStatus = "open" | "submitted" | "approved" | "rejected";
export type GateItemKind = "check" | "decision" | "deploy_step";
export type GateItemState = "open" | "done" | "waived";
export type DeployStatus = "running" | "succeeded" | "failed" | "rolled_back";
export type RunRole = "implementer" | "reviewer" | "chore" | "other";
export type RunStatus = "running" | "succeeded" | "failed" | "abandoned";
export type TicketEventType =
  | "pr_opened"
  | "ci"
  | "review"
  | "fix_round"
  | "merge_queued"
  | "merge_dropped"
  | "merged"
  | "flaky_test"
  | "deployed";

export interface Lane {
  id: string;
  project_id: string;
  number: number;
  display_id: string;
  name: string;
  goal?: string;
  spec_id?: string;
  status: LaneStatus;
  agent_cap: number;
  next?: string;
  next_updated_at?: string;
  coordinator?: string;
  last_heartbeat_at?: string;
  requires_gate_id?: string;
  started_at?: string;
  closed_at?: string;
  created_at: string;
  updated_at: string;
  // Whether an active lane's coordinator has gone quiet. A server that does
  // not compute it leaves it out, and then nothing is said either way.
  stale?: boolean;
  heartbeat_age_seconds?: number;
}

// A ticket's latest milestone event, as a wave lists it.
export interface WaveTicketEvent {
  type: TicketEventType;
  occurred_at: string;
  data?: Record<string, unknown> | null;
}

export interface WaveTicket {
  ticket_id: string;
  display_id?: string;
  title: string;
  status: TicketStatus;
  priority: PriorityLevel;
  position: number;
  added_at: string;
  stage?: TicketStage;
  last_event?: WaveTicketEvent;
  pull_request?: { number: number; url?: string };
}

export interface Wave {
  id: string;
  lane_id: string;
  seq: number;
  display_id: string;
  name?: string;
  status: WaveStatus;
  started_at?: string;
  merged_at?: string;
  deployed_at?: string;
  closed_at?: string;
  created_at: string;
  updated_at: string;
}

export interface WaveDetail extends Wave {
  tickets: WaveTicket[] | null;
}

export interface GateItem {
  id: string;
  gate_id: string;
  text: string;
  source_ticket_id?: string;
  source_ticket_display_id?: string;
  kind: GateItemKind;
  state: GateItemState;
  waive_note?: string;
  created_by?: string;
  resolved_by?: string;
  resolved_at?: string;
  created_at: string;
  updated_at: string;
}

export type AcceptanceResult = "passed" | "failed" | "skipped";

export interface AcceptanceMark {
  submission: number;
  result: AcceptanceResult;
  note?: string;
  marked_by: string;
  marked_at: string;
}

// One thing for a person to try before a gate is approved.
export interface AcceptanceItem {
  id: string;
  gate_id: string;
  step: string;
  expect: string;
  url?: string;
  source_ticket_id?: string;
  source_ticket_display_id?: string;
  created_by?: string;
  // Of the gate's latest submission, and the latest from before it.
  mark?: AcceptanceMark;
  previous?: AcceptanceMark;
  created_at: string;
  updated_at: string;
}

export interface GateAcceptance {
  total: number;
  passed: number;
  failed: number;
  skipped: number;
  unmarked: number;
  complete: boolean;
  items: AcceptanceItem[];
}

export interface AcceptanceMarkRequest {
  submission: number;
  result: AcceptanceResult;
  note?: string;
}

export interface LaneSummary {
  id: string;
  display_id: string;
  name: string;
  status: LaneStatus;
}

export interface GateSummary {
  id: string;
  display_id: string;
  lane_id: string;
  lane_display_id: string;
  title: string;
  status: GateStatus;
}

// A gate with its checklist. round counts the submissions. After a
// resubmission decided_by, decided_at and decision_notes still describe the
// rejection before it, until the owner decides again.
export interface Gate {
  id: string;
  project_id: string;
  lane_id: string;
  seq: number;
  display_id: string;
  lane_display_id: string;
  title: string;
  status: GateStatus;
  evidence?: string;
  round: number;
  submission: number;
  created_by?: string;
  submitted_by?: string;
  submitted_at?: string;
  decided_by?: string;
  decided_at?: string;
  decision_notes?: string;
  open_items: number;
  created_at: string;
  updated_at: string;
  items: GateItem[] | null;
  acceptance: GateAcceptance;
  unblocks: LaneSummary[] | null;
  // Why it was approved though benchmarks had no result for its version.
  approved_without_results?: string;
  // What it needs of the project's benchmarks. Left out of an approved gate,
  // and in a project without active benchmarks.
  benchmarks?: GateBenchmarks;
}

// Benchmarks: what the project watches, and how it stands.
export type BenchmarkState = "new" | "steady" | "better" | "worse" | "failed";

export interface BenchmarkRun {
  id: string;
  run_key: string;
  environment: string;
  version: string;
  measured_at: string;
  note?: string;
  // Measured differently: shown, and never compared.
  history: boolean;
  created_at: string;
  voided_at?: string;
  void_reason?: string;
  result_count: number;
  failed_count: number;
}

export interface BenchmarkMeasurement {
  value: number;
  samples?: number;
}

export interface BenchmarkResult {
  unit: string;
  method: number;
  first?: BenchmarkMeasurement;
  second?: BenchmarkMeasurement;
  // The better of first and second; null when it could not be measured.
  value: number | null;
  data_size?: { count: number; of: string };
  error?: string;
  compared: boolean;
  run?: BenchmarkRun;
}

export interface BenchmarkBaseline {
  environment: string;
  method: number;
  value: number;
  created_at: string;
  replaced_at?: string;
}

export interface BenchmarkFlag {
  id: string;
  environment: string;
  opened_at: string;
  decision_key: string;
  ticket_display_id?: string;
  accepted_until?: string;
  accepted_by?: string;
  // Whether the acceptance counts now.
  accepted: boolean;
}

export interface BenchmarkPoint {
  measured_at: string;
  value: number;
  compared: boolean;
}

export interface Benchmark {
  id: string;
  display_id: string;
  key: string;
  name: string;
  area: string;
  unit: string;
  better: "lower" | "higher";
  kind: "timed" | "exact" | "observed";
  limit_percent: number;
  target: number | null;
  target_reason?: string;
  target_approved: boolean;
  target_approved_by?: string;
  how: string;
  method: number;
  active: boolean;
  // The fields from here on are about this environment.
  environment: string;
  environments: string[];
  state: BenchmarkState;
  over_target: boolean;
  change_percent: number | null;
  // In every environment, and of a benchmark that is switched off too.
  worse_in: string[];
  over_target_in: string[];
  compared_runs: number;
  baseline?: BenchmarkBaseline;
  latest?: BenchmarkResult;
  // What the state comes from, when latest had too few samples.
  judged?: BenchmarkResult;
  flags: BenchmarkFlag[];
  trend?: BenchmarkPoint[];
  earlier_methods?: {
    method: number;
    baseline?: BenchmarkBaseline;
    last?: BenchmarkResult;
    change_percent: number | null;
  }[];
}

export interface BenchmarkChange {
  field: string;
  environment?: string;
  old_value: number | boolean | string | null;
  new_value: number | boolean | string | null;
  reason: string;
  approved_by?: string;
  entered_by: string;
  created_at: string;
}

export interface BenchmarkHistory {
  results: BenchmarkResult[];
  baselines: BenchmarkBaseline[];
  changes: BenchmarkChange[];
}

export interface BenchmarkSummary {
  total: number;
  active: number;
  not_needed: boolean;
  environment: string;
  newest_run_at?: string;
  results_due: boolean;
  due_reason?: "none" | "week" | "deployment";
  flagged: number;
  proposed: number;
  // What needs the owner, the one rule for it: flags first, then proposals.
  waiting: BenchmarkWaiting[];
}

export interface BenchmarkWaiting {
  kind: "flagged" | "proposed" | "asked";
  decision_key: string;
  benchmark_display_id: string;
  environment?: string;
  proposal?: Decision["benchmark_proposal"];
  since: string;
}

export interface GateBenchmarks {
  environment: string;
  version?: string;
  missing: { display_id: string; name: string; error?: string }[];
  flagged: {
    display_id: string;
    name: string;
    environment: string;
    worse: boolean;
    over_target: boolean;
    decision_key?: string;
    ticket_display_id?: string;
  }[];
}

export interface Deploy {
  id: string;
  project_id: string;
  wave_id: string;
  wave_display_id: string;
  lane_id: string;
  environment?: string;
  version?: string;
  commit_sha?: string;
  status: DeployStatus;
  browser_passed: number;
  browser_failed: number;
  notes?: string;
  started_by?: string;
  started_at: string;
  finished_at?: string;
  // Only while the deploy is running: seconds since started_at when read.
  running_seconds?: number;
  created_at: string;
  updated_at: string;
}

// GET /lanes/{id}: the lane with its waves in order, its gates and its
// deploys, newest first.
export interface LaneDetail extends Lane {
  waves: WaveDetail[] | null;
  gates: Gate[] | null;
  requires_gate?: GateSummary;
  deploys: Deploy[] | null;
}

export interface LaneLogEntry {
  id: string;
  lane_id: string;
  wave_id?: string;
  at: string;
  kind: LaneLogEntryKind;
  message: string;
  reason?: string;
  decision_id?: string;
  metadata?: Record<string, unknown> | null;
}

export interface AgentRun {
  id: string;
  project_id: string;
  lane_id?: string;
  wave_id?: string;
  ticket_id?: string;
  role: RunRole;
  model?: string;
  label?: string;
  parent_run_id?: string;
  worktree?: string;
  branch?: string;
  status: RunStatus;
  outcome?: string;
  resumed_from?: string;
  started_at: string;
  ended_at?: string;
  tokens_in: number;
  tokens_out: number;
  dollars: number;
  estimated: boolean;
  lane_display_id?: string;
  wave_display_id?: string;
  ticket_display_id?: string;
  duration_seconds: number;
  // Whether a running run has gone on longer than its role's threshold. A
  // server that does not compute it leaves it out.
  overdue?: boolean;
  overdue_after_seconds?: number;
  created_at: string;
  updated_at: string;
}

// The query of GET /lanes, without the paging. status takes several,
// comma-separated.
export interface LaneListParams {
  status?: string;
}

// The query of GET /tickets/{id}/log. Entries come newest first.
export interface TicketLogParams {
  kind?: string;
  page?: string;
  per_page?: string;
}

// The query of GET /lanes/{id}/log. Entries come newest first.
export interface LaneLogParams {
  kind?: string;
  page?: string;
  per_page?: string;
}

// The query of GET /runs, without the paging. lane, wave and ticket take a
// display id or a UUID.
export interface RunListParams {
  status?: RunStatus;
  lane?: string;
  wave?: string;
  ticket?: string;
}

// Telemetry: what GET /lanes/{id}/telemetry answers for one lane over its
// life and GET /telemetry?days= for the project. Both send every group; one
// with nothing to count has zeros, empty lists and null quantiles.
export interface Telemetry {
  scope: "lane" | "project";
  lane?: { id: string; display_id: string; name: string; status: LaneStatus };
  window: TelemetryWindow;
  progress: TelemetryProgress;
  plan: TelemetryPlan;
  stages: StageDuration[];
  rework: TelemetryRework;
  cost: TelemetryCost;
  concurrency: TelemetryConcurrency;
  health: TelemetryHealth;
}

export interface TelemetryWindow {
  from: string;
  to: string;
  // Only for the project.
  days?: number;
  // The width of one step of the two series.
  bucket_seconds: number;
}

export interface BurnUpPoint {
  at: string;
  scope: number;
  merged: number;
  done: number;
}

export interface TelemetryProgress {
  tickets: number;
  done: number;
  cancelled: number;
  merged: number;
  // done over the tickets that are not cancelled, 0 to 100.
  percent_done: number;
  by_status: { status: TicketStatus; count: number }[];
  burn_up: BurnUpPoint[];
}

export interface TelemetryPlan {
  planned: number;
  added: number;
  removed: number;
  plan_changes: number;
  plan_changes_mid_lane: number;
  // Display ids of the tickets added after the start, the first 50.
  added_tickets: string[];
}

export type TelemetryStage =
  | "build"
  | "pr_to_ci_pass"
  | "review"
  | "merge_queue"
  | "merged_to_deployed"
  | "lead_time";

export interface StageDuration {
  stage: TelemetryStage;
  // The tickets that gave the stage a sample.
  count: number;
  p50_seconds: number | null;
  p90_seconds: number | null;
}

export interface TelemetryRework {
  fix_rounds: { total: number; tickets: number; max_per_ticket: number };
  ci: { runs: number; passed: number; failed: number; fail_rate: number | null };
  queue_drops: { total: number; by_reason: { reason: string; count: number }[] };
  flaky_tests: { total: number; distinct_tests: number; tests: { test: string; count: number }[] };
  reviews: {
    total: number;
    approved: number;
    changes_requested: number;
    rejected: number;
    fix_now: number;
    follow_up: number;
    dropped: number;
  };
}

export interface TelemetryCost {
  total: CostBreakdown;
  by_lane: CostBreakdown[];
  by_wave: CostBreakdown[];
  by_role: CostBreakdown[];
  by_model: CostBreakdown[];
  per_done_ticket: { done_tickets: number; dollars: number | null; tokens: number | null };
}

export interface TelemetryConcurrency {
  // The cap as it is now; its history is not kept.
  cap: number;
  running: number;
  peak: number;
  cap_exceeded: number;
  // The most runs running at once during the bucket that starts at `at`.
  series: { at: string; running: number }[];
}

export interface LaneHealth {
  lane_id: string;
  display_id: string;
  name: string;
  status: LaneStatus;
  agent_cap: number;
  stale: boolean;
  last_heartbeat_at: string | null;
  heartbeat_age_seconds: number | null;
  running_runs: number;
  overdue_runs: number;
  tickets: number;
  done: number;
  cancelled: number;
}

export interface OverdueRun {
  id: string;
  role: string;
  model?: string;
  label?: string;
  lane_display_id?: string;
  ticket_display_id?: string;
  started_at: string;
  running_seconds: number;
  overdue_after_seconds: number;
}

export interface TelemetryHealth {
  stale_lanes: number;
  running_runs: number;
  overdue_runs: number;
  gates_awaiting_owner: number;
  open_decisions: number;
  lanes: LaneHealth[];
  overdue: OverdueRun[];
}

// Signing in

export type SiteRole = "admin" | "user";

/** The sign-in mode of the server, and who is signed in. */
export interface Me {
  sign_in: "off" | "optional" | "required";
  user?: { id: string; email: string; display_name: string; site_role: SiteRole };
}
