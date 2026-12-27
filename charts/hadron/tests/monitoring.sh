#!/bin/sh
# Check the monitoring resources the chart ships: the Grafana dashboard
# (dashboards/hadron-lanes.json) and the alert rules (rules/hadron-alerts.yaml).
#
#   - the dashboard is valid JSON, uses only panels that are part of Grafana, takes its data
#     source from a variable, and every panel says what it shows;
#   - every panel's expression is valid PromQL, and none adds a series up across pods or
#     takes a rate of the two cost counters;
#   - the rules pass `promtool check rules` and the unit tests in alerts_test.yaml;
#   - the chart renders both without changing them: the ConfigMap holds the dashboard byte
#     for byte, and the PrometheusRule's spec is still a valid rule file.
#
# Needs helm, python3, and promtool or Docker (promtool then runs from the Prometheus image).
# Run from the repo root: sh charts/hadron/tests/monitoring.sh
set -eu

CHART=charts/hadron
PROM_IMAGE=${PROM_IMAGE:-prom/prometheus:v3.5.0}
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
chmod 755 "$OUT"
fail() { echo "FAIL: $*" >&2; exit 1; }
# Helm versions differ in the blank lines they leave at the end of a document.
trim_end() { sed -e :a -e '/^\n*$/{$d;N;ba' -e '}'; }

# promtool <args>: paths are given relative to the repo root or to $OUT, as /work and /out.
if command -v promtool > /dev/null 2>&1; then
	WORK=$(pwd)
	promtool_run() { promtool "$@"; }
	W=$WORK; O=$OUT
else
	promtool_run() {
		docker run --rm -v "$(pwd)/$CHART:/work/$CHART:ro" -v "$OUT:/out:ro" -w /work \
			--entrypoint promtool "$PROM_IMAGE" "$@"
	}
	W=/work; O=/out
fi

# --- The dashboard ----------------------------------------------------------------------------
python3 - "$CHART/dashboards/hadron-lanes.json" "$OUT/panels.rules.yaml" <<'PY' || fail "the dashboard"
import json, re, sys

CORE = {"row", "stat", "timeseries", "table", "bargauge", "state-timeline", "gauge", "barchart", "text"}
dash = json.load(open(sys.argv[1]))
errors = []
variables = {v["name"]: v for v in dash["templating"]["list"]}
for name in ("datasource", "project", "lane"):
    if name not in variables:
        errors.append(f"no ${name} variable")
if variables.get("datasource", {}).get("type") != "datasource":
    errors.append("the datasource variable is not of type datasource")

def uses_variable(ds):
    return isinstance(ds, dict) and ds.get("uid") == "${datasource}"

rules, ids = [], set()
for p in dash["panels"]:
    title = p.get("title", "?")
    if p["id"] in ids:
        errors.append(f"{title}: panel id {p['id']} is used twice")
    ids.add(p["id"])
    if p["type"] not in CORE:
        errors.append(f"{title}: panel type {p['type']} is not one of Grafana's own")
    if p["type"] == "row":
        continue
    if not p.get("description", "").strip():
        errors.append(f"{title}: no description")
    if not uses_variable(p.get("datasource")):
        errors.append(f"{title}: the panel's data source is not the datasource variable")
    if not p.get("fieldConfig", {}).get("defaults", {}).get("unit"):
        errors.append(f"{title}: no unit")
    if not p.get("targets"):
        errors.append(f"{title}: no query")
    for t in p.get("targets", []):
        expr = t["expr"]
        if not uses_variable(t.get("datasource")):
            errors.append(f"{title}: a query's data source is not the datasource variable")
        if 'project=~"$project"' not in expr:
            errors.append(f"{title}: a query does not filter by the project variable")
        # Each series arrives once per pod: the innermost aggregation over a Hadron series
        # must not be a sum (or a count or an average, which are also wrong or pointless).
        if re.search(r"\b(sum|count|avg)\s*(by\s*\([^)]*\)|without\s*\([^)]*\))?\s*\(\s*hadron_", expr):
            errors.append(f"{title}: adds a Hadron series up across pods; take max by (...) first")
        if re.search(r"\b(rate|irate|increase|delta)\s*\(\s*hadron_agent_run_(tokens|dollars)_total", expr):
            errors.append(f"{title}: takes a rate of a cost counter, which a correction can lower")
        # Grafana's variables, as PromQL sees them once Grafana has filled them in.
        promql = (expr.replace("$project", ".*").replace("$lane", ".*")
                      .replace("$__rate_interval", "5m").replace("$__interval", "1m").replace("$__range", "1h"))
        if re.search(r"\$[A-Za-z_{]", promql):
            errors.append(f"{title}: a variable this check does not know: {promql}")
        rules.append({"record": f"panel:{p['id']}:{t['refId'].lower()}", "expr": promql})

