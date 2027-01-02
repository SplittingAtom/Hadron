import type {
  BulkLabelRequest,
  BulkResponse,
  AgentCost,
  ApiKey,
  ApiKeyCreateRequest,
  ApiKeyUpdateRequest,
  ApiKeyWithSecret,
  AuditEntry,
  AuditFilter,
  CostReportRequest,
  CriterionReportRequest,
  Benchmark,
  BenchmarkHistory,
  BenchmarkRun,
  BenchmarkSummary,
  Decision,
  DecisionAnswerRequest,
  DecisionCreateRequest,
  DecisionDetail,
  DecisionListParams,
  LogAppendRequest,
  Note,
  NoteActionRequest,
  NoteCounts,
  NoteFilter,
  NoteRemovalReason,
  NoteUpdateRequest,
  NoteVersion,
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
  TicketLogParams,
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
  AcceptanceItem,
  AcceptanceMarkRequest,
  Gate,
  GateDecideRequest,
  LaneCapRequest,
  Me,
  Member,
  MemberAddRequest,
  MemberCandidate,
  ProjectRole,
  ProvisioningKey,
  ProvisioningKeyCreateRequest,
  ProvisioningKeyWithSecret,
  TicketReopenRequest,
  UnsignedCallersReport,
} from "./types";
import {
  KEY_PREFIX,
  LISTED_PREFIX_LENGTH,
  forgetOwnerKey,
  holdOwnerKey,
  ownerKeySecret,
  withoutSecret,
  type HeldOwnerKey,
} from "./owner-key";

import { SESSION_HEADERS, SessionEndedError, session } from "./session";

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

// fetch, which says "Failed to fetch" when no answer came at all.
async function reach(url: string, options?: RequestInit): Promise<Response> {
  try {
    return await fetch(url, options);
  } catch {
    throw new Error("The server cannot be reached. Check your connection and try again.");
  }
}

// An answer that is not Hadron's, such as the error page of a proxy before it.
function notOurs(status: number): ApiError {
  return new ApiError(status, "UNKNOWN", `The server did not answer properly (${status}).`);
}

// Sends a request and returns an answer that is a success. Anything else is thrown.
async function send(path: string, options: RequestInit = {}): Promise<Response> {
  const isRead = (options.method ?? "GET") === "GET";
  if (session.hasEnded()) {
    if (!isRead) throw new SessionEndedError();
    await session.restored();
  }
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...SESSION_HEADERS,
    ...(options.headers as Record<string, string>),
  };

  const res = await reach(`${BASE_URL}${path}`, { ...options, headers });

  if (!res.ok) {
    const answer = (await res.json().catch(() => undefined)) as Partial<ApiResponse<unknown>> | undefined;
    const error = answer?.error;
    if (!error?.message) throw notOurs(res.status);
    if (error.code === "SESSION_ENDED") {
      session.markEnded();
      if (!isRead) throw new SessionEndedError();
      return send(path, options);
    }
    throw new ApiError(res.status, error.code ?? "UNKNOWN", error.message);
  }
  return res;
}

async function rawRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const res = await send(path, options);
  if (res.status === 204) return undefined as T;
  return res.json().catch(() => {
    throw notOurs(res.status);
  });
}

// Unwrap { data: T } envelope
async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  // A 204 has no body: there is no envelope to unwrap.
  const resp = await rawRequest<ApiResponse<T> | undefined>(path, options);
  return resp?.data as T;
}

// Who is signed in to the web UI. These two go past rawRequest, which waits
// for the very thing they find out.
export const account = {
  me: async (): Promise<Me> => {
    const res = await reach(`${BASE_URL}/me`, { headers: SESSION_HEADERS });
    if (!res.ok) throw new ApiError(res.status, "UNKNOWN", "The server did not say who is signed in.");
    return session.learn(((await res.json()) as ApiResponse<Me>).data);
  },
  signOut: async (): Promise<void> => {
    const res = await reach("/auth/sign-out", { method: "POST", headers: SESSION_HEADERS });
    if (!res.ok) throw new ApiError(res.status, "UNKNOWN", "Signing out failed.");
  },
};

