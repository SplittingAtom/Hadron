// Measures what Hadron's MCP server costs an agent, in tokens, and fails when a target of
// Specs/Hadron-MCP-server.md ("Target") is exceeded.
//
//   TARGET=<url> HADRON_API_KEY=<key> SLUG=<project> node measure.mjs [--seed]
//
// It lists the tools a worker key sees and works one task through /mcp: brief, take, three
// reports, complete. With --seed it first fills the project over REST, with a task of ordinary
// size and enough around it that nothing is short for want of content. Afterwards it lists the
// tools of a read-only key, asks for the largest results it can, and runs a lane of two tasks with
// a coordinator's key from its plan to its gate, counting the calls of the coordinator and of the
// agents. Last it turns on coordinator's notes and pins ten. Without --seed it takes the next ready task of the project it is given and completes it.
//
// With BENCH_OUT, a --seed run also writes the total of the work loop there, as the benchmark
// mcp-ticket-tokens in the format of test/bench. BENCH_VERSION is the commit it measured.
//
// Tokens are counted with the o200k_base encoding, as the targets were.
import { writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { definitions as ownBenchmarks, run } from "../bench/results.mjs";
const { encode } = createRequire(process.env.TOKENIZER_DIR + "/")("gpt-tokenizer/encoding/o200k_base");

const { TARGET, HADRON_API_KEY: KEY, SLUG, BENCH_OUT, BENCH_VERSION } = process.env;
const startedAt = new Date();
const REVISION = "2026-07-28";
const TARGETS = { reader: 350, definitions: 1000, responses: 1500, loop: 2500, response: 2000, all: 2200, resume: 800, calls: 25, brief: 800, benchmarks: 40 };
const tokens = (text) => encode(text).length;

async function rest(method, path, body) {
  const res = await fetch(`${TARGET}/api/v1/projects/${SLUG}${path}`, {
    method,
    headers: { "X-API-Key": KEY, "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
  });
  const answer = await res.json();
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${JSON.stringify(answer)}`);
  return answer.data;
}

async function mcp(method, params = {}, key = KEY) {
  const res = await fetch(`${TARGET}/mcp`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${key}`,
      "Content-Type": "application/json",
      Accept: "application/json, text/event-stream",
      "MCP-Protocol-Version": REVISION,
      "Mcp-Method": method,
      ...(params.name && { "Mcp-Name": params.name }),
    },
    body: JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method,
      params: {
        ...params,
        _meta: {
          "io.modelcontextprotocol/protocolVersion": REVISION,
          "io.modelcontextprotocol/clientInfo": { name: "measure", version: "1" },
          "io.modelcontextprotocol/clientCapabilities": {},
        },
      },
    }),
  });
  const answer = await res.json();
  if (answer.error) throw new Error(`${method}: ${JSON.stringify(answer.error)}`);
  return answer.result;
}

async function call(name, args = {}, key = KEY) {
  const result = await mcp("tools/call", { name, arguments: args }, key);
  const text = result.content.map((c) => c.text).join("\n");
  if (result.isError) throw new Error(`${name} was refused: ${text}`);
  return text;
}

const prose = (n) =>
  Array.from({ length: n }, (_, i) => `Sentence ${i} says how the retry queue handles a message that fails, and why.`).join(" ");

