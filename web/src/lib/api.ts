import type {
  AgentCost,
  ApiKey,
  ApiKeyCreateRequest,
  ApiKeyWithSecret,
  CostReportRequest,
  CriterionReportRequest,
  Decision,
  DecisionAnswerRequest,
  DecisionCreateRequest,
  DecisionDetail,
  DecisionListParams,
  LogAppendRequest,
  NotesRequest,
  Project,
  ProjectCreateRequest,
  ProjectCreateResponse,
  ProjectUpdateRequest,
  Spec,
  SpecCreateRequest,
  SpecListParams,
  SpecStatus,
  SpecTransitionRequest,
  SpecUpdateRequest,
  SubProject,
  SubProjectCreateRequest,
  SubProjectUpdateRequest,
  Suggestion,
  SuggestionCreateRequest,
  Telemetry,
  SuggestionStatusRequest,
  Ticket,
  TicketCreateRequest,
  TicketDependencyRequest,
  TicketFilterParams,
  TicketListParams,
  TicketStatus,
  TicketSummary,
  TicketTransitionRequest,
  TicketUpdateRequest,
  ExecutionLogEntry,
  AgentRun,
  Lane,
  LaneDetail,
  LaneListParams,
  LaneLogEntry,
  LaneLogParams,
  RunListParams,
  AnalyticsSummary,
  ActivityFeed,
} from "./types";

const BASE_URL = "/api/v1";

// The largest page a list endpoint returns; a larger per_page is refused.
export const MAX_PER_PAGE = 200;

// API envelope types
interface ApiResponse<T> {
  data: T;
  error?: { code: string; message: string };
  meta?: { request_id: string; timestamp: string };
}

interface PaginatedData<T> {
  items: T[];
  pagination: { total: number; page: number; per_page: number; pages: number };
}

class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

async function rawRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(options.headers as Record<string, string>),
  };

  const res = await fetch(`${BASE_URL}${path}`, { ...options, headers });

  if (!res.ok) {
    const body = await res.text();
    let code = "UNKNOWN";
    let message = body;
    try {
      const json = JSON.parse(body);
      if (json.error) {
        code = json.error.code ?? "UNKNOWN";
        message = json.error.message ?? body;
      }
    } catch {
      // use raw body
    }
    throw new ApiError(res.status, code, message);
  }

  if (res.status === 204) return undefined as T;
  return res.json();
}

// Unwrap { data: T } envelope
async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const resp = await rawRequest<ApiResponse<T>>(path, options);
  return resp.data;
}

// Unwrap { data: { items: T[] } } for list endpoints
async function requestList<T>(path: string, options: RequestInit = {}): Promise<T[]> {
  const resp = await rawRequest<ApiResponse<PaginatedData<T>>>(path, options);
  return resp.data.items;
}

// Unwrap list endpoints keeping pagination metadata
async function requestPaginated<T>(path: string, options: RequestInit = {}): Promise<PaginatedData<T>> {
  const resp = await rawRequest<ApiResponse<PaginatedData<T>>>(path, options);
  return resp.data;
}

// A query string from the parameters that are set. Every params type is a
// set of optional strings, so a parameter the server does not take cannot be
// passed here without a type error at the caller.
function queryString(params?: object): string {
  const set = Object.entries(params ?? {}).filter(
    (entry): entry is [string, string] => typeof entry[1] === "string",
  );
  return set.length > 0 ? "?" + new URLSearchParams(set).toString() : "";
}

// A request body. The type parameter is the endpoint's request type, so the
// body is checked against what the server accepts where it is built.
function json<B>(body: B): string {
  return JSON.stringify(body);
}

// Every item of a list endpoint. A list answers with one page, 50 items
// unless per_page says otherwise and never more than MAX_PER_PAGE, so a whole
// list is read a page at a time.
async function requestAll<T>(path: string, params?: object): Promise<T[]> {
  const all: T[] = [];
  for (let page = 1; ; page++) {
    const qs = queryString({ ...params, per_page: String(MAX_PER_PAGE), page: String(page) });
    const data = await requestPaginated<T>(`${path}${qs}`);
    all.push(...data.items);
    if (data.items.length === 0 || page >= (data.pagination?.pages ?? 1)) return all;
  }
}

