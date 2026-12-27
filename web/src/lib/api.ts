import type {
  AgentCost,
  ApiKey,
  ApiKeyCreateRequest,
  ApiKeyWithSecret,
  Project,
  ProjectCreateRequest,
  ProjectCreateResponse,
  Spec,
  SubProject,
  Suggestion,
  Ticket,
  TicketUpdate,
  ExecutionLogEntry,
  LogKind,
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

// Projects
export const projects = {
  list: () => requestList<Project>("/projects"),
  get: (slug: string) => request<Project>(`/projects/${slug}`),
  create: (data: ProjectCreateRequest) =>
    request<ProjectCreateResponse>("/projects", {
      method: "POST",
      body: JSON.stringify(data),
    }),
  update: (slug: string, data: Partial<Project>) =>
    request<Project>(`/projects/${slug}`, {
      method: "PATCH",
      body: JSON.stringify(data),
    }),
  delete: (slug: string) =>
    request<void>(`/projects/${slug}`, { method: "DELETE" }),
  listKeys: (slug: string) => request<ApiKey[]>(`/projects/${slug}/keys`),
  createKey: (slug: string, data: ApiKeyCreateRequest) =>
    request<ApiKeyWithSecret>(`/projects/${slug}/keys`, {
      method: "POST",
      body: JSON.stringify(data),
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
    requestList<SubProject>(`/projects/${slug}/sub-projects`),
  get: (slug: string, subSlug: string) =>
    request<SubProject>(`/projects/${slug}/sub-projects/${subSlug}`),
  create: (slug: string, data: Partial<SubProject>) =>
    request<SubProject>(`/projects/${slug}/sub-projects`, {
      method: "POST",
      body: JSON.stringify(data),
    }),
  update: (slug: string, subSlug: string, data: Partial<SubProject>) =>
    request<SubProject>(`/projects/${slug}/sub-projects/${subSlug}`, {
      method: "PATCH",
      body: JSON.stringify(data),
    }),
  delete: (slug: string, subSlug: string) =>
    request<void>(`/projects/${slug}/sub-projects/${subSlug}`, {
      method: "DELETE",
    }),
};

// Specs
export const specs = {
  list: (slug: string, params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return requestList<Spec>(`/projects/${slug}/specs${qs}`);
  },
  get: (slug: string, specId: string) =>
    request<Spec>(`/projects/${slug}/specs/${specId}`),
  create: (slug: string, data: Partial<Spec>) =>
    request<Spec>(`/projects/${slug}/specs`, {
      method: "POST",
      body: JSON.stringify(data),
    }),
  update: (slug: string, specId: string, data: Partial<Spec>) =>
    request<Spec>(`/projects/${slug}/specs/${specId}`, {
      method: "PATCH",
      body: JSON.stringify(data),
    }),
  delete: (slug: string, specId: string) =>
    request<void>(`/projects/${slug}/specs/${specId}`, { method: "DELETE" }),
  // The server refuses a transition to "approved" without approvedBy.
  transition: (slug: string, specId: string, status: string, approvedBy?: string) =>
    request<Spec>(`/projects/${slug}/specs/${specId}/transition`, {
      method: "POST",
      body: JSON.stringify(approvedBy ? { status, approved_by: approvedBy } : { status }),
    }),
  listTickets: (slug: string, specId: string) =>
    request<Ticket[]>(`/projects/${slug}/specs/${specId}/tickets`),
};

// Tickets
export const tickets = {
  list: (slug: string, params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return requestList<Ticket>(`/projects/${slug}/tickets${qs}`);
  },
  listPaginated: (slug: string, params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return requestPaginated<Ticket>(`/projects/${slug}/tickets${qs}`);
  },
  // Every ticket the filters select. The server refuses a per_page above
  // MAX_PER_PAGE, so a whole list is read a page at a time.
  listAll: async (slug: string, params?: Record<string, string>) => {
    const all: Ticket[] = [];
    for (let page = 1; ; page++) {
      const data = await tickets.listPaginated(slug, {
        ...params,
        per_page: String(MAX_PER_PAGE),
        page: String(page),
      });
      all.push(...data.items);
      if (data.items.length === 0 || page >= (data.pagination?.pages ?? 1)) return all;
    }
  },
  get: (slug: string, ticketId: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}`),
  create: (slug: string, data: Partial<Ticket>) =>
    request<Ticket>(`/projects/${slug}/tickets`, {
      method: "POST",
      body: JSON.stringify(data),
    }),
  update: (slug: string, ticketId: string, data: TicketUpdate) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}`, {
      method: "PATCH",
      body: JSON.stringify(data),
    }),
  delete: (slug: string, ticketId: string) =>
    request<void>(`/projects/${slug}/tickets/${ticketId}`, {
      method: "DELETE",
    }),
  // reason is required by the server when the new status is cancelled.
  transition: (slug: string, ticketId: string, status: string, reason?: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/transition`, {
      method: "POST",
      body: JSON.stringify(reason ? { status, reason } : { status }),
    }),
  // other is a display id or a UUID; the server answers with the ticket.
  addDependency: (slug: string, ticketId: string, direction: "blocked_by" | "blocks", other: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/dependencies`, {
      method: "POST",
      body: JSON.stringify({ [direction]: [other] }),
    }),
  removeDependency: (slug: string, ticketId: string, direction: "blocked_by" | "blocks", other: string) =>
    request<Ticket>(
      `/projects/${slug}/tickets/${ticketId}/dependencies?${direction}=${encodeURIComponent(other)}`,
      { method: "DELETE" },
    ),
  next: (slug: string) =>
    request<Ticket>(`/projects/${slug}/tickets/next`),
  reportCost: (slug: string, ticketId: string, cost: { tokens_in: number; tokens_out: number; dollars: number; model?: string; estimated?: boolean }) =>
    request<{ status: string; cost: AgentCost }>(`/projects/${slug}/tickets/${ticketId}/cost`, {
      method: "POST",
      body: JSON.stringify(cost),
    }),
  postNotes: (slug: string, ticketId: string, notes: string) =>
    request<Ticket>(`/projects/${slug}/tickets/${ticketId}/notes`, {
      method: "POST",
      body: JSON.stringify({ notes }),
    }),
  reportCriterion: (slug: string, ticketId: string, criterionId: string, passed: boolean, notes?: string) =>
    request<Ticket>(
      `/projects/${slug}/tickets/${ticketId}/criteria/${criterionId}`,
      {
        method: "POST",
        body: JSON.stringify({ passed, notes }),
      },
    ),
  getLog: (slug: string, ticketId: string) =>
    requestList<ExecutionLogEntry>(`/projects/${slug}/tickets/${ticketId}/log`),
  appendLog: (slug: string, ticketId: string, entry: { event_type: string; kind?: LogKind; message: string; metadata?: Record<string, unknown> }) =>
    request<ExecutionLogEntry>(`/projects/${slug}/tickets/${ticketId}/log`, {
      method: "POST",
      body: JSON.stringify(entry),
    }),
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
  list: (params?: Record<string, string>) => {
    const qs = params ? "?" + new URLSearchParams(params).toString() : "";
    return requestPaginated<Suggestion>(`/suggestions${qs}`);
  },
  create: (data: { project_slug: string; body: string; author?: string }) =>
    request<Suggestion>("/suggestions", {
      method: "POST",
      body: JSON.stringify(data),
    }),
  updateStatus: (id: string, status: string) =>
    request<{ status: string }>(`/suggestions?id=${id}`, {
      method: "PATCH",
      body: JSON.stringify({ status }),
    }),
};

export { ApiError };
export type { PaginatedData };
