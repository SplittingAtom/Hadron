#!/bin/sh
# Lint the chart and render it in every supported shape, then check what the render must
# and must not contain. Needs only helm. Run from the repo root: sh charts/hadron/tests/render.sh
set -eu

CHART=charts/hadron
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

render() { # render <name> <helm template args...>
	name=$1; shift
	helm template hadron "$CHART" --namespace hadron "$@" > "$OUT/$name.yaml" 2> "$OUT/$name.err"
}
has()  { grep -q -- "$2" "$OUT/$1.yaml" || fail "$1: expected to find: $2"; }
lacks() { if grep -q -- "$2" "$OUT/$1.yaml"; then fail "$1: did not expect: $2"; fi; }
refuses() { # refuses <name> <expected message> <helm template args...>
	name=$1; want=$2; shift 2
	if render "$name" "$@"; then fail "$name: render succeeded, expected it to be refused"; fi
	grep -q -- "$want" "$OUT/$name.err" || { cat "$OUT/$name.err" >&2; fail "$name: refusal did not mention: $want"; }
}

for f in "$CHART"/examples/*.yaml; do
	helm lint --strict "$CHART" -f "$f" > /dev/null || { helm lint --strict "$CHART" -f "$f"; fail "lint with $f"; }
done

# The chart only ever migrates up. Reversing a migration destroys data and is an operator's
# command, never something a release does.
if grep -rnE 'migrate"?,? +"?down' "$CHART/templates" "$CHART/values.yaml"; then
	fail "the chart must never run hadron migrate down"
fi

# --- Bundled CloudNativePG database, first install -------------------------------------------
render cnpg -f "$CHART/examples/cnpg.yaml"
has cnpg 'kind: Cluster'
has cnpg 'name: hadron-pg-app'                 # DATABASE_URL comes from CloudNativePG's Secret
has cnpg 'name: hadron-migrate-initial'        # first install: an ordinary Job, not a hook
lacks cnpg 'helm.sh/hook'
has cnpg 'replicas: 2'
has cnpg 'kind: PodDisruptionBudget'
has cnpg 'cert-manager.io/cluster-issuer: "letsencrypt-prod"'
has cnpg 'traefik.ingress.kubernetes.io/router.entrypoints: websecure'
has cnpg 'secretName: hadron-tls'
has cnpg 'value: "https://hadron.example.com"' # the web UI's origin may write without a key
has cnpg 'path: /health'
has cnpg 'path: /ready'
has cnpg 'readOnlyRootFilesystem: true'
has cnpg 'runAsNonRoot: true'
has cnpg 'drop: \["ALL"\]'
has cnpg 'name: hadron-api'                    # NetworkPolicy for the API
has cnpg 'name: hadron-postgres'               # NetworkPolicy for the database
has cnpg '@sha256:'                            # the image is referenced by digest
# AUTO_MIGRATE is off, so replicas never race to migrate.
grep -A1 'name: AUTO_MIGRATE' "$OUT/cnpg.yaml" | grep -q 'value: "false"' || fail "cnpg: AUTO_MIGRATE is not false"
# Pods and the migrate Job wait for the database, and the startup probe allows for the wait.
[ "$(grep -c 'value: "600s"' "$OUT/cnpg.yaml")" -ge 2 ] || fail "cnpg: DB_CONNECT_TIMEOUT is not set on the pods and the migrate Job"
has cnpg 'failureThreshold: 330'
# A stopping pod drains before it shuts down, and is given the time to: drain 5s + shutdown
# timeout 10s + 5s of margin.
grep -A1 'name: SHUTDOWN_DRAIN' "$OUT/cnpg.yaml" | grep -q 'value: "5s"' || fail "cnpg: SHUTDOWN_DRAIN is not 5s"
grep -A1 'name: SHUTDOWN_TIMEOUT' "$OUT/cnpg.yaml" | grep -q 'value: "10s"' || fail "cnpg: SHUTDOWN_TIMEOUT is not 10s"
has cnpg 'terminationGracePeriodSeconds: 20$'
lacks cnpg 'preStop:'                          # the image has no shell to sleep in
# A rollout never takes a ready pod away before its replacement is ready.
has cnpg 'maxUnavailable: 0$'
has cnpg 'maxSurge: 1$'

# --- Bundled database, upgrade: migrations become a pre-upgrade hook --------------------------
render cnpg-upgrade -f "$CHART/examples/cnpg.yaml" --is-upgrade
has cnpg-upgrade 'helm.sh/hook: pre-upgrade'
has cnpg-upgrade 'name: hadron-migrate$'
lacks cnpg-upgrade 'hadron-migrate-initial'

# --- External database ------------------------------------------------------------------------
render external -f "$CHART/examples/external.yaml"
lacks external 'kind: Cluster'
lacks external 'name: hadron-postgres'
has external 'helm.sh/hook: pre-install,pre-upgrade'
has external 'name: hadron-db'
has external 'key: url'
has external 'secretName: hadron-example-com-tls'
lacks external 'cert-manager.io'

# --- Every credential comes from a Secret: no env var carries a literal secret ----------------
for name in cnpg external; do
	if grep -n -i -E 'postgres(ql)?://|password:|hdn_proj_' "$OUT/$name.yaml"; then
		fail "$name: the render contains what looks like a credential"
	fi
done

# --- Refused configurations ---------------------------------------------------------------------
BASE="--set ingress.host=hadron.example.com --set ingress.tls.issuer=letsencrypt-prod"
DIGEST="--set image.digest=sha256:0000000000000000000000000000000000000000000000000000000000000000"
refuses no-image 'image.digest is required' $BASE
refuses no-host 'ingress.host is required' $DIGEST --set ingress.tls.issuer=letsencrypt-prod
refuses no-tls 'HTTPS only' $DIGEST --set ingress.host=hadron.example.com
refuses two-tls 'only one of' $DIGEST $BASE --set ingress.tls.secretName=some-secret
refuses no-db-secret 'existingSecret is required' $DIGEST $BASE --set postgres.mode=external
refuses bad-mode 'postgres' $DIGEST $BASE --set postgres.mode=sqlite
refuses bad-digest 'digest' $BASE --set image.digest=latest
refuses unknown-key 'replicaCount' $DIGEST $BASE --set replicaCount=3
refuses negative-drain 'shutdownDrainSeconds' $DIGEST $BASE --set config.shutdownDrainSeconds=-1
refuses huge-drain 'shutdownDrainSeconds' $DIGEST $BASE --set config.shutdownDrainSeconds=301

# --- Options ----------------------------------------------------------------------------------
render one-replica -f "$CHART/examples/cnpg.yaml" --set replicas=1
lacks one-replica 'kind: PodDisruptionBudget'
lacks one-replica 'topologySpreadConstraints'
has one-replica 'maxUnavailable: 0$'            # one replica rolls the same way: new pod first
has one-replica 'maxSurge: 1$'

# The termination grace period follows the drain.
render long-drain -f "$CHART/examples/cnpg.yaml" --set config.shutdownDrainSeconds=30
grep -A1 'name: SHUTDOWN_DRAIN' "$OUT/long-drain.yaml" | grep -q 'value: "30s"' || fail "long-drain: SHUTDOWN_DRAIN is not 30s"
has long-drain 'terminationGracePeriodSeconds: 45$'
render no-drain -f "$CHART/examples/cnpg.yaml" --set config.shutdownDrainSeconds=0
grep -A1 'name: SHUTDOWN_DRAIN' "$OUT/no-drain.yaml" | grep -q 'value: "0s"' || fail "no-drain: SHUTDOWN_DRAIN is not 0s"
has no-drain 'terminationGracePeriodSeconds: 15$'

# The server is told the memory limit of its container.
grep -A5 'name: HADRON_MEMORY_LIMIT' "$OUT/no-drain.yaml" | grep -q 'resource: limits.memory' || fail "no-drain: HADRON_MEMORY_LIMIT is not the container's limit"

# How many API keys there may be.
render key-limits -f "$CHART/examples/cnpg.yaml" --set apiKeys.projectLimit=7
grep -A1 'name: HADRON_PROJECT_KEY_LIMIT' "$OUT/key-limits.yaml" | grep -q 'value: "7"' || fail "key-limits: HADRON_PROJECT_KEY_LIMIT is not 7"
grep -A1 'name: HADRON_PERSONAL_KEY_LIMIT' "$OUT/key-limits.yaml" | grep -q 'value: "10"' || fail "key-limits: HADRON_PERSONAL_KEY_LIMIT is not 10"

render no-netpol -f "$CHART/examples/cnpg.yaml" --set networkPolicy.enabled=false
lacks no-netpol 'kind: NetworkPolicy'

render clients -f "$CHART/examples/cnpg.yaml" --set 'networkPolicy.clientNamespaces={agents}'
has clients 'kubernetes.io/metadata.name: agents'

render tag -f "$CHART/examples/external.yaml" --set image.digest= --set image.tag=abc123
has tag 'image: ghcr.io/splittingatom/hadron:abc123'

# --- Backups and restore ------------------------------------------------------------------------
BACKUP="--set postgres.cnpg.backup.enabled=true --set postgres.cnpg.backup.objectStore.destinationPath=s3://backups/hadron \
	--set postgres.cnpg.backup.objectStore.endpointURL=https://s3.example.com --set postgres.cnpg.backup.objectStore.existingSecret=hadron-backup"
RESTORE="--set postgres.cnpg.recovery.enabled=true --set postgres.cnpg.recovery.objectStore.destinationPath=s3://backups/hadron \
	--set postgres.cnpg.recovery.objectStore.endpointURL=https://s3.example.com --set postgres.cnpg.recovery.objectStore.existingSecret=hadron-backup \
	--set postgres.cnpg.recovery.objectStore.serverName=hadron-pg"

render defaults $DIGEST $BASE
lacks defaults 'kind: ScheduledBackup'            # off by default
lacks defaults 'barmanObjectStore'
has cnpg 'kind: ScheduledBackup'                  # the example turns backups on

render backup $DIGEST $BASE $BACKUP
has backup 'kind: ScheduledBackup'
has backup 'schedule: "0 0 2 \* \* \*"'
has backup 'retentionPolicy: "30d"'
has backup 'destinationPath: "s3://backups/hadron"'
has backup 'serverName: "hadron-pg"'
has backup 'name: hadron-backup'                  # credentials by reference only
has backup 'initdb:'

render restore $DIGEST $BASE $RESTORE --set postgres.cnpg.recovery.targetTime=2026-01-31T12:00:00Z
has restore 'recovery:'
has restore 'source: restore-source'
has restore 'targetTime: "2026-01-31T12:00:00Z"'
lacks restore 'initdb:'
lacks restore 'kind: ScheduledBackup'

# Restoring with backups on must write to a new folder, never over the source.
render restore-backup $DIGEST $BASE $BACKUP $RESTORE --set postgres.cnpg.backup.objectStore.serverName=hadron-pg-2
has restore-backup 'serverName: "hadron-pg-2"'
has restore-backup 'serverName: "hadron-pg"$'
refuses restore-over-source 'write its backups over the backup it is restored from' $DIGEST $BASE $BACKUP $RESTORE
refuses backup-no-path 'destinationPath is required' $DIGEST $BASE --set postgres.cnpg.backup.enabled=true
refuses backup-no-secret 'existingSecret is required' $DIGEST $BASE --set postgres.cnpg.backup.enabled=true \
	--set postgres.cnpg.backup.objectStore.destinationPath=s3://backups/hadron
refuses restore-no-server 'serverName is required' $DIGEST $BASE --set postgres.cnpg.recovery.enabled=true \
	--set postgres.cnpg.recovery.objectStore.destinationPath=s3://backups/hadron

# --- Backups and restore through the Barman Cloud plugin ---------------------------------------
PLUGIN="--set postgres.cnpg.backup.method=plugin"
STORES=barmancloud.cnpg.io/v1/ObjectStore

# The default method is the in-tree one, and it renders nothing of the plugin's: upgrading a
# release that does not set the value changes nothing.
has backup 'barmanObjectStore:'
lacks backup 'kind: ObjectStore'
lacks backup 'plugins:'
lacks backup 'method: plugin'
render backup-explicit $DIGEST $BASE $BACKUP --set postgres.cnpg.backup.method=barmanObjectStore
cmp -s "$OUT/backup.yaml" "$OUT/backup-explicit.yaml" || fail "backup: the default method is not barmanObjectStore"

# count <name> <pattern> <n>: the render has exactly n lines matching.
count() {
	n=$(grep -c -- "$2" "$OUT/$1.yaml" || true)
	[ "$n" -eq "$3" ] || fail "$1: expected $3 lines matching: $2 (found $n)"
}

render plugin-backup $DIGEST $BASE $BACKUP $PLUGIN --set postgres.cnpg.backup.retentionPolicy=14d
lacks plugin-backup 'barmanObjectStore'           # nothing of the in-tree method is left
lacks plugin-backup '^  backup:'
count plugin-backup '^kind: ObjectStore$' 1
has plugin-backup 'apiVersion: barmancloud.cnpg.io/v1'
has plugin-backup '^  retentionPolicy: "14d"$'    # retention moves to the ObjectStore, same meaning
has plugin-backup 'destinationPath: "s3://backups/hadron"'
has plugin-backup 'endpointURL: "https://s3.example.com"'
has plugin-backup 'name: hadron-backup'           # the same Secret, by reference only
has plugin-backup 'key: access-key-id'
has plugin-backup 'key: secret-access-key'
has plugin-backup 'compression: gzip'
has plugin-backup 'plugins:'
has plugin-backup 'name: barman-cloud.cloudnative-pg.io'
has plugin-backup 'isWALArchiver: true'           # WAL archiving goes through the plugin
has plugin-backup 'barmanObjectName: hadron-pg$'
# The folder is a parameter of the Cluster's plugin entry: the ObjectStore refuses the field.
count plugin-backup 'serverName:' 1
has plugin-backup '^        serverName: "hadron-pg"$'
has plugin-backup 'kind: ScheduledBackup'
has plugin-backup 'schedule: "0 0 2 \* \* \*"'
has plugin-backup '^  method: plugin$'
has plugin-backup 'pluginConfiguration:'
has plugin-backup 'initdb:'

render plugin-ca $DIGEST $BASE $BACKUP $PLUGIN --set postgres.cnpg.backup.objectStore.endpointCA.secretName=s3-ca \
	--set postgres.cnpg.backup.objectStore.serverName=elsewhere
has plugin-ca 'endpointCA:'
has plugin-ca 'name: s3-ca'
has plugin-ca '^        serverName: "elsewhere"$'

# With backups off the method renders nothing, whichever it is.
render plugin-off $DIGEST $BASE $PLUGIN
cmp -s "$OUT/defaults.yaml" "$OUT/plugin-off.yaml" || fail "plugin-off: method plugin with backups disabled changed the render"
lacks plugin-off 'kind: ObjectStore'
lacks plugin-off 'plugins:'

# Restore through the plugin: a read-only ObjectStore and an external cluster that names it.
render plugin-restore $DIGEST $BASE $PLUGIN $RESTORE --set postgres.cnpg.recovery.targetTime=2026-01-31T12:00:00Z
has plugin-restore 'recovery:'
has plugin-restore 'source: restore-source'
has plugin-restore 'targetTime: "2026-01-31T12:00:00Z"'
lacks plugin-restore 'initdb:'
lacks plugin-restore 'barmanObjectStore'
count plugin-restore '^kind: ObjectStore$' 1
has plugin-restore 'name: hadron-pg-recovery$'
has plugin-restore 'barmanObjectName: hadron-pg-recovery$'
has plugin-restore '^          serverName: "hadron-pg"$'
lacks plugin-restore 'retentionPolicy'            # nothing is deleted from the source's folder
lacks plugin-restore 'isWALArchiver'              # backups are off: no archiving
lacks plugin-restore 'kind: ScheduledBackup'

render plugin-restore-backup $DIGEST $BASE $PLUGIN $BACKUP $RESTORE --set postgres.cnpg.backup.objectStore.serverName=hadron-pg-2
count plugin-restore-backup '^kind: ObjectStore$' 2
has plugin-restore-backup '^        serverName: "hadron-pg-2"$'     # writes here
has plugin-restore-backup '^          serverName: "hadron-pg"$'     # reads from here
count plugin-restore-backup 'retentionPolicy:' 1
refuses plugin-restore-over-source 'write its backups over the backup it is restored from' $DIGEST $BASE $PLUGIN $BACKUP $RESTORE
refuses plugin-backup-no-path 'destinationPath is required' $DIGEST $BASE $PLUGIN --set postgres.cnpg.backup.enabled=true
refuses plugin-backup-no-secret 'existingSecret is required' $DIGEST $BASE $PLUGIN --set postgres.cnpg.backup.enabled=true \
	--set postgres.cnpg.backup.objectStore.destinationPath=s3://backups/hadron
refuses plugin-restore-no-server 'serverName is required' $DIGEST $BASE $PLUGIN --set postgres.cnpg.recovery.enabled=true \
	--set postgres.cnpg.recovery.objectStore.destinationPath=s3://backups/hadron
refuses bad-method 'method' $DIGEST $BASE $BACKUP --set postgres.cnpg.backup.method=pgbackrest

# On a cluster that has CloudNativePG but not the plugin, the plugin method is refused with
# what to do about it, for a backup and for a restore. With the plugin's API it renders; and
# the in-tree method never asks. (`helm template` knows no cluster, so the renders above pass.)
CNPG_API="--api-versions postgresql.cnpg.io/v1"
refuses plugin-not-installed 'install the Barman Cloud plugin' $DIGEST $BASE $BACKUP $PLUGIN $CNPG_API
refuses plugin-not-installed-restore 'install the Barman Cloud plugin' $DIGEST $BASE $PLUGIN $RESTORE $CNPG_API
render plugin-installed $DIGEST $BASE $BACKUP $PLUGIN $CNPG_API --api-versions "$STORES"
has plugin-installed 'kind: ObjectStore'
render plugin-off-not-installed $DIGEST $BASE $PLUGIN $CNPG_API
render intree-not-installed $DIGEST $BASE $BACKUP $CNPG_API
has intree-not-installed 'barmanObjectStore:'

# --- Metrics: no ServiceMonitor and an open endpoint unless asked ------------------------------
# A cluster without the Prometheus Operator's CRDs must be able to install the default render.
lacks cnpg 'kind: ServiceMonitor'
lacks cnpg 'monitoring.coreos.com'
lacks cnpg 'HADRON_METRICS_TOKEN'
lacks external 'kind: ServiceMonitor'
# The ServiceMonitor scrapes the Service's named port, which the Service must therefore have.
grep -A25 "^kind: Service\$" "$OUT/cnpg.yaml" | grep -q -- '- name: http$' || fail "cnpg: the Service has no port named http"

SM="--set metrics.serviceMonitor.enabled=true"
render monitor $DIGEST $BASE $SM
count monitor '^kind: ServiceMonitor$' 1
has monitor '^apiVersion: monitoring.coreos.com/v1$'
has monitor '^    - port: http$'
has monitor '^      path: /api/v1/metrics$'
has monitor '^      interval: 30s$'
has monitor '^      scrapeTimeout: 10s$'
# It selects the API's Service, in the release's namespace.
grep -A6 '^  selector:$' "$OUT/monitor.yaml" | grep -q 'app.kubernetes.io/component: api' || fail "monitor: the ServiceMonitor does not select the API"
grep -A2 '^  namespaceSelector:$' "$OUT/monitor.yaml" | grep -q -- '- hadron$' || fail "monitor: the ServiceMonitor does not name the release namespace"
# Without a token Secret the endpoint is open: no token on the pods, none sent by the scrape.
lacks monitor 'HADRON_METRICS_TOKEN'
lacks monitor 'authorization:'

render monitor-custom $DIGEST $BASE $SM --set metrics.serviceMonitor.interval=1m \
	--set metrics.serviceMonitor.scrapeTimeout=20s --set metrics.serviceMonitor.labels.release=prometheus
has monitor-custom '^      interval: 1m$'
has monitor-custom '^      scrapeTimeout: 20s$'
has monitor-custom '^    release: prometheus$'

# With a token Secret the pods require the token and the scrape sends it, both from the Secret.
TOKEN="--set metrics.token.existingSecret=hadron-metrics"
render monitor-token $DIGEST $BASE $SM $TOKEN --set metrics.token.key=bearer
grep -A4 'name: HADRON_METRICS_TOKEN' "$OUT/monitor-token.yaml" | grep -q 'name: hadron-metrics' || fail "monitor-token: the pods do not read the token from the Secret"
grep -A4 'name: HADRON_METRICS_TOKEN' "$OUT/monitor-token.yaml" | grep -q 'key: bearer' || fail "monitor-token: the pods do not read the Secret's key"
grep -A4 '^      authorization:$' "$OUT/monitor-token.yaml" | grep -q 'type: Bearer' || fail "monitor-token: the scrape sends no bearer token"
grep -A4 '^      authorization:$' "$OUT/monitor-token.yaml" | grep -q 'name: hadron-metrics' || fail "monitor-token: the scrape does not read the token from the Secret"
grep -A4 '^      authorization:$' "$OUT/monitor-token.yaml" | grep -q 'key: bearer' || fail "monitor-token: the scrape does not read the Secret's key"
lacks monitor-token 'bearerToken'              # a token is never written into the manifest
# The token without a ServiceMonitor: for a Prometheus that is configured some other way.
render token-only $DIGEST $BASE $TOKEN
has token-only 'name: HADRON_METRICS_TOKEN'
grep -A4 'name: HADRON_METRICS_TOKEN' "$OUT/token-only.yaml" | grep -q 'key: token' || fail "token-only: the default key is not token"
lacks token-only 'kind: ServiceMonitor'
# The token is a Secret's name, never a value.
refuses token-as-value 'metrics' $DIGEST $BASE --set metrics.token.value=s3cret
refuses monitor-bad-interval 'interval' $DIGEST $BASE $SM --set metrics.serviceMonitor.interval=soon

# --- The Grafana dashboard and the alert rules ------------------------------------------------
# Both are off unless asked for, so the chart installs on a cluster without Grafana's sidecar
# or the Prometheus Operator's CRDs. tests/monitoring.sh checks what is in them.
for name in cnpg external monitor; do
	lacks "$name" 'kind: PrometheusRule'
	lacks "$name" 'grafana_dashboard'
	lacks "$name" 'hadron-lanes.json'
done

DASH="--set metrics.dashboard.enabled=true"
render dashboard $DIGEST $BASE $DASH
has dashboard '^  name: hadron-dashboard$'
has dashboard '^    grafana_dashboard: "1"$'       # the label a Grafana sidecar selects by
has dashboard '^  hadron-lanes.json: |-$'
has dashboard '"uid": "hadron-lanes"'
has dashboard '"uid": "${datasource}"'             # the data source is the dashboard's variable
has dashboard '"legendFormat": "{{lane}}"'         # Grafana's own braces reach it untouched
lacks dashboard 'grafana_folder'
lacks dashboard 'kind: PrometheusRule'
[ "$(grep -c '^kind: ConfigMap$' "$OUT/dashboard.yaml")" -eq 1 ] || fail "dashboard: expected one ConfigMap"

render dashboard-custom $DIGEST $BASE $DASH --set-string metrics.dashboard.labels.team=platform \
	--set metrics.dashboard.labels.grafana_dashboard=null --set-string metrics.dashboard.labels.dashboards=yes \
	--set metrics.dashboard.annotations.grafana_folder=Hadron
has dashboard-custom '^    dashboards: "yes"$'
has dashboard-custom '^    team: "platform"$'
lacks dashboard-custom 'grafana_dashboard'
grep -B1 '^    grafana_folder: Hadron$' "$OUT/dashboard-custom.yaml" | grep -q '^  annotations:$' || fail "dashboard-custom: no folder annotation"
refuses dashboard-unknown 'dashboard' $DIGEST $BASE $DASH --set metrics.dashboard.uid=mine

RULES="--set metrics.prometheusRule.enabled=true"
render rules $DIGEST $BASE $RULES
has rules '^kind: PrometheusRule$'
has rules '^apiVersion: monitoring.coreos.com/v1$'
has rules '^  groups:$'
for alert in HadronLaneStale HadronAgentRunOverdue HadronAgentsOverCap HadronGateAwaitingOwner \
	HadronDecisionsOpen HadronMetricsDown HadronMetricsScrapeFailing; do
	has rules "^        - alert: $alert\$"
done
has rules 'Lane {{ $labels.lane }} of project {{ $labels.project }} is stale'  # the alert's own braces
# The scrape rules name the job a ServiceMonitor gives this release's scrape.
has rules 'expr: absent(up{job="hadron", namespace="hadron"} == 1)$'
has rules 'expr: up{job="hadron", namespace="hadron"} == 0$'
lacks rules 'job="hadron"}'
lacks rules 'grafana_dashboard'
lacks rules 'kind: ServiceMonitor'             # each of the three is switched on by itself

render rules-custom $DIGEST $BASE $RULES --set metrics.prometheusRule.labels.release=prometheus \
	--set fullnameOverride=tickets --namespace other
grep -B12 '^spec:$' "$OUT/rules-custom.yaml" | grep -q '^    release: prometheus$' || fail "rules-custom: no extra label on the PrometheusRule"
has rules-custom 'expr: up{job="tickets", namespace="other"} == 0$'
refuses rules-unknown 'prometheusRule' $DIGEST $BASE $RULES --set metrics.prometheusRule.interval=1m

# All three together, as a deployment with the operator and Grafana would set them.
render monitoring-all $DIGEST $BASE $SM $DASH $RULES
has monitoring-all 'kind: ServiceMonitor'
has monitoring-all 'kind: PrometheusRule'
has monitoring-all 'grafana_dashboard: "1"'

for name in backup restore restore-backup plugin-backup plugin-restore plugin-restore-backup; do
	if grep -n -i -E 'postgres(ql)?://|password:|hdn_proj_' "$OUT/$name.yaml"; then
		fail "$name: the render contains what looks like a credential"
	fi
done

# --- GitHub sync CronJob ------------------------------------------------------------------------
SYNC="--set githubSync.enabled=true --set githubSync.token.existingSecret=hadron-github"

# Off by default: no CronJob, no token, and the database admits no pod of it.
lacks defaults 'github-sync'
lacks defaults 'HADRON_GITHUB'
lacks cnpg 'github-sync'

render sync $DIGEST $BASE $SYNC
count sync '^kind: CronJob$' 2 # and the one that prunes the audit log
has sync 'name: hadron-github-sync$'
has sync 'args: \["github-sync"\]'
has sync 'schedule: "\*/5 \* \* \* \*"'
has sync 'concurrencyPolicy: Forbid'
has sync 'successfulJobsHistoryLimit: 3'
has sync 'failedJobsHistoryLimit: 5'
has sync 'startingDeadlineSeconds: 120'
has sync 'activeDeadlineSeconds: 280'
has sync 'backoffLimit: 0'
has sync 'restartPolicy: Never'
# The token comes from the named Secret, by reference.
grep -A4 'name: HADRON_GITHUB_TOKEN' "$OUT/sync.yaml" | grep -q 'name: hadron-github$' || fail "sync: the token is not read from the Secret"
grep -A4 'name: HADRON_GITHUB_TOKEN' "$OUT/sync.yaml" | grep -q 'key: token$' || fail "sync: the token's key is not the default"
if grep -A1 'name: HADRON_GITHUB_TOKEN' "$OUT/sync.yaml" | grep -q 'value:'; then fail "sync: the token is a literal value"; fi
grep -A1 'name: HADRON_GITHUB_API_URL' "$OUT/sync.yaml" | grep -q 'value: "https://api.github.com"' || fail "sync: the API URL is not GitHub's"
grep -A1 'name: HADRON_GITHUB_SYNC_LOOKBACK' "$OUT/sync.yaml" | grep -q 'value: "24h"' || fail "sync: the look-back is not 24h"
grep -A1 'name: HADRON_GITHUB_SYNC_MAX_REQUESTS' "$OUT/sync.yaml" | grep -q 'value: "300"' || fail "sync: the request limit is not 300"
grep -A1 'name: HADRON_GITHUB_SYNC_RATE_RESERVE' "$OUT/sync.yaml" | grep -q 'value: "200"' || fail "sync: the reserve is not 200"
grep -A1 'name: HADRON_GITHUB_SYNC_MERGE_QUEUE' "$OUT/sync.yaml" | grep -q 'value: "true"' || fail "sync: merge queue reading is not on"
# The run ends itself before the Job's deadline.
grep -A1 'name: HADRON_GITHUB_SYNC_TIMEOUT' "$OUT/sync.yaml" | grep -q 'value: "240s"' || fail "sync: the run's timeout is not 40s under the deadline"
# The pod reaches the database: it has the URL from the Secret, and the database's
# NetworkPolicy admits it. The same hardening as the other pods.
sed -n '\#^\# Source: hadron/templates/github-sync-cronjob#,/^---$/p' "$OUT/sync.yaml" > "$OUT/sync-cronjob.yaml"
has sync-cronjob 'name: DATABASE_URL'
has sync-cronjob 'name: hadron-pg-app'
has sync-cronjob 'readOnlyRootFilesystem: true'
has sync-cronjob 'runAsNonRoot: true'
has sync-cronjob 'automountServiceAccountToken: false'
has sync-cronjob '@sha256:'
has sync 'values: \["api", "migrate", "github-sync", "audit-prune"\]'
has defaults 'values: \["api", "migrate", "audit-prune"\]'
if grep -n -i -E 'ghp_|github_pat_|postgres(ql)?://|password:' "$OUT/sync.yaml"; then
	fail "sync: the render contains what looks like a credential"
