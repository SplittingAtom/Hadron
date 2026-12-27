import { vi } from "vitest";

// A stand-in for the API that is as strict about its inputs as the server is.
// A page under test runs with its real hooks and API client; fetch is
// replaced by strictServer, which refuses, with the server's 400, a request
// the server would refuse for its shape:
//
//   - a route the server does not have,
//   - a query parameter the route does not take, or an integer one outside
//     its range (per_page above 200, for one),
//   - a body field the endpoint does not accept.
//
// Every refusal is also kept in `refusals`, so a test can end with
// expect(server.refusals).toEqual([]) and fail on a request the page should
// not have sent, whether or not the page shows the error.
//
// The tables below are copied from the server: the query parameters from
// QueryParams (internal/api/handlers/query.go) and ticketFilterParams
// (ticket_filter.go), the body fields from the request structs in
// internal/models. They cover the routes the web UI calls. When the server's
// tables change, these change with them.

type Range = [min: number, max: number];
// A query parameter is any text, an integer in a range, or one or more values
// of a list, comma-separated.
type QuerySpec = Record<string, true | Range | string[]>;
// A body field holds any value, an object with its own fields, or a list of
// such objects (written as a one-item array).
type BodySpec = { [field: string]: true | BodySpec | [BodySpec] };

const paging: QuerySpec = { page: [1, 10_000_000], per_page: [1, 200] };

const ticketStatuses = [
  "backlog", "ready", "assigned", "in_progress", "in_review", "done", "blocked",
  "changes_requested", "cancelled",
];
const ticketTypes = ["feature", "enhancement", "optimization", "bug"];
const priorities = ["critical", "high", "medium", "low"];

const ticketFilters: QuerySpec = {
  ...Object.fromEntries(
    [
      "spec_id", "sub_project_id", "assigned_to", "label", "search", "q",
      "created_after", "created_before", "closed_after", "closed_before", "updated_after",
    ].map((name) => [name, true as const]),
  ),
  status: ticketStatuses,
  type: ticketTypes,
  ticket_type: ticketTypes,
  priority: priorities,
  sort: [
    "created_at", "updated_at", "closed_at", "started_at", "completed_at", "priority", "status",
    "ticket_type", "display_id", "title",
  ],
  order: ["asc", "desc"],
};

function fields(...names: string[]): BodySpec {
  return Object.fromEntries(names.map((name) => [name, true as const]));
}

const criterion = fields("id", "description", "passed");
const settings: BodySpec = {
  ...fields("labels", "default_branch"),
  agent_defaults: fields("provider", "max_attempts", "timeout_minutes"),
};

const P = "/projects/{slug}";
const T = `${P}/tickets/{ticketID}`;

interface RouteSpec {
  query?: QuerySpec;
  body?: BodySpec;
}