async function seed() {
  for (let i = 0; i < 12; i++) {
    await rest("POST", "/memories", { body: `Convention ${i}: ${prose(4)}`, author: "seed" });
  }
  const spec = await rest("POST", "/specs", {
    title: "Retry queue",
    author: "seed",
    description: Array.from({ length: 12 }, (_, i) => `## Part ${i + 1}\n\n${prose(i === 11 ? 200 : 45)}`).join("\n\n"),
  });
  const ticket = (over) => rest("POST", "/tickets", { ticket_type: "feature", description: prose(10), status: "ready", ...over });
  const work = await ticket({
    title: "Retry failed deliveries with a growing delay",
    priority: "high",
    spec_id: spec.id,
    labels: ["queue"],
    description: `A delivery that fails is dropped today.\n\n${prose(9)}\n\n- Keep the order within one receiver.\n- Do not retry a refusal.`,
    acceptance_criteria: [
      "A failed delivery is tried again after 1, 2, 4 and 8 minutes, then given up",
      "A receiver that refuses a message is not sent it again",
      "Messages for one receiver arrive in the order they were sent",
      "The queue page shows how often each message was tried",
    ].map((description, i) => ({ id: `ac-${i + 1}`, description })),
  });
  await rest("POST", "/decisions", { key: "Q-1", question: "How many tries before a delivery is given up?", ticket_id: work.display_id, chosen: "Four", decided_by: "The owner" });
  await rest("POST", "/decisions", { key: "Q-2", question: "Is a given-up message shown to the sender, or only on the queue page?", spec_id: spec.id });
  const rest_ = [];
  for (let i = 0; i < 12; i++) rest_.push(await ticket({ title: `Queue follow-up ${i}: handle one more case of a failing receiver`, priority: "medium" }));
  await rest("POST", `/tickets/${rest_[0].display_id}/dependencies`, { blocked_by: [work.display_id] });
  for (const [i, agent] of [[1, "agent-a"], [2, "agent-b"], [3, "agent-c"]]) {
    await rest("POST", `/tickets/${rest_[i].display_id}/claim`, { agent_id: agent, agent_provider: "seed" });
  }
  const lane = await rest("POST", "/lanes", { name: "Reliable delivery", goal: "No message is lost without someone knowing" });
  const wave = await rest("POST", `/lanes/${lane.display_id}/waves`, { name: "Retries" });
  await rest("PUT", `/waves/${wave.display_id}/tickets`, { tickets: [work.display_id, rest_[1].display_id, rest_[2].display_id], reason: "The plan" });
  for (let i = 0; i < 60; i++) await ticket({ title: `Backlog item ${i}: ${prose(2)}`, status: "backlog", priority: "low" });
  return { spec: spec.display_id, lane: lane.display_id, task: work.display_id };
}

// Runs a lane of two tasks to its gate, each task by an agent of its own, and reads back over REST
// that it got there. Returns the definitions of a coordinator's key, the calls it took and what it
// costs to resume a lane: this one half-way, and one of two waves and five tasks in full swing.
async function runLane() {
  // Merged is done, as with the GitHub sync job: the event of a merge closes its task.
  await rest("PATCH", "", { settings: { merged_means_done: true } });
  const lead = (await rest("POST", "/keys", { name: "lead", agent_id: "lead", tool_set: "coordinator" })).api_key;
  const all = tokens(JSON.stringify((await mcp("tools/list", {}, lead)).tools));
  const task = async (title) =>
    (await rest("POST", "/tickets", { title, description: prose(10), ticket_type: "feature", status: "ready", acceptance_criteria: [{ id: "ac-1", description: "It works" }] })).display_id;
  let calls = 0;
  const step = (name, args) => (calls++, call(name, args, lead));
  const reference = (text) => text.split(/\s/, 1)[0];
  const resume = async (lane) => tokens(await call("hadron_brief", { lane }, lead));

  const tasks = [await task("Show the queue"), await task("Pause the queue")];
  await step("hadron_brief");
  const lane = reference(await step("hadron_lane", { name: "Queue page", goal: prose(3), status: "active", next: "Start both tasks", waves: [{ name: "Page", tasks }] }));
  const wave = `${lane}-W1`;
  await step("hadron_wave", { wave, status: "active" });
  const runs = [];
  for (const [i, id] of tasks.entries()) {
    runs.push(reference(await step("hadron_run", { task: id, role: "implementer", label: `Agent ${i + 1}`, model: "a-model" })));
    await step("hadron_take", { task: id, agent: `agent-${i + 1}` });
    await step("hadron_report", { task: id, message: "Built and tested; the pull request is open.", event: { type: "pr_opened", pr_number: 20 + i, pr_url: `https://example.com/pull/${20 + i}` } });
  }
  const halfway = await resume(lane);
  for (const [i, id] of tasks.entries()) {
    await step("hadron_complete", { task: id, summary: "Works.", evidence: ["12 tests pass"], criteria: [{ id: "ac-1", passed: true, notes: "A test" }] });
    await step("hadron_run", { run: runs[i], tokens_in: 90000, tokens_out: 8000, status: "succeeded", outcome: "Merged" });
    await step("hadron_report", { task: id, event: { type: "merged", pr_number: 20 + i, commit_sha: "abc1234" } });
  }
  await step("hadron_wave", { wave, status: "merged", deploy: { environment: "production", version: "1.2.0" } });
  await step("hadron_wave", { wave, status: "closed", deploy: { status: "succeeded", checks_passed: 6, checks_failed: 0 } });
  await step("hadron_gate", { lane, title: "The queue page works", add: [{ text: "Tried in a browser" }], done: [1], submit: `# Evidence\n\n${prose(5)}` });
  const ended = await rest("GET", `/lanes/${lane}`);
  if (ended.status !== "at_gate" || ended.waves[0].status !== "closed" || ended.gates[0].status !== "submitted") {
    throw new Error(`the lane did not reach its gate: ${JSON.stringify(ended)}`);
  }

  const busy = [];
  for (let i = 0; i < 5; i++) busy.push(await task(`Move part ${i} of the retry queue to the new store without losing a message`));
  const big = reference(await call("hadron_lane", { name: "Reliable delivery, phase two", goal: prose(8), status: "active", next: prose(4),
    waves: [{ name: "Store and move", tasks: busy.slice(0, 3) }, { name: "Remove the old store", tasks: busy.slice(3) }] }, lead));
  await call("hadron_wave", { wave: `${big}-W1`, status: "active" }, lead);
  for (const id of busy.slice(0, 3)) await call("hadron_run", { task: id, role: "implementer", label: "Moves one part of the queue", model: "a-model" }, lead);
  await call("hadron_decision", { key: "Q-9", question: prose(2), about: big, options: ["Yes", "No"] }, lead);
  return { all, calls, resume: Math.max(halfway, await resume(big)) };
}

