import { vi } from "vitest";
import serverRoutes from "./server-routes.json";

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
// What the server accepts is not written here. It is server-routes.json, which
// a Go test (internal/api/web_strict_server_test.go) reads off the server's
// OpenAPI document, itself built from the router, the query parameters the
// server enforces (handlers.QueryParams) and its request structs. That test
// fails when the file and the server differ, and
//
//   HADRON_UPDATE_WEB=1 go test ./internal/api -run TestWebStrictServer
//
// writes the file again. It holds every route under /api/v1, whether or not
// the web UI calls it yet.

type Range = [min: number, max: number];
// A query parameter is any text, an integer in a range, or one or more values
// of a list, comma-separated.
type QuerySpec = Record<string, true | Range | string[]>;
// A body field holds any value, an object with its own fields, or a list of
// such objects (written as a one-item array).
type BodySpec = { [field: string]: true | BodySpec | [BodySpec] };

interface RouteSpec {
  query?: QuerySpec;
  body?: BodySpec;
}

export const routes = serverRoutes as unknown as Record<string, RouteSpec>;

// The one request the UI makes outside the API: the build's id, in a file the
// web build writes and the server hands out as it is, without the envelope
// (internal/spa). The update notice asks for it. An answer under this key
// replaces the default.
export const BUILD_FILE_REQUEST = "GET /build.json";
// And signing out, which is outside the API too. A test answers it as it does a route.
export const SIGN_OUT_REQUEST = "POST /auth/sign-out";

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
  // The request's headers, their names in lower case. A test reads these to
  // check which requests carried an API key.
  headers: Record<string, string>;
}

// What a test answers a route with: the response's `data`, or a function of
// the request that returns it, now or later. A function may return refuse(...) instead.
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

function headersOf(init?: RequestInit): Record<string, string> {
  const headers: Record<string, string> = {};
  new Headers(init?.headers).forEach((value, name) => {
    headers[name.toLowerCase()] = value;
  });
  return headers;
}

function respond(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

// What the layout of every page reads, answered as by a server without either.
const unasked: Record<string, unknown> = {
  "GET /me": { sign_in: "off" },
  "GET /projects/{slug}/benchmark-summary": {
    total: 0,
    active: 0,
    not_needed: true,
    environment: "production",
    results_due: false,
    flagged: 0,
    proposed: 0,
    waiting: [],
  },
};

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
      if (request !== BUILD_FILE_REQUEST && request !== SIGN_OUT_REQUEST) {
        refusals.push(`${request}: no such route`);
        return respond(404, { error: { code: "NOT_FOUND", message: "not found" } });
      }
      calls.push({
        method,
        path: url.pathname,
        route: request,
        params: {},
        query: url.searchParams,
        headers: headersOf(init),
      });
      const answer = answers[request];
      const data = typeof answer === "function" ? answer(calls[calls.length - 1]) : answer;
      if (data instanceof Refusal) {
        return respond(data.status, { error: { code: data.code, message: data.message } });
      }
      return respond(200, data ?? { id: "build-under-test" });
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

    const call: Call = {
      method,
      path,
      route: matched.route,
      params: matched.params,
      query: url.searchParams,
      body,
      headers: headersOf(init),
    };
    calls.push(call);

    // Unless a test says otherwise nobody signs in, and there are no benchmarks.
    const answer =
      answers[`${method} ${path}`] ??
      answers[matched.route] ??
      unasked[matched.route];
    const data =
      typeof answer === "function"
        ? await answer(call)
        : (answer ?? (method === "GET" ? paginate([], url.searchParams) : {}));
    if (data instanceof Refusal) {
      return respond(data.status, { error: { code: data.code, message: data.message } });
    }
    return respond(200, { data });
  }

  vi.stubGlobal("fetch", vi.fn(fakeFetch));
  return { calls, refusals };
}