fi

# A GitHub Enterprise Server, another Secret key, another schedule.
render sync-custom $DIGEST $BASE $SYNC --set githubSync.apiUrl=https://github.example.com/api/v3 \
	--set githubSync.token.key=pat --set 'githubSync.schedule=*/15 * * * *' --set githubSync.mergeQueue=false \
	--set githubSync.activeDeadlineSeconds=600 --set githubSync.lookBack=72h
grep -A1 'name: HADRON_GITHUB_API_URL' "$OUT/sync-custom.yaml" | grep -q 'value: "https://github.example.com/api/v3"' || fail "sync-custom: the API URL is not the one set"
grep -A4 'name: HADRON_GITHUB_TOKEN' "$OUT/sync-custom.yaml" | grep -q 'key: pat$' || fail "sync-custom: the token's key is not the one set"
has sync-custom 'schedule: "\*/15 \* \* \* \*"'
grep -A1 'name: HADRON_GITHUB_SYNC_MERGE_QUEUE' "$OUT/sync-custom.yaml" | grep -q 'value: "false"' || fail "sync-custom: merge queue reading is not off"
grep -A1 'name: HADRON_GITHUB_SYNC_TIMEOUT' "$OUT/sync-custom.yaml" | grep -q 'value: "560s"' || fail "sync-custom: the run's timeout does not follow the deadline"
grep -A1 'name: HADRON_GITHUB_SYNC_LOOKBACK' "$OUT/sync-custom.yaml" | grep -q 'value: "72h"' || fail "sync-custom: the look-back is not the one set"