// The owner's actions.
//
// A handful of requests take an owner API key: deciding a gate, reopening a
// closed ticket, changing an agent cap, marking a user acceptance item. For somebody signed in their role
// decides instead, and no key is asked for or sent. ownerRequest is the only function
// that sends the key the browser holds (lib/owner-key.ts), and only the API
// functions for those actions call it, so the key travels with an owner-only
// request and with no other. Every path here is below BASE_URL, which is
// relative: the key goes to the server the page came from and nowhere else.

/** An owner-only action was asked for while no owner key is held. Nothing was sent. */
class OwnerKeyNeededError extends Error {
  constructor() {
    super("This action takes the project's owner key. Enter the key first.");
    this.name = "OwnerKeyNeededError";
  }
}

/** The key that was entered is not an owner key of the project. It was not kept. */
class OwnerKeyRefusedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "OwnerKeyRefusedError";
  }
}

async function ownerRequest<T>(slug: string, path: string, options: RequestInit): Promise<T> {
  if (session.isSomebodys()) return request<T>(`/projects/${slug}${path}`, options);
  const secret = ownerKeySecret(slug);
  if (!secret) throw new OwnerKeyNeededError();
  try {
    return await request<T>(`/projects/${slug}${path}`, { ...options, headers: { "X-API-Key": secret } });
  } catch (err) {
    if (!(err instanceof ApiError)) throw err;
    const said = withoutSecret(err.message, secret);
    // A key the server no longer takes is not worth holding.
    if (err.status === 401 || err.code === "OWNER_KEY_REQUIRED") {
      forgetOwnerKey(slug);
      throw new ApiError(
        err.status,
        err.code,
        `The server no longer accepts the owner key (${said}). The key was forgotten: enter an owner key and try again.`,
      );
    }
    throw new ApiError(err.status, err.code, said);
  }
}

// What a key looks like: the prefix, then letters, digits, hyphens and
// underscores. Text of any other shape is not sent to the server.
const keyShape = new RegExp(`^${KEY_PREFIX}[A-Za-z0-9_-]+$`);

export const ownerKey = {
  // Checks a key the owner entered and holds it when it is an owner key of
  // the project. The check is one read, GET /keys, sent with the key: the
  // server refuses a key it does not know, one that expired and one of
  // another project, and its list says whether the key is an owner's.
  // Anything else is refused here with OwnerKeyRefusedError and not kept.
  // That check is a courtesy to the person; the server checks again on
  // every owner-only request.
  enter: async (slug: string, entered: string): Promise<HeldOwnerKey> => {
    const secret = entered.trim();
    if (secret === "") throw new OwnerKeyRefusedError("Enter the owner key.");
    if (!keyShape.test(secret)) {
      throw new OwnerKeyRefusedError(
        `That is not a Hadron API key: a key starts with ${KEY_PREFIX} and has no spaces. Nothing was sent.`,
      );
    }
    let keys: ApiKey[];
    try {
      keys = await request<ApiKey[]>(`/projects/${slug}/keys`, { headers: { "X-API-Key": secret } });
    } catch (err) {
      const said = withoutSecret(err instanceof Error ? err.message : "the request failed", secret);
      if (err instanceof ApiError && err.code === "KEY_EXPIRED") {
        throw new OwnerKeyRefusedError(`This key has expired, and the server refuses it (${said}).`);
      }
      if (err instanceof ApiError && err.status === 401) {
        throw new OwnerKeyRefusedError(
          "The server does not know this key. Check that all of it was pasted, and that it was not rotated or revoked.",
        );
      }
      if (err instanceof ApiError && err.status === 403) {
        throw new OwnerKeyRefusedError("This key belongs to another project, not to this one.");
      }
      throw new OwnerKeyRefusedError(`The key could not be checked: ${said}`);
    }
    const listed = keys.find((k) => k.key_prefix === secret.slice(0, LISTED_PREFIX_LENGTH));
    if (!listed) {
      throw new OwnerKeyRefusedError(
        "The server accepted the key but does not list it, so it could not be confirmed as an owner key. It was not kept.",
      );
    }
    if (listed.role !== "owner") {
      throw new OwnerKeyRefusedError(
        `"${listed.name}" is an agent key. Deciding a gate and the other owner-only actions take an owner key, and the server refuses an agent key for them.`,
      );
    }
    const info = { name: listed.name, prefix: listed.key_prefix };
    holdOwnerKey(slug, secret, info);
    return info;
  },
};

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