// What the tools of a read-only key cost, and that they are the three that read.
async function readOnlyKey() {
  const key = (await rest("POST", "/keys", { name: "reader", access: "viewer" })).api_key;
  const { tools } = await mcp("tools/list", {}, key);
  const names = tools.map((t) => t.name).sort().join(" ");
  if (names !== "hadron_brief hadron_find hadron_read") throw new Error(`a read-only key sees ${names}`);
  return tokens(JSON.stringify(tools));
}

// What the brief and the notes cost in a project with coordinator's notes, ten of them pinned.
async function notesOn() {
  await rest("PATCH", "", { settings: { coordinator_notes: true } });
  const list = await rest("GET", "/memories?limit=10");
  for (const [i, { display_id: id }] of list.entries()) {
    await rest("PATCH", `/memories/${id}`, { version: 1, as_coordinator: true, title: `How the retry queue treats a message that fails, part ${i + 1}` });
    await rest("POST", `/memories/${id}/pin`, { as_coordinator: true });
  }
  const text = await call("hadron_brief");
  for (const { display_id: id } of list) if (!text.includes(id)) throw new Error(`the brief lacks the pinned note ${id}`);
  const others = [await call("hadron_find", { in: "notes" }), await call("hadron_read", { ref: list[0].display_id })];
  return { brief: tokens(text), largest: Math.max(...others.map(tokens)) };
}

// What the brief says of a project whose results are due and whose benchmarks are flagged, and what
// it costs to read one of them.
async function benchmarksOn() {
  for (let b = 0; b < 12; b++) {
    await rest("POST", "/benchmarks", { key: `size-${b}`, name: `Size of page ${b}`, area: "Pages", unit: "KB", better: "lower", kind: "exact", how: "npm run size", target: 120, reason: prose(1) });
  }
  for (let run = 1; run <= 12; run++) {
    await rest("POST", "/benchmark-runs", {
      run_key: `run-${run}`, environment: "production", version: "abc1234def", measured_at: `2026-01-${String(run + 10)}T09:00:00Z`,
      results: Array.from({ length: 12 }, (_, b) => ({ key: `size-${b}`, method: 1, first: { value: run < 12 ? 100 : 130 }, data_size: { count: 1151, of: "tickets" } })),
    });
  }
  const text = await call("hadron_brief");
  const said = text.split("\n").filter((row) => row.startsWith("Benchmarks: "));
  if (said.length !== 1 || !/due/.test(said[0]) || !/12 flagged/.test(said[0])) throw new Error(`the brief says of benchmarks: ${said}`);
  const { items } = await rest("GET", "/benchmarks?per_page=1");
  return { line: tokens(said[0]), read: tokens(await call("hadron_read", { ref: items[0].display_id })) };
}

const rows = [];
const record = (name, text) => rows.push([name, tokens(text)]) && text;

const seeded = process.argv.includes("--seed") ? await seed() : null;
const definitions = tokens(JSON.stringify((await mcp("tools/list")).tools));
const reader = seeded && (await readOnlyKey());