# With an external database the pod reads that database's Secret, and there is no database
# NetworkPolicy to admit it to.
render sync-external -f "$CHART/examples/external.yaml" $SYNC
has sync-external 'kind: CronJob'
has sync-external 'name: hadron-db'
lacks sync-external 'name: hadron-postgres'

refuses sync-no-secret 'githubSync.token.existingSecret is required' $DIGEST $BASE --set githubSync.enabled=true
refuses sync-http 'apiUrl' $DIGEST $BASE $SYNC --set githubSync.apiUrl=http://github.example.com/api/v3
refuses sync-token-value 'token' $DIGEST $BASE $SYNC --set githubSync.token.value=abc
refuses sync-bad-schedule 'schedule' $DIGEST $BASE $SYNC --set githubSync.schedule=hourly

# --- Audit log pruning --------------------------------------------------------------------------
# On by default, once a day, with the setting in days as a plain number.
count defaults '^kind: CronJob$' 1
sed -n '\#^\# Source: hadron/templates/audit-prune-cronjob#,/^---$/p' "$OUT/defaults.yaml" > "$OUT/prune.yaml"
has prune 'name: hadron-audit-prune$'
has prune 'args: \["admin", "prune-audit"\]'
has prune 'schedule: "17 3 \* \* \*"'
has prune 'concurrencyPolicy: Forbid'
has prune 'backoffLimit: 0'
has prune 'restartPolicy: Never'
has prune 'name: DATABASE_URL'
has prune 'readOnlyRootFilesystem: true'
has prune 'runAsNonRoot: true'
has prune 'automountServiceAccountToken: false'
has prune '@sha256:'
lacks prune 'HADRON_GITHUB'
grep -A1 'name: HADRON_AUDIT_RETENTION_DAYS' "$OUT/prune.yaml" | grep -q 'value: "365"' || fail "prune: entries are not kept for 365 days"

