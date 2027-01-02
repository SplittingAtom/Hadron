import assert from "node:assert/strict";
import { test } from "node:test";
import { configMap, store } from "./store.mjs";

const text = JSON.stringify({ run_key: "20270102t030405z-0a1b2c3d", results: [] });
const body = configMap(text, { prefix: "hadron-bench", instance: "hadron" });
const sending = (...answers) => {
  const sent = [];
  return { sent, send: async (b) => (sent.push(b), typeof answers[0] === "number" ? answers.shift() : Promise.reject(answers.shift())) };
};
const wait = async () => {};

test("a run is a ConfigMap of its own, named by its id, that cannot be changed", () => {
  assert.equal(body.metadata.name, "hadron-bench-20270102t030405z-0a1b2c3d");
  assert.equal(body.immutable, true);
  assert.equal(body.data["results.json"], text);
});

test("it is sent again when Kubernetes does not answer, and the same run twice is one", async () => {
  const again = sending(Object.assign(new Error(), { code: "ECONNRESET" }), 503, 409);
  assert.equal(await store(body, { send: again.send, wait }), body.metadata.name);
  assert.equal(again.sent.length, 3);
});

test("a refusal is an error at once, and so is no answer in five tries", async () => {
  const refused = sending(403, 201);
  await assert.rejects(store(body, { send: refused.send, wait }), /403/);
  assert.equal(refused.sent.length, 1);
  const down = sending(500, 500, 500, 500, 500, 201);
  await assert.rejects(store(body, { send: down.send, wait }), /500/);
  assert.equal(down.sent.length, 5);
});
