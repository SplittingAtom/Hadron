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

for name in backup restore restore-backup; do
	if grep -n -i -E 'postgres(ql)?://|password:|hdn_proj_' "$OUT/$name.yaml"; then
		fail "$name: the render contains what looks like a credential"
	fi
done

echo "chart: lint and render checks passed"