render prune-custom $DIGEST $BASE --set auditLog.retentionDays=36500 --set 'auditLog.schedule=0 1 * * 0'
grep -A1 'name: HADRON_AUDIT_RETENTION_DAYS' "$OUT/prune-custom.yaml" | grep -q 'value: "36500"' || fail "prune-custom: the days are not the ones set"
count prune-custom 'name: HADRON_AUDIT_RETENTION_DAYS' 2 # the CronJob, and a run by hand in an API pod
count prune-custom 'value: "36500"' 2
has prune-custom 'schedule: "0 1 \* \* 0"'
render prune-off $DIGEST $BASE --set auditLog.prune=false
lacks prune-off 'kind: CronJob'
has prune-off 'values: \["api", "migrate"\]'
render prune-external -f "$CHART/examples/external.yaml"
has prune-external 'name: hadron-audit-prune$'
has prune-external 'name: hadron-db'
# An upgrade with --reuse-values from a release before this setting has none of it.
render prune-reused $DIGEST $BASE --set auditLog=null
lacks prune-reused 'kind: CronJob'
grep -A1 'name: HADRON_AUDIT_RETENTION_DAYS' "$OUT/prune-reused.yaml" | grep -q 'value: "365"' || fail "prune-reused: entries are not kept for 365 days"
# A mistake must not empty the log.
for days in 0 -1 29 3.65 36501 365d; do
	refuses prune-days 'retentionDays' $DIGEST $BASE --set "auditLog.retentionDays=$days"
