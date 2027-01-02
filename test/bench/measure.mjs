// Measures eight of Hadron's nine benchmarks (benchmarks.json) against a running Hadron, twice, and
// writes results.json. It only reads; see read.mjs. README.md has the settings and what each figure is.
//
//   BENCH_URL=https://hadron.example.com BENCH_PROJECT=<slug> node test/bench/measure.mjs
import { renameSync, writeFileSync } from "node:fs";
import { browser } from "./browser.mjs";
import { AT_ONCE, Unmeasured, isCommand, reader, reason } from "./read.mjs";
import { definitions, measureTwice } from "./results.mjs";

const API_SAMPLES = 20;
const SLOW_SAMPLES = 10; // for a page, and for 40 reads
const READS = 40;
const LISTED = 200;
// The What's new dialog opens by itself on a first visit, over the page.
const NO_DIALOG = `localStorage.setItem("hadron_whats_new", JSON.stringify({ mark: "2099-01-01-0000-z", seen: [] }))`;

async function times(n, sample) {
  const samples = [];
  for (let i = 0; i < n; i++) samples.push(await sample(i));
  return samples;
}

// Work with a reader of its own, which keeps to the time the measurement has left.
const reading = ({ base, key }, work) => async ({ left } = {}) => {
  const client = reader(base, { key, left });
  try {
    return await work(client.get);
  } finally {
    client.close();
  }
};

// Every benchmark as a function that returns its samples. Each asks once before it counts, so that
// no sample pays for the connection.
export function benchmarks({ base, project, key, ticket }) {
  const api = `/api/v1/projects/${encodeURIComponent(project)}`;
  const page = `/projects/${encodeURIComponent(project)}`;

  // The same tickets in every run, as long as they are not deleted: the oldest.
  async function oldest(get, n) {
    const { items } = (await get(`${api}/tickets?sort=created_at&order=asc&per_page=${n}`, "the list of tickets")).data();
    if (items.length < n) throw new Unmeasured(`the project has ${items.length} tickets, and this takes ${n}`);
    return items.map((t) => t.display_id ?? t.id);
  }
  const theTicket = async (get) => encodeURIComponent(ticket || (await oldest(get, 1))[0]);

  const read = (work) => reading({ base, key }, work);
  const one = (pathOf, what, check = () => {}) =>
    read(async (get) => {
      const path = await pathOf(get);
      check((await get(path, what)).data());
      return times(API_SAMPLES, async () => (await get(path, what)).ms);
    });

  const pages = (open) => async ({ left }) => {
    const { get, close } = reader(base, { key, left });
    let chrome;
    try {
      // A page shows the sign-in page to whoever is not a person, whatever key a request has.
      if ((await get("/api/v1/me", "who is signed in")).data().sign_in === "required") {
        throw new Unmeasured("this Hadron requires sign-in, and its pages open only for a signed-in person");
      }
      const visit = await open(get);
      chrome = await browser(base, { key, left });
      await chrome.firstVisit(...visit(left));
      return await times(SLOW_SAMPLES, () => chrome.firstVisit(...visit(left)));
    } finally {
      close();
      await chrome?.close();
    }
  };

  return {
    "board-ready": pages(async () => (left) => [
      `${page}/board`,
      `document.querySelector('[aria-label="Board columns"] a[href*="/tickets/"]')`,
      { left, what: "the board showed no ticket", before: NO_DIALOG },
    ]),
    "ticket-ready": pages(async (get) => {
      const id = await theTicket(get);
      const { title } = (await get(`${api}/tickets/${id}`, "the ticket")).data();
      return (left) => [
        `${page}/tickets/${id}`,
        `[...document.querySelectorAll("h2")].some((h) => h.textContent === ${JSON.stringify(title)})`,
        { left, what: "the ticket page did not show its ticket", before: NO_DIALOG },
      ];
    }),
    "main-script-size": read(async (get) => {
      const html = (await get("/", "the start page")).text();
      const src = [...html.matchAll(/<script\b[^>]*>/g)].map(([tag]) => tag).find((tag) => tag.includes('type="module"'))?.match(/src="([^"]+)"/)?.[1];
      if (!src) throw new Unmeasured("the start page names no main script");
      return [(await get(src, "the main script")).size];
    }),
    "ticket-read": one(async (get) => `${api}/tickets/${await theTicket(get)}`, "the ticket"),
    "ticket-list-200": one(async () => `${api}/tickets?per_page=${LISTED}`, "the list of 200 tickets", ({ items }) => {
      if (items.length !== LISTED) throw new Unmeasured(`the list has ${items.length} tickets and not ${LISTED}`);
    }),
    analytics: one(async () => `${api}/analytics`, "analytics"),
    "reads-40-by-8": read(async (get) => {
      const ids = await oldest(get, READS);
      return (await times(SLOW_SAMPLES + 1, async () => {
        const start = performance.now();
        let next = 0;
        const take = async () => {
          for (let i = next++; i < READS; i = next++) await get(`${api}/tickets/${encodeURIComponent(ids[i % ids.length])}`, "a ticket");
        };
        await Promise.all(Array.from({ length: AT_ONCE }, take));
        return performance.now() - start;
      })).slice(1);
    }),
    "session-briefing": one(async () => `${api}/ignite`, "the briefing"),
  };
}