// Projects
export const projects = {
  list: () => requestAll<Project>("/projects"),
  get: (slug: string) => request<Project>(`/projects/${slug}`),
  create: (data: ProjectCreateRequest) =>
    request<ProjectCreateResponse>("/projects", {
      method: "POST",
      body: json<ProjectCreateRequest>(data),
    }),
  update: (slug: string, data: ProjectUpdateRequest) =>
    request<Project>(`/projects/${slug}`, {
      method: "PATCH",
      body: json<ProjectUpdateRequest>(data),
    }),
  delete: (slug: string) =>
    request<void>(`/projects/${slug}`, { method: "DELETE" }),
  listKeys: (slug: string) => request<ApiKey[]>(`/projects/${slug}/keys`),
  createKey: (slug: string, data: ApiKeyCreateRequest) =>
    request<ApiKeyWithSecret>(`/projects/${slug}/keys`, {
      method: "POST",
      body: json<ApiKeyCreateRequest>(data),
    }),
  rotateKey: (slug: string, keyId: string) =>
    request<ApiKeyWithSecret>(`/projects/${slug}/keys/${keyId}/rotate`, {
      method: "POST",
    }),
  deleteKey: (slug: string, keyId: string) =>
    request<void>(`/projects/${slug}/keys/${keyId}`, { method: "DELETE" }),
};

// Sub-projects
export const subProjects = {
  list: (slug: string) =>
    requestAll<SubProject>(`/projects/${slug}/sub-projects`),
  get: (slug: string, subSlug: string) =>
    request<SubProject>(`/projects/${slug}/sub-projects/${subSlug}`),
  create: (slug: string, data: SubProjectCreateRequest) =>
    request<SubProject>(`/projects/${slug}/sub-projects`, {
      method: "POST",
      body: json<SubProjectCreateRequest>(data),
    }),
  update: (slug: string, subSlug: string, data: SubProjectUpdateRequest) =>
    request<SubProject>(`/projects/${slug}/sub-projects/${subSlug}`, {
      method: "PATCH",
      body: json<SubProjectUpdateRequest>(data),
    }),
  delete: (slug: string, subSlug: string) =>
    request<void>(`/projects/${slug}/sub-projects/${subSlug}`, {
      method: "DELETE",
    }),
};

// Specs
export const specs = {
  // Every spec the filter selects, however many pages that takes.
  listAll: (slug: string, params?: SpecListParams) =>
    requestAll<Spec>(`/projects/${slug}/specs`, params),
  get: (slug: string, specId: string) =>
    request<Spec>(`/projects/${slug}/specs/${specId}`),
  create: (slug: string, data: SpecCreateRequest) =>
    request<Spec>(`/projects/${slug}/specs`, {
      method: "POST",
      body: json<SpecCreateRequest>(data),
    }),
  update: (slug: string, specId: string, data: SpecUpdateRequest) =>
    request<Spec>(`/projects/${slug}/specs/${specId}`, {
      method: "PATCH",
      body: json<SpecUpdateRequest>(data),
    }),
  delete: (slug: string, specId: string) =>
    request<void>(`/projects/${slug}/specs/${specId}`, { method: "DELETE" }),
  // The server refuses a transition to "approved" without approvedBy.
  transition: (slug: string, specId: string, status: SpecStatus, approvedBy?: string) =>
    request<Spec>(`/projects/${slug}/specs/${specId}/transition`, {
      method: "POST",
      body: json<SpecTransitionRequest>(approvedBy ? { status, approved_by: approvedBy } : { status }),
    }),
  listTickets: (slug: string, specId: string) =>
    request<Ticket[]>(`/projects/${slug}/specs/${specId}/tickets`),
};