export const routes: Record<string, RouteSpec> = {
  "GET /version": {},
  "GET /projects": { query: paging },
  "POST /projects": {
    body: { ...fields("name", "slug", "code", "description", "repository", "default_branch"), settings },
  },
  "GET /onboarding": { query: { format: true } },
  "GET /activity": { query: { limit: [1, 200], projects: true } },
  "GET /suggestions": { query: { status: ["open", "accepted", "dismissed"], ...paging } },
  "POST /suggestions": { body: fields("project_slug", "body", "author") },
  "PATCH /suggestions": { query: { id: true }, body: fields("status") },

  [`GET ${P}`]: {},
  [`PATCH ${P}`]: {
    body: { ...fields("name", "code", "description", "repository", "default_branch"), settings },
  },
  [`DELETE ${P}`]: {},
  [`GET ${P}/keys`]: {},
  [`POST ${P}/keys`]: { body: fields("name", "role", "agent_id", "expires_at") },
  [`POST ${P}/keys/{keyID}/rotate`]: {},
  [`DELETE ${P}/keys/{keyID}`]: {},

  [`GET ${P}/sub-projects`]: { query: paging },
  [`POST ${P}/sub-projects`]: { body: fields("name", "slug", "description", "path") },
  [`GET ${P}/sub-projects/{subSlug}`]: {},
  [`PATCH ${P}/sub-projects/{subSlug}`]: { body: fields("name", "description", "path") },
  [`DELETE ${P}/sub-projects/{subSlug}`]: {},

  [`GET ${P}/specs`]: {
    query: { status: ["draft", "review", "approved", "in_progress", "complete"], ...paging },
  },
  [`POST ${P}/specs`]: {
    body: {
      ...fields(
        "sub_project_id", "title", "description", "goals", "architecture", "constraints",
        "author", "reviewers",
      ),
      acceptance_criteria: [criterion],
    },
  },
  [`GET ${P}/specs/{specID}`]: {},
  [`PATCH ${P}/specs/{specID}`]: {
    body: {
      ...fields("title", "description", "goals", "architecture", "constraints", "reviewers"),
      acceptance_criteria: [criterion],
    },
  },
  [`POST ${P}/specs/{specID}/transition`]: { body: fields("status", "approved_by") },
  [`GET ${P}/specs/{specID}/tickets`]: {},
  [`DELETE ${P}/specs/{specID}`]: { query: { agent_id: true } },

  [`GET ${P}/decisions`]: {
    query: {
      q: true, status: ["open", "decided", "superseded"], key: true, ticket_id: true,
      spec_id: true, lane_id: true, ...paging,
    },
  },
  [`POST ${P}/decisions`]: {
    body: fields(
      "key", "question", "options", "ticket_id", "spec_id", "lane_id", "supersedes", "chosen",
      "note", "decided_by", "decided_at", "agent_id",
    ),
  },
  [`GET ${P}/decisions/{decisionID}`]: {},
  [`POST ${P}/decisions/{decisionID}/answer`]: {
    body: fields("chosen", "decided_by", "note", "decided_at", "supersede", "agent_id"),
  },

  [`GET ${P}/analytics`]: { query: { days: [1, 365] } },

  [`GET ${P}/tickets`]: { query: { ...ticketFilters, ...paging } },
  [`GET ${P}/tickets/count`]: { query: { ...ticketFilters, ...paging } },
  [`GET ${P}/tickets/summary`]: { query: { ...ticketFilters, ...paging } },
  [`GET ${P}/tickets/next`]: { query: { type: ticketTypes, priority: priorities } },
  [`GET ${P}/tickets/search`]: { query: { q: true, limit: [1, 50] } },
  [`POST ${P}/tickets`]: {
    body: {
      ...fields(
        "sub_project_id", "spec_id", "parent_ticket_id", "title", "description", "ticket_type",
        "priority", "effort", "labels", "target_branch", "repository", "status", "blocks",
        "blocked_by", "idempotency_key",
      ),
      acceptance_criteria: [criterion],
      links: [fields("ticket_id", "link_type")],
    },
  },
  [`GET ${T}`]: {},
  [`PATCH ${T}`]: {
    body: {
      ...fields(
        "sub_project_id", "spec_id", "title", "description", "ticket_type", "priority", "effort",
        "labels", "target_branch", "repository", "reviewer", "review_notes",
      ),
      acceptance_criteria: [criterion],
    },
  },
  [`DELETE ${T}`]: { query: { agent_id: true } },
  [`POST ${T}/transition`]: { body: fields("status", "reason", "agent_id") },
  [`POST ${T}/reopen`]: { body: fields("reason", "agent_id") },
  [`POST ${T}/links`]: { body: fields("ticket_id", "link_type") },
  [`DELETE ${T}/links/{linkType}/{targetID}`]: {},
  [`POST ${T}/dependencies`]: { body: fields("blocked_by", "blocks") },
  [`DELETE ${T}/dependencies`]: {
    query: { blocked_by: true, blocks: true },
    body: fields("blocked_by", "blocks"),
  },
  [`POST ${T}/claim`]: { body: fields("agent_id", "agent_provider") },
  [`POST ${T}/complete`]: {
    body: fields("summary", "branch", "pr_url", "commit_sha", "verification"),
  },
  [`POST ${T}/cost`]: { body: fields("tokens_in", "tokens_out", "dollars", "model", "estimated") },
  [`POST ${T}/notes`]: { body: fields("notes") },
  [`POST ${T}/criteria/{criterionID}`]: { body: fields("passed", "notes") },
  [`GET ${T}/log`]: { query: { kind: true, ...paging } },
  [`POST ${T}/log`]: { body: fields("event_type", "kind", "message", "metadata") },
};

// The one request the UI makes outside the API: the build's id, in a file the
// web build writes and the server hands out as it is, without the envelope
// (internal/spa). The update notice asks for it. An answer under this key
// replaces the default.
export const BUILD_FILE_REQUEST = "GET /build.json";

// One request the page made.
export interface Call {
  method: string;
  // The path below /api/v1, without the query string.
  path: string;
  // The route it matched, as the table spells it.
  route: string;
  // The path's placeholders: slug, ticketID and so on.
  params: Record<string, string>;
  query: URLSearchParams;
  body?: unknown;
}

// What a test answers a route with: the response's `data`, or a function of
// the request that returns it. A function may return refuse(...) instead.
export type Answer = object | ((call: Call) => unknown);

class Refusal {
  readonly status: number;
  readonly code: string;
  readonly message: string;
  constructor(status: number, code: string, message: string) {
    this.status = status;
    this.code = code;
    this.message = message;
  }
}

// An error answer, as the server words one: refuse(409, "DELETED", "...").
export function refuse(status: number, code: string, message: string): Refusal {
  return new Refusal(status, code, message);
}

// One page of a list, cut the way the server cuts it: 50 items unless
// per_page says otherwise.
export function paginate<T>(items: T[], query: URLSearchParams) {
  const perPage = Number(query.get("per_page") ?? 50);
  const page = Number(query.get("page") ?? 1);
  return {
    items: items.slice((page - 1) * perPage, page * perPage),
    pagination: {
      total: items.length,
      page,
      per_page: perPage,
      pages: Math.ceil(items.length / perPage),
    },
  };
}