export function settings(env) {
  const { BENCH_URL, BENCH_PROJECT, BENCH_KEY = "", BENCH_TICKET = "", BENCH_ENVIRONMENT = "production", BENCH_OUT = "results.json" } = env;
  const minutes = Number(env.BENCH_PAUSE_MINUTES || 30);
  if (!BENCH_URL || !BENCH_PROJECT) throw new Error("set BENCH_URL to the address of a Hadron and BENCH_PROJECT to the slug of a project");
  if (!/^https?:$/.test(new URL(BENCH_URL).protocol)) throw new Error("BENCH_URL is not an http or https address");
  if (!(minutes >= 0)) throw new Error("BENCH_PAUSE_MINUTES is not a number of minutes");
  return { base: new URL(BENCH_URL).origin, project: BENCH_PROJECT, key: BENCH_KEY, ticket: BENCH_TICKET, environment: BENCH_ENVIRONMENT || "production", out: BENCH_OUT, minutes };
}

export async function main(env, say = console.error) {
  const { base, project, key, ticket, environment, out, minutes } = settings(env);
  const measure = benchmarks({ base, project, key, ticket });
  return measureTwice({
    benchmarks: definitions.filter((d) => measure[d.key]),
    measure,
    environment,
    say,
    version: reading({ base, key }, async (get) => {
      const { version, commit } = (await get("/api/v1/version", "the version")).data();
      return commit && commit !== "unknown" ? commit : version;
    }),
    dataSize: reading({ base, key }, async (get) => {
      const { count } = (await get(`/api/v1/projects/${encodeURIComponent(project)}/tickets/count`, "the number of tickets")).data();
      if (!Number.isInteger(count)) throw new Unmeasured("the number of tickets is not a number");
      return { count, of: "tickets" };
    }),
    pause: () => new Promise((done) => setTimeout(done, minutes * 60_000)),
    // Renamed into place, so that the file is whole whenever this process ends.
    keep: (run) => {
      writeFileSync(`${out}.part`, `${JSON.stringify(run, null, 2)}\n`);
      renameSync(`${out}.part`, out);
    },
  });
}

if (isCommand(import.meta)) {
  // In the CronJob's pod: store.mjs, in the other container, waits for this file to say that the run
  // has ended, or to be left alone because this process was killed.
  const { BENCH_ALIVE } = process.env;
  const tell = (what) => BENCH_ALIVE && writeFileSync(BENCH_ALIVE, what);
  tell("running");
  setInterval(() => tell("running"), 10_000).unref();
  process.once("exit", () => tell("ended"));
  // Ends by exit(), so that a browser that is open is ended too (browser.mjs).
  for (const [signal, status] of [["SIGHUP", 129], ["SIGINT", 130], ["SIGTERM", 143]]) process.once(signal, () => process.exit(status));
  try {
    console.log(JSON.stringify(await main(process.env), null, 2));
  } catch (err) {
    console.error(`no results: ${err.code ? reason(err) : err.message}`);
    process.exit(1);
  }
}
