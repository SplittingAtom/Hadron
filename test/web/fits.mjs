// Does every page of the web UI fit the window? Opens the pages of a running Hadron in headless
// Chrome at a phone's, a small laptop's and a desktop's width, with the longest names a project can
// hold, and fails when a page is wider than its window or the New Ticket dialog leaves it.
//
//   node test/web/fits.mjs http://localhost:18881
//
// It writes a project to that server, so give it a throwaway one. Needs node 22 and Chrome, named by
// CHROME when it is not google-chrome, and no package: it speaks to Chrome over its own protocol.
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

const base = (process.argv[2] ?? "").replace(/\/$/, "");
if (!base) {
  console.error("usage: node test/web/fits.mjs <address of a throwaway Hadron>");
  process.exit(2);
}
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

// ---- a project with long names ----
const word = "W".repeat(90);
const link = `https://example.com/${"averylongpathsegment".repeat(8)}`;
const slug = `fits-${Date.now()}`;
let key = "";

async function post(route, body) {
  const res = await fetch(`${base}/api/v1${route}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: base, ...(key && { "X-API-Key": key }) },
    body: JSON.stringify(body),
  });
  const answer = await res.json();
  if (!res.ok) throw new Error(`POST ${route}: ${res.status} ${JSON.stringify(answer.error)}`);
  return answer.data;
}

key = (
  await post("/projects", {
    name: `Long ${word}`,
    slug,
    code: `F${Date.now().toString(36).slice(-7).toUpperCase()}`,
    description: link,
    settings: { coordinator_notes: true },
  })
).api_key;
const project = `/projects/${slug}`;
await post(`${project}/sub-projects`, { name: `Part ${word}`, slug: "part", description: link });
const spec = await post(`${project}/specs`, {
  title: `Spec ${word}`,
  description: `## ${word}\n\n${link}\n\n| a | b |\n|---|---|\n| 1 | ${word} |\n\n\`\`\`\n${word}${word}\n\`\`\``,
  goals: [link],
  architecture: link,
  acceptance_criteria: [{ id: "ac-1", description: link }],
  author: `author-${"y".repeat(60)}`,
});
const ticket = await post(`${project}/tickets`, {
  title: `Ticket ${word}`,
  description: link,
  spec_id: spec.id,
  labels: [`label-${"l".repeat(60)}`],
  acceptance_criteria: [{ id: "ac-1", description: link }],
});
await post(`${project}/decisions`, {
  key: "FIT-1",
  question: link,
  options: [link, "no"],
  ticket_id: ticket.display_id,
});
await post(`${project}/memories`, { title: "N".repeat(90), body: link, author: "fits" });
const lane = await post(`${project}/lanes`, { name: `Lane ${word.slice(0, 80)}`, goal: link });
const benchmark = await post(`${project}/benchmarks`, {
  key: "b".repeat(90), name: `Benchmark ${word}`, area: `Area ${word.slice(0, 80)}`, unit: "u".repeat(40),
  better: "lower", kind: "exact", how: link, target: 123456789, reason: link,
});
for (const [i, value] of [100000000, 100000000, 100000000, 987654321].entries()) {
  await post(`${project}/benchmark-runs`, {
    run_key: `run-${i}`, environment: "production", version: "v".repeat(200), measured_at: `2026-01-0${i + 1}T00:00:00Z`,
    results: [{ key: benchmark.key, method: 1, first: { value }, data_size: { count: 1e12, of: "x".repeat(90) } }],
  });
}
await post("/suggestions", { project_slug: slug, body: link, author: "fits" });

const pages = [
  "/projects",
  "/activity",
  "/suggestions",
  "/onboarding",
  "/docs/specs-and-tickets",
  project,
  `${project}?search=Ticket`,
  ...["specs", "board", "lanes", "sub-projects", "decisions", "benchmarks", "notes", "activity", "analytics"].map((p) => `${project}/${p}`),
  `${project}/specs/${spec.display_id}`,
  `${project}/tickets/${ticket.display_id}`,
  `${project}/lanes/${lane.display_id}`,
  `${project}/benchmarks/${benchmark.display_id}`,
];

