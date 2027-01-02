// How the benchmarks talk to Hadron: they only read.
//
// mayRead is the one rule, for this process and for the browser (browser.mjs). Nothing else in the
// measuring script opens a connection to Hadron, and get() takes no method, so there is no call that
// could send anything but a GET.
import { realpathSync } from "node:fs";
import http from "node:http";
import https from "node:https";
import { pathToFileURL } from "node:url";
import { gunzipSync } from "node:zlib";

export const AT_ONCE = 8;
const REQUEST_MS = 30_000;

// A failure whose text may be stored with the results. Anything else, such as a refused connection,
// names an address and is stored by its code alone: see reason().
export class Unmeasured extends Error {}

export const reason = (err) =>
  err instanceof Unmeasured ? err.message : `not measured: ${err?.code ?? err?.name ?? "unknown error"}`;

// How many whole milliseconds something may take: `most`, or what the measurement has left.
export function timeFor(left, most = REQUEST_MS) {
  const time = Math.ceil(Math.min(most, left()));
  if (time <= 0) throw new Unmeasured("the 10 minutes for one measurement were used up");
  return time;
}

// Is this module the command that was started? In a ConfigMap volume a file is a link, and a module
// is named by what the link leads to.
export const isCommand = (meta) => Boolean(process.argv[1]) && meta.url === pathToFileURL(realpathSync(process.argv[1])).href;

// May this request be sent? Only a GET or a HEAD, only to the Hadron that is measured, and nothing
// under /auth/, where a GET starts or ends a sign-in.
export function mayRead(method, url, base) {
  const to = new URL(url, base);
  return ["GET", "HEAD"].includes(method) && to.origin === new URL(base).origin && !to.pathname.startsWith("/auth/");
}

// Reads from one Hadron, at most AT_ONCE requests at a time over connections that are kept. `left`
// says how many milliseconds the measurement still has.
export function reader(base, { key = "", left = () => REQUEST_MS, most = REQUEST_MS } = {}) {
  const client = new URL(base).protocol === "https:" ? https : http;
  const agent = new client.Agent({ keepAlive: true, maxSockets: AT_ONCE });

  // The answer, its size as it was sent, and the milliseconds until its last byte was here. `what`
  // names the request in an error, without the project or a host.
  function get(path, what = path) {
    const url = new URL(path, base);
    if (!mayRead("GET", url, base)) throw new Unmeasured(`${what} is not a read of the Hadron that is measured`);
    const headers = { "Accept-Encoding": "gzip", ...(key && url.pathname.startsWith("/api/") && { "X-API-Key": key }) };
    const time = timeFor(left, most);
    return new Promise((done, fail) => {
      const failed = (err) =>
        fail(["AbortError", "TimeoutError"].includes(err.name) ? new Unmeasured(`${what} did not answer within ${Math.ceil(time / 1000)} seconds`) : err);
      const start = performance.now();
      const req = client.request(url, { method: "GET", agent, headers, signal: AbortSignal.timeout(time) }, (res) => {
        const parts = [];
        res.on("data", (part) => parts.push(part));
        res.on("error", failed);
        res.on("end", () => {
          const ms = performance.now() - start;
          const sent = Buffer.concat(parts);
          if (res.statusCode !== 200) return failed(new Unmeasured(`${what} answered ${res.statusCode}`));
          const text = () => (res.headers["content-encoding"] === "gzip" ? gunzipSync(sent) : sent).toString("utf8");
          done({ ms, size: sent.length, text, data: () => JSON.parse(text()).data });
        });
      });
      req.on("error", failed);
      req.end();
    });
  }
  return { get, close: () => agent.destroy() };
}