function matchRoute(method: string, path: string) {
  const segments = path.split("/");
  let best: { route: string; params: Record<string, string> } | undefined;
  for (const route of Object.keys(routes)) {
    const [routeMethod, pattern] = route.split(" ");
    const parts = pattern.split("/");
    if (routeMethod !== method || parts.length !== segments.length) continue;
    const params: Record<string, string> = {};
    const fits = parts.every((part, i) => {
      if (!part.startsWith("{")) return part === segments[i];
      params[part.slice(1, -1)] = segments[i];
      return segments[i] !== "";
    });
    // A fixed segment wins over a placeholder: /tickets/summary is not a
    // ticket called "summary".
    if (fits && (!best || Object.keys(params).length < Object.keys(best.params).length)) {
      best = { route, params };
    }
  }
  return best;
}

function checkQuery(query: URLSearchParams, spec: QuerySpec = {}): string | undefined {
  for (const [name, value] of query) {
    const declared = spec[name];
    if (declared === undefined) return `${name}: unknown query parameter`;
    if (declared === true || value === "") continue;
    if (typeof declared[0] === "string") {
      const unknown = value.split(",").find((v) => !(declared as string[]).includes(v.trim()));
      if (unknown !== undefined) {
        return `${name}: expected one of ${declared.join(", ")}, got "${unknown}"`;
      }
      continue;
    }
    const [min, max] = declared as Range;
    const n = Number(value);
    if (!Number.isInteger(n) || n < min || n > max) {
      return `${name}: expected an integer from ${min} to ${max}, got "${value}"`;
    }
  }
  return undefined;
}

function checkBody(body: unknown, spec: BodySpec, at = ""): string | undefined {
  if (typeof body !== "object" || body === null || Array.isArray(body)) {
    return `${at || "the request body"}: expected a JSON object`;
  }
  for (const [name, value] of Object.entries(body)) {
    const path = at ? `${at}.${name}` : name;
    const declared = spec[name];
    if (declared === undefined) return `${path}: unknown field`;
    if (declared === true || value === null) continue;
    if (Array.isArray(declared)) {
      if (!Array.isArray(value)) return `${path}: expected a list`;
      for (const [i, item] of value.entries()) {
        const refused = checkBody(item, declared[0], `${path}[${i}]`);
        if (refused) return refused;
      }
      continue;
    }
    const refused = checkBody(value, declared, path);
    if (refused) return refused;
  }
  return undefined;
}

function respond(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

// strictServer replaces fetch until vi.unstubAllGlobals(). `answers` maps a
// request to its answer, by exact path ("GET /projects/p/tickets/HDN-1") or
// by route ("GET /projects/{slug}/tickets"); the exact path wins. A route
// with no answer gets an empty list for a GET and an empty object otherwise.
export function strictServer(answers: Record<string, Answer> = {}) {
  const calls: Call[] = [];
  const refusals: string[] = [];

  function refused(request: string, message: string) {
    refusals.push(`${request}: ${message}`);
    return respond(400, { error: { code: "BAD_REQUEST", message } });
  }

  async function fakeFetch(input: RequestInfo | URL, init?: RequestInit) {
    const url = new URL(String(input), "http://hadron.example.com");
    const method = init?.method ?? "GET";
    if (!url.pathname.startsWith("/api/v1/")) {
      const request = `${method} ${url.pathname}${url.search}`;
      if (request !== BUILD_FILE_REQUEST) {
        refusals.push(`${request}: no such route`);
        return respond(404, { error: { code: "NOT_FOUND", message: "not found" } });
      }
      calls.push({ method, path: url.pathname, route: request, params: {}, query: url.searchParams });
      return respond(200, answers[request] ?? { id: "build-under-test" });
    }
    const path = url.pathname.replace(/^\/api\/v1/, "");
    const request = `${method} ${path}${url.search}`;

    const matched = matchRoute(method, path);
    if (!matched) {
      refusals.push(`${request}: no such route`);
      return respond(404, { error: { code: "NOT_FOUND", message: "not found" } });
    }
    const spec = routes[matched.route];
    const badQuery = checkQuery(url.searchParams, spec.query);
    if (badQuery) return refused(request, badQuery);

    let body: unknown;
    if (typeof init?.body === "string" && init.body !== "") {
      body = JSON.parse(init.body);
      const badBody = spec.body
        ? checkBody(body, spec.body)
        : "this endpoint takes no request body";
      if (badBody) return refused(request, badBody);
    }

    const call: Call = { method, path, route: matched.route, params: matched.params, query: url.searchParams, body };
    calls.push(call);

    const answer = answers[`${method} ${path}`] ?? answers[matched.route];
    const data =
      typeof answer === "function"
        ? answer(call)
        : (answer ?? (method === "GET" ? paginate([], url.searchParams) : {}));
    if (data instanceof Refusal) {
      return respond(data.status, { error: { code: data.code, message: data.message } });
    }
    return respond(200, { data });
  }

  vi.stubGlobal("fetch", vi.fn(fakeFetch));
  return { calls, refusals };
}