// How many pages of one list are read at the same time.
export const LIST_READERS = 4;

// Every item of a list endpoint, in the list's order. A list answers with one
// page, 50 items unless per_page says otherwise and never more than
// MAX_PER_PAGE. The first page says how many there are, and the others are
// read a few at a time.
async function requestAll<T>(path: string, params?: object): Promise<T[]> {
  const read = (page: number) =>
    requestPaginated<T>(`${path}${queryString({ ...params, per_page: String(MAX_PER_PAGE), page: String(page) })}`);

  const first = await read(1);
  const count = first.items.length === 0 ? 1 : (first.pagination?.pages ?? 1);
  if (count <= 1) return first.items;

  const rest: PaginatedData<T>[] = [];
  let next = 2;
  async function reader() {
    while (next <= count) {
      const page = next++;
      try {
        rest[page - 2] = await read(page);
      } catch (err) {
        // One failed page fails the list, so the other readers stop asking.
        next = count + 1;
        throw err;
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(LIST_READERS, count - 1) }, reader));
  if (rest.every((page) => page.pagination?.total === first.pagination?.total)) {
    return [first, ...rest].flatMap((page) => page.items);
  }

  // The list grew or shrank meanwhile. Pages read out of order across such a
  // change can miss an item that was there all along, so the rest is read
  // again in turn, to where the list ends by then.
  const all = [...first.items];
  for (let page = 2; ; page++) {
    const data = await read(page);
    all.push(...data.items);
    if (data.items.length === 0 || page >= (data.pagination?.pages ?? 1)) return all;
  }
}

// Projects
export const members = {
  list: (slug: string) => request<Member[]>(`/projects/${slug}/members`),
  search: (slug: string, q: string) =>
    request<{ items: MemberCandidate[]; more: boolean }>(`/projects/${slug}/members/search${queryString({ q })}`),
  add: (slug: string, data: MemberAddRequest) =>
    request<Member>(`/projects/${slug}/members`, { method: "POST", body: json<MemberAddRequest>(data) }),
  setRole: (slug: string, id: string, role: ProjectRole) =>
    request<Member>(`/projects/${slug}/members/${id}`, { method: "PATCH", body: json<{ role: ProjectRole }>({ role }) }),
  remove: (slug: string, id: string) => request<void>(`/projects/${slug}/members/${id}`, { method: "DELETE" }),
};

// For Hadron Admins.
export const provisioningKeys = {
  list: () => request<ProvisioningKey[]>("/provisioning-keys"),
  create: (data: ProvisioningKeyCreateRequest) =>
    request<ProvisioningKeyWithSecret>("/provisioning-keys", {
      method: "POST",
      body: json<ProvisioningKeyCreateRequest>(data),
    }),
  revoke: (id: string) => request<void>(`/provisioning-keys/${id}`, { method: "DELETE" }),
};

export const unsignedCallers = {
  report: () => request<UnsignedCallersReport>("/unsigned-callers"),
};

// Of one project for its Admins, and without a slug of everything for Hadron Admins.
const auditPath = (slug?: string) => (slug ? `/projects/${slug}/audit` : "/audit");
export const audit = {
  list: (slug: string | undefined, filter: AuditFilter, page: number) =>
    requestPaginated<AuditEntry>(`${auditPath(slug)}${queryString({ ...filter, page: String(page) })}`),
  exportUrl: (slug: string | undefined, filter: AuditFilter) => `${BASE_URL}${auditPath(slug)}/export${queryString(filter)}`,
};

