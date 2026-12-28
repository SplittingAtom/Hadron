// Measures what Hadron's MCP server costs an agent, in tokens, and fails when a target of
// Specs/Hadron-MCP-server.md ("Target") is exceeded.
//
//   TARGET=<url> HADRON_API_KEY=<key> SLUG=<project> node measure.mjs [--seed]
//
// It lists the tools a worker key sees and works one task through /mcp: brief, take, three
// reports, complete. With --seed it first fills the project over REST, with a task of ordinary
// size and enough around it that nothing is short for want of content, and afterwards asks for
// the largest results it can. Without --seed it takes the next ready task of the project it is
// given and completes it.
//
// Tokens are counted with the o200k_base encoding, as the targets were.
import { createRequire } from "node:module";
const { encode } = createRequire(process.env.TOKENIZER_DIR + "/")("gpt-tokenizer/encoding/o200k_base");

const { TARGET, HADRON_API_KEY: KEY, SLUG } = process.env;
const REVISION = "2026-07-28";
const TARGETS = { definitions: 1000, responses: 1500, loop: 2500, response: 2000 };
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

async function mcp(method, params = {}) {
  const res = await fetch(`${TARGET}/mcp`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${KEY}`,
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

async function call(name, args = {}) {
  const result = await mcp("tools/call", { name, arguments: args });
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

const rows = [];
const record = (name, text) => rows.push([name, tokens(text)]) && text;

const seeded = process.argv.includes("--seed") ? await seed() : null;
const definitions = tokens(JSON.stringify((await mcp("tools/list")).tools));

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

for (const [name, n] of rows) console.log(`  ${name}: ${n}`);
let failed = false;
for (const [name, measured, target] of [
  ["Tool definitions, worker key", definitions, TARGETS.definitions],
  ["Work loop responses", responses, TARGETS.responses],
  ["Work loop in total", definitions + responses, TARGETS.loop],
  ["Largest response", largest, TARGETS.response],
]) {
  const over = measured > target;
  failed ||= over;
  console.log(`${over ? "OVER" : "ok  "}  ${name}: ${measured} (target ${target})`);
}
process.exit(failed ? 1 : 0);
