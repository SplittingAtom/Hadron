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

# --- Options ----------------------------------------------------------------------------------
render one-replica -f "$CHART/examples/cnpg.yaml" --set replicas=1
lacks one-replica 'kind: PodDisruptionBudget'
lacks one-replica 'topologySpreadConstraints'

render no-netpol -f "$CHART/examples/cnpg.yaml" --set networkPolicy.enabled=false
lacks no-netpol 'kind: NetworkPolicy'

render clients -f "$CHART/examples/cnpg.yaml" --set 'networkPolicy.clientNamespaces={agents}'
has clients 'kubernetes.io/metadata.name: agents'

render tag -f "$CHART/examples/external.yaml" --set image.digest= --set image.tag=abc123
has tag 'image: ghcr.io/splittingatom/hadron:abc123'

echo "chart: lint and render checks passed"