export const projects = {
  list: () => requestAll<Project>("/projects"),
  listArchived: () => requestAll<Project>("/projects", { archived: "true" }),
  setArchived: (slug: string, archived: boolean) =>
    request<Project>(`/projects/${slug}/${archived ? "archive" : "restore"}`, { method: "POST" }),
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
  // name is the project's, as the person typed it.
  delete: (slug: string, name: string) =>
    request<void>(`/projects/${slug}${queryString({ confirm: name })}`, { method: "DELETE" }),
  // Owner key only: the agent cap a lane gets when it is created.
  setDefaultAgentCap: (slug: string, cap: number) =>
    ownerRequest<Project>(slug, "", {
      method: "PATCH",
      body: json<ProjectUpdateRequest>({ settings: { default_agent_cap: cap } }),
    }),
  listKeys: (slug: string) => request<ApiKey[]>(`/projects/${slug}/keys`),
  createKey: (slug: string, data: ApiKeyCreateRequest) =>
    request<ApiKeyWithSecret>(`/projects/${slug}/keys`, {
      method: "POST",
      body: json<ApiKeyCreateRequest>(data),
    }),
  updateKey: (slug: string, keyId: string, data: ApiKeyUpdateRequest) =>
    request<ApiKey>(`/projects/${slug}/keys/${keyId}`, {
      method: "PATCH",
      body: json<ApiKeyUpdateRequest>(data),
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
  // The bulk route, for one ticket: it changes only the labels named. It
  // answers 200 with the ticket's own error when it refused the change.
  changeLabels: async (
    slug: string,
    ticketId: string,
    change: { add?: string[]; remove?: string[] },
  ) => {
    const answer = await request<BulkResponse>(`/projects/${slug}/tickets/bulk/label`, {
      method: "POST",
      body: json<BulkLabelRequest>({ tickets: [ticketId], ...change }),
    });
    const refused = answer.results.find((r) => !r.ok);
    if (refused) throw new Error(refused.error?.message ?? "The tags were not changed.");
  },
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
  // Owner key only: a done or cancelled ticket returns to ready.
  reopen: (slug: string, ticketId: string, reason: string) =>
    ownerRequest<Ticket>(slug, `/tickets/${encodeURIComponent(ticketId)}/reopen`, {
      method: "POST",
      body: json<TicketReopenRequest>({ reason }),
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
  // One page of the ticket's log, newest first.
  log: (slug: string, ticketId: string, params?: TicketLogParams) =>
    requestPaginated<ExecutionLogEntry>(`/projects/${slug}/tickets/${ticketId}/log${queryString(params)}`),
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
  // asOwner sends it with the owner key, which some answers about a benchmark take.
  answer: (slug: string, decisionId: string, data: DecisionAnswerRequest, asOwner = false) => {
    const path = `/decisions/${encodeURIComponent(decisionId)}/answer`;
    const options = { method: "POST", body: json<DecisionAnswerRequest>(data) };
    return asOwner
      ? ownerRequest<Decision>(slug, path, options)
      : request<Decision>(`/projects/${slug}${path}`, options);
  },
};

// Benchmarks. Agents define them and send runs; the UI reads.
export const benchmarks = {
  summary: (slug: string) => request<BenchmarkSummary>(`/projects/${slug}/benchmark-summary`),
  listAll: (slug: string, environment: string, trend: number) =>
    requestAll<Benchmark>(`/projects/${slug}/benchmarks`, { environment, trend: String(trend) }),
  get: (slug: string, ref: string, environment: string) =>
    request<Benchmark>(`/projects/${slug}/benchmarks/${encodeURIComponent(ref)}${queryString({ environment })}`),
  history: (slug: string, ref: string, environment: string) =>
    request<BenchmarkHistory>(
      `/projects/${slug}/benchmarks/${encodeURIComponent(ref)}/history${queryString({ environment, limit: "1000" })}`,
    ),
  // The newest runs, voided ones and history too.
  runs: async (slug: string, environment: string) =>
    (await requestPaginated<BenchmarkRun>(`/projects/${slug}/benchmark-runs${queryString({ environment, per_page: "50" })}`))
      .items,
};

// Coordinator's notes, which the API calls memories. Only a project with the
// setting coordinator_notes has them.
const notePath = (slug: string, id: string) => `/projects/${slug}/memories/${encodeURIComponent(id)}`;
const noteAction = (action: string) => (slug: string, id: string, version: number) =>
  request<Note>(`${notePath(slug, id)}/${action}`, {
    method: "POST",
    body: json<NoteActionRequest>({ version }),
  });
export const notes = {
  // Every note the filter selects, newest first. This list has no total, so it
  // is read until a page is not full.
  listAll: async (slug: string, filter: NoteFilter): Promise<Note[]> => {
    const all: Note[] = [];
    for (let page = 1; ; page++) {
      const qs = queryString({ ...filter, limit: String(MAX_PER_PAGE), page: String(page) });
      const items = await request<Note[]>(`/projects/${slug}/memories${qs}`);
      all.push(...items);
      if (items.length < MAX_PER_PAGE) return all;
    }
  },
  counts: (slug: string) => request<NoteCounts>(`/projects/${slug}/memories/counts`),
  get: (slug: string, id: string) => request<Note>(notePath(slug, id)),
  history: (slug: string, id: string) => request<NoteVersion[]>(`${notePath(slug, id)}/history`),
  // The server refuses an edit whose version is no longer the note's.
  update: (slug: string, id: string, data: NoteUpdateRequest) =>
    request<Note>(notePath(slug, id), { method: "PATCH", body: json<NoteUpdateRequest>(data) }),
  accept: noteAction("accept"),
  pin: noteAction("pin"),
  unpin: noteAction("unpin"),
  restore: noteAction("restore"),
  remove: (slug: string, id: string, reason: NoteRemovalReason) =>
    request<void>(`${notePath(slug, id)}${queryString({ reason })}`, { method: "DELETE" }),
  // The owner's: the note and its history are gone for good.
  erase: (slug: string, id: string) =>
    ownerRequest<void>(slug, `/memories/${encodeURIComponent(id)}/erase`, { method: "POST" }),
};

// Lanes. A lane is named by its display id (HDN-L2) or its UUID. The pages
// read them; the one change they make is the owner's, to the agent cap.
export const lanes = {
  // Owner key only: how many agents the lane may run at once.
  setAgentCap: (slug: string, laneId: string, cap: number) =>
    ownerRequest<Lane>(slug, `/lanes/${encodeURIComponent(laneId)}`, {
      method: "PATCH",
      body: json<LaneCapRequest>({ agent_cap: cap }),
    }),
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

// Gates. A gate is named by its display id (HDN-L2-G1) or its UUID.
export const gates = {
  // Owner key only: approve the gate, which closes its lane, or reject it
  // with notes, which returns the lane to active.
  decide: (slug: string, gateId: string, data: GateDecideRequest) =>
    ownerRequest<Gate>(slug, `/gates/${encodeURIComponent(gateId)}/decide`, {
      method: "POST",
      body: json<GateDecideRequest>(data),
    }),
  // What a person found when they tried an item. The server takes it from
  // somebody signed in or with the owner key.
  mark: (slug: string, itemId: string, data: AcceptanceMarkRequest) =>
    ownerRequest<AcceptanceItem>(slug, `/gate-acceptance/${encodeURIComponent(itemId)}/mark`, {
      method: "PUT",
      body: json<AcceptanceMarkRequest>(data),
    }),
  clearMark: (slug: string, itemId: string, submission: number) =>
    ownerRequest<AcceptanceItem>(slug, `/gate-acceptance/${encodeURIComponent(itemId)}/mark?submission=${submission}`, {
      method: "DELETE",
    }),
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
  // The project's tickets as a CSV file.
  exportCsv: (slug: string) => send(`/projects/${slug}/analytics/export`).then((res) => res.blob()),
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

export { ApiError, OwnerKeyNeededError, OwnerKeyRefusedError };
export type { PaginatedData };
