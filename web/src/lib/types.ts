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
}

export interface ProjectSettings {
  labels?: string[];
  default_branch?: string;
  agent_defaults?: AgentDefaults;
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
  category?: string;
}

export interface Spec {
  id: string;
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

// tokens_in, tokens_out and dollars are the totals; measured and estimated
// add up to them.
export interface AgentCost {
  tokens_in: number;
  tokens_out: number;
  dollars: number;
  model?: string;
  measured?: CostPart;
  estimated?: CostPart;
}

// How much of a dollar total was measured and how much estimated.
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

// What PATCH /tickets/{id} takes: the fields to change. A spec_id moves the
// ticket to that spec, and null takes it out of its spec.
export type TicketUpdate = Omit<Partial<Ticket>, "spec_id"> & { spec_id?: string | null };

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

export interface ActivityFeed {
  events: ActivityEvent[];
  tickets: ActivityTicket[];
  agents: ActiveAgent[];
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
}

export interface DailyCostPoint {
  date: string;
  dollars: number;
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
}

export interface AgentStats {
  agent: string;
  total: number;
  done: number;
  success_rate: number;
  total_cost: number;
  total_cost_split?: CostSplit;
  avg_cost: number;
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

export interface ProjectCreateRequest {
  name: string;
  slug: string;
  code: string;
  description?: string;
  repository?: string;
  default_branch?: string;
}

export interface ProjectCreateResponse {
  project: Project;
  api_key: string;
}

export type ApiKeyRole = "agent" | "owner";

export interface ApiKey {
  id: string;
  project_id: string;
  name: string;
  key_prefix: string;
  role: ApiKeyRole;
  // A label naming the agent the key was issued to.
  agent_id?: string;
  // After this moment the key is refused.
  expires_at?: string;
  last_used_at?: string;
  created_at: string;
}

// Returned only on create/rotate — includes the plaintext secret once.
export interface ApiKeyWithSecret extends ApiKey {
  api_key: string;
}

export interface ApiKeyCreateRequest {
  name: string;
  agent_id?: string;
  expires_at?: string;
}