done
refuses prune-days-text 'retentionDays' $DIGEST $BASE --set-string auditLog.retentionDays=365
refuses prune-bad-schedule 'schedule' $DIGEST $BASE --set auditLog.schedule=daily

# --- Benchmarks -----------------------------------------------------------------------------
BENCH="--set bench.enabled=true --set bench.project=demo"
lacks defaults 'bench'
lacks cnpg 'bench'
# The chart's copies of the scripts are those of test/bench (`make bench-chart` writes them).
for f in "$CHART"/bench/*; do
	cmp "$f" "test/bench/$(basename "$f")" || fail "$f is not the file in test/bench: run make bench-chart"
done
render bench $DIGEST $BASE $BENCH
count bench '^kind: CronJob$' 2 # and the one that prunes the audit log
for f in measure read results browser store; do has bench "^  $f.mjs: |"; done
awk 'BEGIN { RS = "---\n" } /bench-cronjob/ && /kind: CronJob/' "$OUT/bench.yaml" > "$OUT/bench-job.yaml"
has bench-job 'schedule: "23 4 \* \* 0"'
has bench-job 'concurrencyPolicy: Forbid'
has bench-job 'backoffLimit: 0'
has bench-job 'topologyKey: kubernetes.io/os'
has bench-job 'value: "http://hadron:80"'
grep -A1 'name: BENCH_PAUSE_MINUTES' "$OUT/bench-job.yaml" | grep -q 'value: "30"' || fail "bench: the pause is not 30 minutes"
count bench-job 'image: mcr.microsoft.com/playwright@sha256:' 2
count bench-job 'readOnlyRootFilesystem: true' 2
count bench-job 'limits:' 2
lacks bench-job 'BENCH_KEY'
lacks bench-job 'DATABASE_URL'
# Least privilege: it creates ConfigMaps, and the container that measures has no token.
grep -A4 '^rules:' "$OUT/bench.yaml" | grep -q 'configmaps' || fail "bench: the Role is not about ConfigMaps"
count bench 'verbs:' 1
has bench 'verbs: \["create"\]$'
sed -n '/^            - name: measure$/,/^            - name: store$/p' "$OUT/bench-job.yaml" > "$OUT/bench-measure.yaml"
has bench-measure 'name: measure'
lacks bench-measure 'serviceaccount'
render bench-key $DIGEST $BASE $BENCH --set bench.key.existingSecret=hadron-bench-key --set bench.url=https://hadron.example.com
grep -A4 'name: BENCH_KEY' "$OUT/bench-key.yaml" | grep -q 'name: hadron-bench-key$' || fail "bench: the key is not read from the Secret"
count bench-key 'name: BENCH_KEY' 1 # the container that stores does not get it
has bench-key 'value: "https://hadron.example.com"'
render bench-reused $DIGEST $BASE --set bench=null
lacks bench-reused 'bench'
refuses bench-no-project 'bench.project is required' $DIGEST $BASE --set bench.enabled=true
refuses bench-key-value 'key' $DIGEST $BASE $BENCH --set bench.key.value=abc
refuses bench-tag 'digest' $DIGEST $BASE $BENCH --set bench.image.digest=latest
refuses bench-bad-schedule 'schedule' $DIGEST $BASE $BENCH --set bench.schedule=weekly

# --- Sign-in --------------------------------------------------------------------------------
SIGNIN="--set signIn.mode=optional --set signIn.catalystUrl=https://catalyst-api.example.com --set signIn.clientId=client-1 \
	--set signIn.adminGroupId=11111111-1111-4111-8111-111111111111 --set signIn.userGroupId=22222222-2222-4222-8222-222222222222 \
	--set signIn.sessionKey.existingSecret=hadron-sign-in"
# Off by default, and then nothing but the mode is set.
grep -A1 'name: HADRON_AUTH_MODE' "$OUT/defaults.yaml" | grep -q 'value: "off"' || fail "sign-in is not off by default"
lacks defaults 'HADRON_CATALYST_URL'
lacks defaults 'HADRON_SESSION_KEY'
render signin $DIGEST $BASE $SIGNIN
grep -A1 'name: HADRON_AUTH_MODE' "$OUT/signin.yaml" | grep -q 'value: "optional"' || fail "signin: the mode is not optional"
grep -A1 'name: HADRON_PUBLIC_URL' "$OUT/signin.yaml" | grep -q 'value: "https://' || fail "signin: the public address is not the ingress host over https"
grep -A4 'name: HADRON_SESSION_KEY' "$OUT/signin.yaml" | grep -q 'name: hadron-sign-in$' || fail "signin: the session key is not read from the Secret"
if grep -A1 'name: HADRON_SESSION_KEY' "$OUT/signin.yaml" | grep -q 'value:'; then fail "signin: the session key is a literal value"; fi
lacks signin 'HADRON_CATALYST_DIRECTORY_KEY'
render signin-directory $DIGEST $BASE $SIGNIN --set signIn.directoryKey.existingSecret=hadron-directory
grep -A4 'name: HADRON_CATALYST_DIRECTORY_KEY' "$OUT/signin-directory.yaml" | grep -q 'name: hadron-directory$' || fail "signin: the directory key is not read from the Secret"
refuses signin-directory-value 'directoryKey' $DIGEST $BASE $SIGNIN --set signIn.directoryKey.value=abc
refuses signin-no-secret 'signIn.sessionKey.existingSecret is required' $DIGEST $BASE $SIGNIN --set signIn.sessionKey.existingSecret=
refuses signin-no-url 'signIn.catalystUrl is required' $DIGEST $BASE $SIGNIN --set signIn.catalystUrl=
refuses signin-no-group 'signIn.userGroupId is required' $DIGEST $BASE $SIGNIN --set signIn.userGroupId=
refuses signin-group-name 'adminGroupId' $DIGEST $BASE $SIGNIN --set signIn.adminGroupId=admins
refuses signin-http 'catalystUrl' $DIGEST $BASE $SIGNIN --set signIn.catalystUrl=http://catalyst.example.com
refuses signin-key-value 'sessionKey' $DIGEST $BASE $SIGNIN --set signIn.sessionKey.value=abc
refuses signin-mode 'mode' $DIGEST $BASE $SIGNIN --set signIn.mode=on
render signin-required $DIGEST $BASE $SIGNIN --set signIn.mode=required
grep -A1 'name: HADRON_AUTH_MODE' "$OUT/signin-required.yaml" | grep -q 'value: "required"' || fail "signin-required: the mode is not required"
# Only the mode differs, so it can be turned back.
sed 's/value: "optional"/value: "required"/' "$OUT/signin.yaml" | cmp -s - "$OUT/signin-required.yaml" || fail "signin-required: more than the mode changed"
# A scrape without a token would be refused, so the chart says so first.
refuses signin-required-metrics 'metrics.token.existingSecret is required' $DIGEST $BASE $SIGNIN --set signIn.mode=required $SM
render signin-required-monitor $DIGEST $BASE $SIGNIN --set signIn.mode=required $SM $TOKEN
has signin-required-monitor '^kind: ServiceMonitor$'

echo "chart: lint and render checks passed"