if errors:
    print("\n".join(errors), file=sys.stderr)
    sys.exit(1)
# JSON is YAML: a rule file with one recording rule per panel query, for promtool to parse.
json.dump({"groups": [{"name": "dashboard-panels", "rules": rules}]}, open(sys.argv[2], "w"), indent=1)
print(f"dashboard: {len(ids)} panels, {len(rules)} queries")
PY
promtool_run check rules "$O/panels.rules.yaml" > "$OUT/panels.log" 2>&1 \
	|| { cat "$OUT/panels.log" >&2; fail "a panel's expression is not valid PromQL"; }

# --- The rules --------------------------------------------------------------------------------
promtool_run check rules "$W/$CHART/rules/hadron-alerts.yaml" > "$OUT/rules.log" 2>&1 \
	|| { cat "$OUT/rules.log" >&2; fail "promtool check rules"; }
promtool_run test rules "$W/$CHART/tests/alerts_test.yaml" > "$OUT/test.log" 2>&1 \
	|| { cat "$OUT/test.log" >&2; fail "promtool test rules"; }
for want in HadronLaneStale HadronAgentRunOverdue HadronAgentsOverCap HadronGateAwaitingOwner \
	HadronDecisionsOpen HadronMetricsDown HadronMetricsScrapeFailing; do
	grep -q "alert: $want\$" "$CHART/rules/hadron-alerts.yaml" || fail "the rules have no alert $want"
	grep -q "alertname: $want\$" "$CHART/tests/alerts_test.yaml" || fail "alert $want has no unit test"
done
if grep -n -E '^\s*expr:.*hadron_agent_run_(tokens|dollars)_total' "$CHART/rules/hadron-alerts.yaml"; then
	fail "a rule reads a cost counter, which a correction can lower"
fi

# --- As the chart renders them ----------------------------------------------------------------
BASE="-f $CHART/examples/external.yaml"
helm template hadron "$CHART" --namespace hadron $BASE --set metrics.dashboard.enabled=true \
	--show-only templates/dashboard.yaml > "$OUT/dashboard.yaml"
# The ConfigMap's one data key is a block scalar indented by four spaces.
sed -n '/^  hadron-lanes.json: |-$/,$p' "$OUT/dashboard.yaml" | sed '1d; s/^    //' | trim_end > "$OUT/rendered.json"
cmp -s "$OUT/rendered.json" "$CHART/dashboards/hadron-lanes.json" \
	|| fail "the ConfigMap does not hold the dashboard as it is in dashboards/hadron-lanes.json"

helm template mine "$CHART" --namespace tickets $BASE --set metrics.prometheusRule.enabled=true \
	--show-only templates/prometheusrule.yaml > "$OUT/rule.yaml"
# Under `spec:` is the rule file, indented by two spaces.
sed -n '/^spec:$/,$p' "$OUT/rule.yaml" | sed '1d; s/^  //' | trim_end > "$OUT/rendered.rules.yaml"
promtool_run check rules "$O/rendered.rules.yaml" > "$OUT/rendered.log" 2>&1 \
	|| { cat "$OUT/rendered.log" >&2; fail "the rendered PrometheusRule's spec is not a valid rule file"; }
# All that differs from the file is the scrape job: the release's Service and namespace.
sed 's/job="mine-hadron", namespace="tickets"/job="hadron"/' "$OUT/rendered.rules.yaml" > "$OUT/back.rules.yaml"
grep -c 'job="mine-hadron", namespace="tickets"' "$OUT/rendered.rules.yaml" | grep -q '^2$' \
	|| fail "the rendered rules do not name the release's scrape job in the two scrape rules"
cmp -s "$OUT/back.rules.yaml" "$CHART/rules/hadron-alerts.yaml" \
	|| fail "the PrometheusRule's spec differs from rules/hadron-alerts.yaml in more than the job"

echo "chart: dashboard and alert rule checks passed"
