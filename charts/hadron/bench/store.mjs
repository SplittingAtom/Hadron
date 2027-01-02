// Keeps results.json in the cluster: one ConfigMap for each run, which needs no running pod to be
// read and stays until somebody removes it. It runs in the CronJob's pod beside measure.mjs, in a
// container of its own: this one has the Kubernetes token and no way to Hadron's key, the other the
// reverse. The token may create ConfigMaps and nothing else. collect.sh reads them.
//
// It starts with measure.mjs and not after it, so that a run that is killed or stopped leaves what it
// had measured.
import { readFileSync, statSync } from "node:fs";
import https from "node:https";
import { isCommand } from "./read.mjs";

const ACCOUNT = process.env.STORE_ACCOUNT || "/var/run/secrets/kubernetes.io/serviceaccount";
const TRIES = 5;
export const ANSWER_MS = 20_000; // the most one try takes

export function configMap(text, { prefix, instance }) {
  const { run_key } = JSON.parse(text);
  return {
    apiVersion: "v1",
    kind: "ConfigMap",
    metadata: {
      name: `${prefix}-${run_key}`,
      labels: { "app.kubernetes.io/name": "hadron", "app.kubernetes.io/instance": instance, "app.kubernetes.io/component": "bench-results" },
    },
    immutable: true, // a stored run is not changed
    data: { "results.json": text },
  };
}

// Together the tries and the waits take less than the time the pod has to stop
// (terminationGracePeriodSeconds in the chart). The same run again is not an error: its name is its id, so 409 means that it is kept.
export async function store(body, { send, tries = TRIES, wait = (ms) => new Promise((done) => setTimeout(done, ms)) }) {
  for (let i = 1; ; i++) {
    const status = await send(JSON.stringify(body)).catch((err) => err.code ?? err.name);
    if (status === 201 || status === 409) return body.metadata.name;
    if (i === tries || (status >= 400 && status < 500 && status !== 429)) throw new Error(`the results were not stored: ${status}`);
    await wait(i * 5000);
  }
}

// Waits until the run has ended: `file` says so, or nobody wrote it for `quiet` milliseconds, or this
// process is told to stop, as when the Job's deadline has passed.
export async function runEnded(file, { stop, quiet = 120_000, every = 1000 }) {
  let last = Date.now();
  while (!stop.aborted) {
    try {
      if (readFileSync(file, "utf8") === "ended") return "ended";
      last = statSync(file).mtimeMs;
    } catch {
      // Not there yet.
    }
    if (Date.now() - last > quiet) return "silent";
    await new Promise((done) => setTimeout(done, every));
  }
  return "stopped";
}

function toKubernetes(body) {
  const { KUBERNETES_SERVICE_HOST: host, KUBERNETES_SERVICE_PORT: port } = process.env;
  const read = (name) => readFileSync(`${ACCOUNT}/${name}`, "utf8").trim();
  return new Promise((done, failed) => {
    const req = https.request(
      {
        host, port, method: "POST", path: `/api/v1/namespaces/${read("namespace")}/configmaps`, ca: read("ca.crt"), signal: AbortSignal.timeout(ANSWER_MS),
        headers: { Authorization: `Bearer ${read("token")}`, "Content-Type": "application/json", "Content-Length": Buffer.byteLength(body) },
      },
      (res) => res.resume().on("end", () => done(res.statusCode)).on("error", failed),
    );
    req.on("error", failed);
    req.end(body);
  });
}

if (isCommand(import.meta)) {
  const { BENCH_OUT, BENCH_ALIVE, STORE_PREFIX, STORE_INSTANCE } = process.env;
  const stop = new AbortController();
  process.on("SIGTERM", () => stop.abort());
  console.log(`the run: ${await runEnded(BENCH_ALIVE, { stop: stop.signal })}`);
  const body = configMap(readFileSync(BENCH_OUT, "utf8"), { prefix: STORE_PREFIX, instance: STORE_INSTANCE });
  console.log(`kept as ConfigMap ${await store(body, { send: toKubernetes })}`);
}
