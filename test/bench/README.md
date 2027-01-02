# Hadron's benchmarks

`benchmarks.json` defines nine numbers that show whether Hadron gets slower or larger. `measure.mjs`
measures eight of them against a running Hadron with its real data. The ninth, the tokens of one
ticket over MCP, needs a server it may write to, so CI measures it on one of its own.

| Key | What is measured |
|---|---|
| `board-ready` | A first visit to the board in headless Chrome, until its cards are drawn |
| `ticket-ready` | A first visit to a ticket's page, until its title and description are drawn |
| `main-script-size` | The bytes sent for the main script, compressed. Measured once in a run |
| `ticket-read` | One ticket over the API |
| `ticket-list-200` | 200 tickets over the API |
| `analytics` | The project's analytics over the API |
| `reads-40-by-8` | The 40 oldest tickets, read 8 at a time |
| `session-briefing` | `GET /ignite` |
| `mcp-ticket-tokens` | Tool definitions and answers for one ticket from briefing to completion (`test/mcp/measure.sh`) |

A time is the median of 20 requests, or of 10 for a page and for the 40 reads, after one that does not
count. A first visit has nothing cached, in a window of 1440 by 900.

## Measure

Needs Node 22 and Chrome, named by `CHROME` when it is not `google-chrome`, and no package.

```bash
BENCH_URL=https://hadron.example.com BENCH_PROJECT=demo node test/bench/measure.mjs
```

| Setting | |
|---|---|
| `BENCH_URL`, `BENCH_PROJECT` | Required: the address of a Hadron and the slug of a project |
| `BENCH_KEY` | A read-only API key of the project, where reads need one |
| `BENCH_TICKET` | The ticket that is read and opened, such as `DMO-12`. Default: the project's oldest. Another ticket is another measurement, so keep the one you choose |
| `BENCH_PAUSE_MINUTES` | Between the two measurements. Default: 30 |
| `BENCH_ENVIRONMENT` | The name the results are compared under. Default: `production` |
| `BENCH_OUT` | The file to write. Default: `results.json` |

- Everything is measured twice. Each measurement takes at most 10 minutes and has at most 8 requests
  open at a time.
- What cannot be measured is written as an error with the reason, and the rest goes on. So is what is
  left when the 10 minutes are used up, and a list or the 40 reads in a project with too few tickets:
  it takes 200. The command fails only when there is nothing to write, because the server does not say
  its version.
- The file is written after every benchmark. A run that is stopped leaves what it measured; what it has
  measured only once is an error that says the figure.
- The version is read before and after every benchmark. If it changes, what was measured on two
  versions, or on another one than the run is for, is an error: start the run again.
- The results hold no address, slug, ticket or title.
- Where sign-in is required, the two pages cannot be measured: they open only for a signed-in person,
  and a key does not make one. The API benchmarks work with a key.

## It only reads

- `read.mjs` has one rule: a GET or a HEAD, to the Hadron that is measured, and not under `/auth/`.
- The API client takes no method. It sends GETs.
- In the browser, every request of every page, frame and worker stops at the script before it leaves,
  and is failed unless it passes the same rule. The pages have no WebSocket.
- `read-only.test.mjs` opens a page that tries to write in every way a page has, and checks at the
  server that nothing but GETs arrived. CI runs it.

Use a read-only key all the same. Hadron itself notes when a key was last used.

## On a cluster

`bench.enabled` in the chart (values: [README](../../README.md#benchmarks)) creates the CronJob
`hadron-bench`, or `<release>-hadron-bench`. It runs once a week. Start it after a deployment too:

```bash
# Of several deployments close together only the last is measured: drop a run that has not finished.
# What it had measured is kept, with an error for the rest.
kubectl -n <namespace> delete job -l app.kubernetes.io/component=bench --field-selector status.successful=0
kubectl -n <namespace> create job --from=cronjob/hadron-bench "hadron-bench-$(date +%s)"
```

A run takes about 35 minutes. Only one runs at a time in the whole cluster: its pod stays pending while
another pod with the label `benchmark-run: "true"` runs in any namespace. Give the benchmark job of
another project that label and the same `podAntiAffinity`, and they take turns.

A benchmark pod that never ends, on a node that was lost or from a job without a deadline, holds up
every other one. So the job of every project needs an `activeDeadlineSeconds`, as this one has. To see
who has the turn: `kubectl get pods -A -l benchmark-run=true`. A pod on a lost node may have to be
removed by hand, with `kubectl delete pod --force`.

Each run is kept as a ConfigMap of about 3 KB, which is read without a running pod. Nothing removes
it: not the Job's end, an upgrade or `helm uninstall`. A run that is killed or reaches the Job's
deadline is kept too, as far as it came; not one whose node is lost. The container that measures has no
Kubernetes token. The one that keeps the results has no Hadron key, and its account may create
ConfigMaps in the namespace and do nothing else.

Collect with your own `kubectl` access, which needs `get` and `list` on ConfigMaps:

```bash
sh test/bench/collect.sh ~/hadron-bench -n <namespace>   # save them, and name the new ones
hadron bench send ~/hadron-bench/<run>.json              # a run sent twice is stored once
```

To remove the ones older than you need: `kubectl -n <namespace> delete configmap <name>`. Keep them
for at least 90 days.

The ninth is the artifact `bench-mcp-tokens` of a CI run on `main`, kept for 90 days, under the
environment `ci`: `gh run download <run id> -n bench-mcp-tokens`.

## Change a benchmark

Raise its `method` in `benchmarks.json` when the script, the ticket or the image makes it measure
something else. Its results are then compared with a new baseline. After changing a file that the chart
ships, run `make bench-chart`.