// Tickets
export const tickets = {
  // One page of the tickets the filters select: 50 unless per_page says
  // otherwise.
  list: (slug: string, params?: TicketListParams) =>
    requestList<Ticket>(`/projects/${slug}/tickets${queryString(params)}`),
  listPaginated: (slug: string, params?: TicketListParams) =>
    requestPaginated<Ticket>(`/projects/${slug}/tickets${queryString(params)}`),
  // Every ticket the filters select, however many pages that takes.
  listAll: (slug: string, params?: TicketFilterParams) =>
    requestAll<Ticket>(`/projects/${slug}/tickets`, params),
  // How many tickets the filters select, by status and by label, without
  // reading the tickets.
  // How many tickets the filters select, as one number.
  count: (slug: string, params?: TicketFilterParams) =>
    request<{ count: number }>(`/projects/${slug}/tickets/count${queryString(params)}`).then(
      (answer) => answer.count,
    ),
  summary: (slug: string, params?: TicketFilterParams) =>
    request<TicketSummary>(`/projects/${slug}/tickets/summary${queryString(params)}`),
  get: (slug: string, ticketId: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}`),
  create: (slug: string, data: TicketCreateRequest) =>
    request<Ticket>(`/projects/${slug}/tickets`, {
      method: "POST",
      body: json<TicketCreateRequest>(data),
    }),
  update: (slug: string, ticketId: string, data: TicketUpdateRequest) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}`, {
      method: "PATCH",
      body: json<TicketUpdateRequest>(data),
    }),
  delete: (slug: string, ticketId: string) =>
    request<void>(`/projects/${slug}/tickets/${ticketId}`, {
      method: "DELETE",
    }),
  // reason is required by the server when the new status is cancelled.
  transition: (slug: string, ticketId: string, status: TicketStatus, reason?: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/transition`, {
      method: "POST",
      body: json<TicketTransitionRequest>(reason ? { status, reason } : { status }),
    }),
  // other is a display id or a UUID; the server answers with the ticket.
  addDependency: (slug: string, ticketId: string, direction: "blocked_by" | "blocks", other: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/dependencies`, {
      method: "POST",
      body: json<TicketDependencyRequest>(
        direction === "blocks" ? { blocks: [other] } : { blocked_by: [other] },
      ),
    }),
  removeDependency: (slug: string, ticketId: string, direction: "blocked_by" | "blocks", other: string) =>
    request<Ticket>(
      `/projects/${slug}/tickets/${ticketId}/dependencies?${direction}=${encodeURIComponent(other)}`,
      { method: "DELETE" },
    ),
  next: (slug: string) =>
    request<Ticket>(`/projects/${slug}/tickets/next`),
  reportCost: (slug: string, ticketId: string, cost: CostReportRequest) =>
    request<{ status: string; cost: AgentCost }>(`/projects/${slug}/tickets/${ticketId}/cost`, {
      method: "POST",
      body: json<CostReportRequest>(cost),
    }),
  postNotes: (slug: string, ticketId: string, notes: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/notes`, {
      method: "POST",
      body: json<NotesRequest>({ notes }),
    }),
  reportCriterion: (slug: string, ticketId: string, criterionId: string, passed: boolean, notes?: string) =>
    request<Ticket>(
      `/projects/${slug}/tickets/${ticketId}/criteria/${criterionId}`,
      {
        method: "POST",
        body: json<CriterionReportRequest>({ passed, notes }),
      },
    ),
  getLog: (slug: string, ticketId: string) =>
    requestList<ExecutionLogEntry>(`/projects/${slug}/tickets/${ticketId}/log`),
  appendLog: (slug: string, ticketId: string, entry: LogAppendRequest) =>
    request<ExecutionLogEntry>(`/projects/${slug}/tickets/${ticketId}/log`, {
      method: "POST",
      body: json<LogAppendRequest>(entry),
    }),
};

// Decisions: questions for the owner and their answers.
export const decisions = {
  // Every decision the filter selects, newest first, however many pages that
  // takes.
  listAll: (slug: string, params?: DecisionListParams) =>
    requestAll<Decision>(`/projects/${slug}/decisions`, params),
  // One decision, by UUID or key, with the records it replaced.
  get: (slug: string, decisionId: string) =>
    request<DecisionDetail>(`/projects/${slug}/decisions/${encodeURIComponent(decisionId)}`),
  create: (slug: string, data: DecisionCreateRequest) =>
    request<Decision>(`/projects/${slug}/decisions`, {
      method: "POST",
      body: json<DecisionCreateRequest>(data),
    }),
  // The server refuses a second answer unless data.supersede is true.
  answer: (slug: string, decisionId: string, data: DecisionAnswerRequest) =>
    request<Decision>(`/projects/${slug}/decisions/${encodeURIComponent(decisionId)}/answer`, {
      method: "POST",
      body: json<DecisionAnswerRequest>(data),
    }),
};

// Lanes: read only. A lane is named by its display id (HDN-L2) or its UUID.
export const lanes = {
  // Every lane the filter selects, in the order they were created.
  listAll: (slug: string, params?: LaneListParams) =>
    requestAll<Lane>(`/projects/${slug}/lanes`, params),
  // The lane with its waves and their tickets, its gates and its deploys.
  get: (slug: string, laneId: string) =>
    request<LaneDetail>(`/projects/${slug}/lanes/${encodeURIComponent(laneId)}`),
  // One page of the lane log, newest first.
  log: (slug: string, laneId: string, params?: LaneLogParams) =>
    requestPaginated<LaneLogEntry>(
      `/projects/${slug}/lanes/${encodeURIComponent(laneId)}/log${queryString(params)}`,
    ),
};

// Telemetry: figures worked out when they are read.
export const telemetry = {
  // One lane over its whole life.
  lane: (slug: string, laneId: string) =>
    request<Telemetry>(`/projects/${slug}/lanes/${encodeURIComponent(laneId)}/telemetry`),
  // The project over the last `days` days.
  project: (slug: string, days: number) =>
    request<Telemetry>(`/projects/${slug}/telemetry${queryString({ days: String(days) })}`),
};

// Agent runs: read only.
export const runs = {
  // Every run the filter selects, the latest started first.
  listAll: (slug: string, params?: RunListParams) =>
    requestAll<AgentRun>(`/projects/${slug}/runs`, params),
};

// Analytics
export const analytics = {
  summary: (slug: string, days?: number) => {
    const qs = days ? `?days=${days}` : "";
    return request<AnalyticsSummary>(`/projects/${slug}/analytics${qs}`);
  },
  exportUrl: (slug: string) => `${BASE_URL}/projects/${slug}/analytics/export`,
};

// Cross-project agent activity
export const activity = {
  // projects: when provided, restricts the feed to those project slugs. An
  // empty array is sent as `projects=` (present but empty) — the server reads
  // that as "no projects", i.e. an empty feed.
  feed: (limit?: number, projects?: string[]) => {
    const params = new URLSearchParams();
    if (limit) params.set("limit", String(limit));
    if (projects !== undefined) params.set("projects", projects.join(","));
    const qs = params.toString();
    return request<ActivityFeed>(`/activity${qs ? `?${qs}` : ""}`);
  },
};

// Onboarding
export const onboarding = {
  get: () => rawRequest<{ data: { content: string; format: string } }>("/onboarding?format=json"),
};

// Suggestions
export const suggestions = {
  // One page of suggestions, 50 unless per_page says otherwise.
  list: (params?: { status?: Suggestion["status"]; page?: string; per_page?: string }) =>
    requestPaginated<Suggestion>(`/suggestions${queryString(params)}`),
  create: (data: SuggestionCreateRequest) =>
    request<Suggestion>("/suggestions", {
      method: "POST",
      body: json<SuggestionCreateRequest>(data),
    }),
  updateStatus: (id: string, status: Suggestion["status"]) =>
    request<{ status: string }>(`/suggestions?id=${id}`, {
      method: "PATCH",
      body: json<SuggestionStatusRequest>({ status }),
    }),
};

export { ApiError };
export type { PaginatedData };