// ---- Chrome ----
const profile = mkdtempSync(path.join(tmpdir(), "hadron-fits-"));
const chrome = spawn(
  process.env.CHROME ?? "google-chrome",
  ["--headless=new", "--no-sandbox", "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank"],
  { stdio: ["ignore", "ignore", "pipe"] },
);
const address = await new Promise((found, failed) => {
  let said = "";
  chrome.on("error", failed);
  chrome.on("exit", () => failed(new Error(`Chrome ended: ${said}`)));
  chrome.stderr.on("data", (chunk) => {
    said += chunk;
    const at = said.match(/DevTools listening on (ws:\S+)/);
    if (at) found(at[1]);
  });
});
const socket = new WebSocket(address);
await new Promise((open, failed) => {
  socket.onopen = open;
  socket.onerror = () => failed(new Error("Chrome did not answer"));
});
const waiting = new Map();
let asked = 0;
socket.onmessage = ({ data }) => {
  const message = JSON.parse(data);
  const wait = waiting.get(message.id);
  if (!wait) return;
  waiting.delete(message.id);
  if (message.error) wait.failed(new Error(message.error.message));
  else wait.done(message.result);
};
const send = (method, params = {}, sessionId) =>
  new Promise((done, failed) => {
    const id = ++asked;
    waiting.set(id, { done, failed });
    socket.send(JSON.stringify({ id, method, params, sessionId }));
  });

const { targetId } = await send("Target.createTarget", { url: "about:blank" });
const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
const page = (method, params) => send(method, params, sessionId);
const look = async (expression) => {
  const { result, exceptionDetails } = await page("Runtime.evaluate", { expression, returnByValue: true });
  if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
  return result.value;
};
async function until(expression, what) {
  for (let i = 0; i < 100; i++) {
    if (await look(expression)) return;
    await sleep(100);
  }
  throw new Error(`waited 10 seconds for ${what}`);
}
async function open(route) {
  await page("Page.navigate", { url: base + route });
  await until(
    `location.pathname + location.search === ${JSON.stringify(route)} && document.readyState === "complete" &&
     !!document.querySelector("h1, h2, h3, [data-slot=card]") && !/Loading/.test(document.body.innerText)`,
    `${route} to load`,
  );
  await sleep(250);
}
const windowOf = (width, height) =>
  page("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 1000 });

let problems = 0;
function check(ok, what) {
  if (ok) return;
  problems++;
  console.error(`does not fit: ${what}`);
}

try {
  // Without this the script below is not run.
  await page("Page.enable");
  await page("Page.addScriptToEvaluateOnNewDocument", {
    source: `localStorage.setItem("hadron_whats_new", JSON.stringify({ mark: "2099-01-01-0000-z", seen: [] }))`,
  });
  for (const width of [390, 1024, 1440]) {
    await windowOf(width, 844);
    for (const route of pages) {
      await open(route);
      const wide = await look("document.documentElement.scrollWidth");
      check(wide <= width, `${route} is ${wide} pixels wide in a window of ${width}`);
    }
  }
  for (const [width, height] of [[390, 844], [844, 390]]) {
    await windowOf(width, height);
    await open(`${project}/board`);
    await look(`[...document.querySelectorAll("button")].find((b) => b.textContent.includes("New Ticket")).click()`);
    await until(`!!document.querySelector("[role=dialog]")`, "the New Ticket dialog");
    await sleep(400);
    const box = await look(
      `(({ left, top, right, bottom }) => ({ left, top, right, bottom }))(document.querySelector("[role=dialog]").getBoundingClientRect())`,
    );
    const inside = box.left >= 0 && box.top >= 0 && box.right <= width && box.bottom <= height;
    check(inside, `the New Ticket dialog, ${JSON.stringify(box)}, in a window of ${width} by ${height}`);
  }
  if (problems === 0) console.log(`${pages.length} pages fit at 390, 1024 and 1440 pixels, and the dialog fits a phone both ways`);
} finally {
  chrome.removeAllListeners("exit");
  const ended = new Promise((done) => chrome.once("exit", done));
  // Chrome closes its own processes when asked to; killed, it leaves some writing to the profile.
  send("Browser.close").catch(() => {});
  const late = setTimeout(() => chrome.kill("SIGKILL"), 5000);
  await ended;
  clearTimeout(late);
  try {
    rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  } catch (err) {
    // What is left in the temporary folder says nothing about the pages.
    console.error(`the Chrome profile was not removed: ${err.message}`);
  }
}
process.exit(problems ? 1 : 0);