record("hadron_brief", await call("hadron_brief"));
const taken = record("hadron_take", await call("hadron_take"));
const task = taken.split(/\s/, 1)[0];
if (seeded && task !== seeded.task) throw new Error(`hadron_take gave ${task}, expected ${seeded.task}`);
record("hadron_report, a message", await call("hadron_report", { task, message: "The delay grows and is stored with the message; the order within a receiver is next." }));
record("hadron_report, an event", await call("hadron_report", { task, event: { type: "pr_opened", pr_number: 7, pr_url: "https://example.com/pull/7" } }));
record("hadron_report, criteria and cost", await call("hadron_report", {
  task,
  message: "Measured on a queue of 1,000 messages.",
  ...(seeded && { criteria: [1, 2, 3, 4].map((n) => ({ id: `ac-${n}`, passed: true, notes: "Covered by a test" })) }),
  cost: { tokens_in: 90000, tokens_out: 8000 },
}));
record("hadron_complete", await call("hadron_complete", {
  task,
  summary: "Failed deliveries are tried again with a growing delay.",
  evidence: ["https://example.com/pull/7", "| Case | Result |\n|---|---|\n| 1,000 failing messages | none lost |"],
}));
const responses = rows.reduce((sum, [, n]) => sum + n, 0);

// The loop did what it says: read back over REST, not through the tools.
const done = await rest("GET", `/tickets/${task}`);
if (done.status !== "in_review" || done.evidence?.length !== 2 || !done.completion_summary || (seeded && done.criteria_results?.length !== 4) || !done.cost) {
  throw new Error(`the task was not completed as reported: ${JSON.stringify(done)}`);
}

let largest = Math.max(...rows.map(([, n]) => n));
if (seeded) {
  for (const [name, args] of [
    ["hadron_find", {}],
    ["hadron_find", { in: "notes" }],
    ["hadron_find", { text: "failing receiver" }],
    ["hadron_read", { ref: seeded.spec }],
    ["hadron_read", { ref: seeded.spec, part: "1" }],
    ["hadron_read", { ref: seeded.spec, part: "12" }],
    ["hadron_read", { ref: seeded.lane }],
    ["hadron_read", { ref: task }],
    ["hadron_read", { ref: task, part: "log" }],
  ]) {
    const size = tokens(await call(name, args));
    console.log(`  ${name} ${JSON.stringify(args)}: ${size}`);
    largest = Math.max(largest, size);
  }
}

const lane = seeded && (await runLane());
const benchmarks = seeded && (await benchmarksOn());
const noted = seeded && (await notesOn());
if (noted) largest = Math.max(largest, noted.largest, benchmarks.read);
if (benchmarks) console.log(`  hadron_read of a benchmark: ${benchmarks.read}`);
for (const [name, n] of rows) console.log(`  ${name}: ${n}`);
let failed = false;
for (const [name, measured, target] of [
  ["Tool definitions, worker key", definitions, TARGETS.definitions],
  ["Work loop responses", responses, TARGETS.responses],
  ["Work loop in total", definitions + responses, TARGETS.loop],
  ["Largest response", largest, TARGETS.response],
  ...(seeded ? [["Tool definitions, reader key", reader, TARGETS.reader]] : []),
  ...(lane
    ? [
        ["Tool definitions, coordinator key", lane.all, TARGETS.all],
        ["Resuming a lane", lane.resume, TARGETS.resume],
        ["Calls to run a lane of two tasks", lane.calls, TARGETS.calls],
        ["The brief with ten pinned notes", noted.brief, TARGETS.brief],
        ["The brief's line about benchmarks", benchmarks.line, TARGETS.benchmarks],
      ]
    : []),
]) {
  const over = measured > target;
  failed ||= over;
  console.log(`${over ? "OVER" : "ok  "}  ${name}: ${measured} (target ${target})`);
}
// Only for the project this script fills: in another the figure depends on the task that was next.
if (BENCH_OUT && seeded) {
  const { key, method } = ownBenchmarks.find((b) => b.key === "mcp-ticket-tokens");
  const results = [{ key, method, first: { value: definitions + responses, samples: 1 } }];
  writeFileSync(BENCH_OUT, `${JSON.stringify(run({ at: startedAt, environment: "ci", version: BENCH_VERSION || "unknown", results }), null, 2)}\n`);
}
process.exit(failed ? 1 : 0);
