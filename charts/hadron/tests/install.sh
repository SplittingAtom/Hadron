#!/bin/sh
# Install the chart on a real cluster in both database modes and exercise the running API,
# then back up and restore with both backup methods.
# CI runs this on a throwaway kind cluster with the image built from the pull request.
#
#   IMAGE_REPOSITORY=hadron IMAGE_TAG=ci sh charts/hadron/tests/install.sh
#
# Needs kubectl and helm pointed at a cluster you can throw away, the image already loaded
# into it, and (for the cnpg cases) the CloudNativePG operator installed in cnpg-system.
# It creates and deletes the namespaces hadron-test-external, hadron-test-cnpg,
# hadron-test-backup, hadron-test-restore, hadron-test-plugin-backup and
# hadron-test-plugin-restore. For the plugin backup method it also installs cert-manager and
# the Barman Cloud plugin, cluster-wide, when the cluster does not have them, and leaves them.
#
#   ONLY_BACKUP=1                        skip the two install-and-upgrade cases
#   BACKUP_METHODS="barmanObjectStore"   the backup methods to test (default: both)
set -eu

CHART=charts/hadron
REPO=${IMAGE_REPOSITORY:?set IMAGE_REPOSITORY}
TAG=${IMAGE_TAG:?set IMAGE_TAG}
HOST=hadron.example.com
BACKUP_METHODS=${BACKUP_METHODS:-barmanObjectStore plugin}
CERT_MANAGER_MANIFEST=${CERT_MANAGER_MANIFEST:-https://github.com/cert-manager/cert-manager/releases/download/v1.22.0/cert-manager.yaml}
BARMAN_PLUGIN_MANIFEST=${BARMAN_PLUGIN_MANIFEST:-https://github.com/cloudnative-pg/plugin-barman-cloud/releases/download/v0.16.0/manifest.yaml}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

say() { printf '\n== %s\n' "$*"; }

diagnose() { # diagnose <namespace>
	echo "---- diagnostics for $1" >&2
	kubectl -n "$1" get pods,jobs,svc,ingress,networkpolicy -o wide >&2 || true
	kubectl -n "$1" get events --sort-by=.lastTimestamp 2>/dev/null | tail -30 >&2 || true
	kubectl -n "$1" logs -l app.kubernetes.io/name=hadron --all-containers --tail=40 --prefix >&2 || true
}

# A self-signed certificate stands in for a real one; nothing in the test trusts it.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=$HOST" \
	-keyout "$WORK/tls.key" -out "$WORK/tls.crt" 2>/dev/null

common_args() {
	echo "--set image.repository=$REPO --set image.tag=$TAG --set image.pullPolicy=Never \
		--set ingress.host=$HOST --set ingress.tls.secretName=hadron-tls --wait --timeout 6m"
}

# start_client <namespace>: one long-lived pod per namespace from which every request of the
# test is made, the way an in-cluster client reaches the Service. It carries none of the
# chart's labels, so the API's NetworkPolicy admits it as it admits any pod of the namespace,
# and it is removed with the namespace.
CLIENT=test-client
start_client() {
	kubectl -n "$1" apply -f - <<'YAML' > /dev/null
apiVersion: v1
kind: Pod
metadata:
  name: test-client
  labels: { app: test-client }
spec:
  restartPolicy: Never
  terminationGracePeriodSeconds: 1
  containers:
    - name: curl
      image: curlimages/curl:8.10.1
      command: ["sleep", "3600"]
YAML
	kubectl -n "$1" wait --for=condition=Ready "pod/$CLIENT" --timeout=180s > /dev/null || {
		echo "the test client pod did not become ready in $1" >&2
		kubectl -n "$1" describe pod "$CLIENT" >&2 || true
		return 1
	}
}

# call <namespace> <curl args...>: run curl in the namespace's client pod. Prints the response
# body and returns curl's exit status.
#
# The request is made with `kubectl exec`, which returns only when the command's output has
# been read. `kubectl run --rm -i` with a pod per request did not: now and then it returned
# before relaying the output, and a request that had succeeded looked like an empty answer.
call() {
	ns=$1; shift
	kubectl -n "$ns" exec "$CLIENT" -- curl -sS --max-time 20 "$@"
}

# api_pods <namespace>: the names of the API pods, on one line.
api_pods() {
	kubectl -n "$1" get pods -l app.kubernetes.io/name=hadron,app.kubernetes.io/component=api \
		-o jsonpath='{.items[*].metadata.name}'
}

# pods_replaced <namespace> <pod names>: wait until none of the named pods exists any more.
# `helm upgrade --wait` returns when the new pods are ready, which can be before the last old
# pod has been told to stop, so the roll is over only when the old pods are gone.
pods_replaced() {
	i=0
	while [ "$i" -lt 120 ]; do
		left=
		now=" $(api_pods "$1") "
		for p in $2; do
			case "$now" in *" $p "*) left="$left $p" ;; esac
		done
		[ -z "$left" ] && return 0
		i=$((i + 1)); sleep 1
	done
	echo "API pods from before the upgrade still exist:$left" >&2
	return 1
}

# start_poll <namespace>: request the API through the Service, over and over, from the client
# pod, until stop_poll. Every request is a new connection, so each one is routed afresh to one
# of the pods the Service lists at that moment. The request is a read that goes to the
# database. Returns once the first request has been answered, so the poll is known to be
# running before the caller goes on.
POLL_URL=http://hadron/api/v1/projects
start_poll() {
	: > "$WORK/poll.out"
	kubectl -n "$1" exec "$CLIENT" -- sh -c '
		rm -f /tmp/poll.stop
		n=0; failed=0; start=$(date +%s)
		while [ ! -e /tmp/poll.stop ]; do
			n=$((n + 1))
			code=$(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 5 "$0") \
				|| code="$code (curl exit $?)"
			if [ "$code" != 200 ]; then
				failed=$((failed + 1))
				echo "poll: request $n at $(date +%T) failed: status $code"
			fi
			[ "$n" -eq 1 ] && echo "poll: first request answered with status $code"
			sleep 0.05
		done
		echo "poll: requests=$n failed=$failed seconds=$(($(date +%s) - start))"
	' "$POLL_URL" > "$WORK/poll.out" 2>&1 &
	POLL_PID=$!
	i=0
	until grep -q '^poll: first request' "$WORK/poll.out"; do
		i=$((i + 1))
		[ "$i" -le 30 ] || { echo "the poll did not start" >&2; cat "$WORK/poll.out" >&2; return 1; }
		sleep 1
	done
}

# stop_poll <namespace>: stop the poll and judge it. Fails if any request failed, and also if
# the poll cannot show that it ran: no summary line, or too few requests to have covered a
# rollout (it makes several a second, and a rollout takes many seconds).
stop_poll() {
	kubectl -n "$1" exec "$CLIENT" -- touch /tmp/poll.stop
	wait "$POLL_PID" || { echo "the poll ended with an error" >&2; cat "$WORK/poll.out" >&2; return 1; }
	summary=$(grep '^poll: requests=' "$WORK/poll.out" | tail -1)
	requests=$(echo "$summary" | sed -n 's/.*requests=\([0-9][0-9]*\).*/\1/p')
	failures=$(echo "$summary" | sed -n 's/.*failed=\([0-9][0-9]*\).*/\1/p')
	seconds=$(echo "$summary" | sed -n 's/.*seconds=\([0-9][0-9]*\).*/\1/p')
	if [ -z "$requests" ] || [ -z "$failures" ]; then
		echo "the poll reported no result" >&2; cat "$WORK/poll.out" >&2; return 1
	fi
	echo "poll: $requests requests to $POLL_URL in ${seconds}s during the upgrade, $failures failed"
	if [ "$requests" -lt 50 ]; then
		echo "the poll made only $requests requests: too few to have covered the rollout" >&2; return 1
	fi
	if [ "$failures" -ne 0 ]; then
		grep 'failed: status' "$WORK/poll.out" | head -40 >&2
		echo "$failures of $requests requests failed during the upgrade" >&2; return 1
	fi
}

# no_restarts <namespace>: no Hadron container has restarted. A pod that starts before its
# database is reachable must wait for it, not exit.
no_restarts() {
	restarts=$(kubectl -n "$1" get pods -l app.kubernetes.io/name=hadron \
		-o jsonpath='{range .items[*]}{.metadata.name}={range .status.containerStatuses[*]}{.restartCount}{end}{"\n"}{end}' \
		| grep -v '=0$' || true)
	[ -z "$restarts" ] || { echo "containers restarted: $restarts" >&2; return 1; }
	echo "restarts: none"
}

# exercise <namespace> <project code>: the checks every install must pass. The code must be
# new to the instance, since project codes are unique.
exercise() {
	ns=$1
	code_=$2

	ready=$(kubectl -n "$ns" get deploy hadron -o jsonpath='{.status.readyReplicas}')
	[ "$ready" = "2" ] || { echo "expected 2 ready replicas, got '$ready'" >&2; return 1; }

	# The first request is retried: right after an install the node's rules for the Service can
	# lag the pods' readiness.
	body=$(call "$ns" --retry 10 --retry-all-errors --retry-delay 3 --connect-timeout 5 http://hadron/ready)
	echo "ready: $body"
	echo "$body" | grep -q '"status":"ready"' || return 1

	body=$(call "$ns" http://hadron/api/v1/version)
	echo "version: $body"
	echo "$body" | grep -q '"commit"' || return 1

	# The web UI is served.
	call "$ns" http://hadron/ | grep -qi '<!doctype html' || { echo "web UI not served" >&2; return 1; }

	# A write with no key and no browser context is refused.
	code=$(call "$ns" -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' \
		-d '{"name":"x","slug":"x"}' http://hadron/api/v1/projects)
	[ "$code" = "401" ] || { echo "keyless write: status $code, want 401" >&2; return 1; }

	# The same write from the web UI's origin succeeds and returns the project's first key.
	slug="smoke-$(echo "$code_" | tr 'A-Z' 'a-z')"
	body=$(call "$ns" -X POST -H 'Content-Type: application/json' -H "Host: $HOST" -H "Origin: https://$HOST" \
		-d "{\"name\":\"Smoke\",\"slug\":\"$slug\",\"code\":\"$code_\"}" http://hadron/api/v1/projects)
	key=$(echo "$body" | sed -n 's/.*"api_key":"\([^"]*\)".*/\1/p')
	[ -n "$key" ] || { echo "project creation returned no key: $body" >&2; return 1; }

	# With that key: create a ticket and read it back by display id. This goes through the
	# migrated schema, including the ticket counter and the pg_trgm indexes.
	body=$(call "$ns" -X POST -H 'Content-Type: application/json' -H "X-API-Key: $key" \
		-d '{"title":"Smoke ticket","description":"created by the chart install test"}' \
		"http://hadron/api/v1/projects/$slug/tickets")
	echo "$body" | grep -q "\"display_id\":\"$code_-1\"" || { echo "ticket create: $body" >&2; return 1; }
	# The MCP server is a path of the same Service: it needs a key, and lists its tools with one.
	code=$(call "$ns" -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d '{}' http://hadron/mcp)
	[ "$code" = 401 ] || { echo "/mcp without a key answered $code" >&2; return 1; }
	call "$ns" -X POST -H "Authorization: Bearer $key" -H 'Content-Type: application/json' \
		-H 'Accept: application/json, text/event-stream' \
		-H 'MCP-Protocol-Version: 2026-07-28' -H 'Mcp-Method: tools/list' \
		-d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}' \
		http://hadron/mcp | grep -q '"name":"hadron_' || { echo "/mcp did not list its tools" >&2; return 1; }
	call "$ns" -H "X-API-Key: $key" "http://hadron/api/v1/projects/$slug/tickets/search?q=smoke" \
		| grep -q "$code_-1" || { echo "search did not find the ticket" >&2; return 1; }
	echo "api: project, ticket and search work"

	# The CronJob that prunes the audit log, run now: its pod reaches the database, and the
	# command takes the chart's setting.
	kubectl -n "$ns" delete job audit-prune-now --ignore-not-found > /dev/null
	kubectl -n "$ns" create job --from=cronjob/hadron-audit-prune audit-prune-now > /dev/null
	kubectl -n "$ns" wait --for=condition=Complete job/audit-prune-now --timeout=120s > /dev/null \
		|| { echo "pruning the audit log did not finish" >&2; return 1; }
	kubectl -n "$ns" logs job/audit-prune-now | grep 'entries are kept for 365 days' \
		|| { echo "pruning the audit log did not say what it did" >&2; return 1; }
}

# benchmarks <namespace> <project slug> <helm values args...>: turn the benchmark CronJob on and start
# it twice at once. One run waits for the other, every benchmark is measured, each run is kept and
# collected, and the account that keeps them can do nothing else.
benchmarks() {
	ns=$1; slug=$2; shift 2
	# shellcheck disable=SC2046
	helm upgrade hadron "$CHART" -n "$ns" $(common_args) "$@" \
		--set bench.enabled=true --set bench.project="$slug" --set bench.pauseMinutes=0 \
		--set bench.resources.requests.cpu=100m || return 1
	# The list of 200 tickets and the 40 reads are errors in a project without them.
	kubectl -n "$ns" exec "$CLIENT" -- sh -c 'for i in $(seq 200); do
		curl -fsS -o /dev/null -X POST -H "Content-Type: application/json" -H "Host: $1" -H "Origin: https://$1" \
			-d "{\"title\":\"Ticket $i\",\"description\":\"One of many\"}" "http://hadron/api/v1/projects/$0/tickets" || exit 1
	done' "$slug" "$HOST" || { echo "the tickets to measure were not created" >&2; return 1; }
	for run in bench-a bench-b; do kubectl -n "$ns" create job --from=cronjob/hadron-bench "$run"; done
	for run in bench-a bench-b; do
		kubectl -n "$ns" wait --for=condition=Complete "job/$run" --timeout=600s && continue
		kubectl -n "$ns" logs "job/$run" --all-containers --tail=60 >&2 || true
		return 1
	done
	kubectl -n "$ns" get pods -l benchmark-run=true \
		-o jsonpath='{range .items[*]}{.status.containerStatuses[?(@.name=="measure")].state.terminated.startedAt} {.status.containerStatuses[?(@.name=="store")].state.terminated.finishedAt}{"\n"}{end}' \
		| sort | awk '{ print "benchmarks: ran", $1, "to", $2 } $1 < last { bad = 1 } { last = $2 } END { exit bad || NR != 2 }' \
		|| { echo "the two benchmark runs overlapped" >&2; return 1; }
	sh test/bench/collect.sh "$WORK/bench" -n "$ns" || return 1
	[ "$(ls "$WORK/bench" | wc -l)" -eq 2 ] || { echo "expected 2 collected runs" >&2; return 1; }
	for file in "$WORK"/bench/*.json; do
		if grep '"error"' "$file" >&2 || [ "$(grep -c '"first"' "$file")" -ne 8 ]; then
			cat "$file" >&2; echo "not every benchmark was measured" >&2; return 1
		fi
	done
	[ -z "$(sh test/bench/collect.sh "$WORK/bench" -n "$ns")" ] || { echo "runs were collected twice" >&2; return 1; }

	# A run that its Job's deadline stops, here in the pause, leaves what it had measured.
	kubectl -n "$ns" create job --from=cronjob/hadron-bench bench-late --dry-run=client -o yaml \
		| sed -e 's/activeDeadlineSeconds: .*/activeDeadlineSeconds: 60/' -e '/name: BENCH_PAUSE_MINUTES/{n;s/value: .*/value: "9"/;}' \
		| kubectl -n "$ns" create -f - || return 1
	kubectl -n "$ns" wait --for=condition=Failed job/bench-late --timeout=180s || return 1
	i=0
	until file=$(sh test/bench/collect.sh "$WORK/bench" -n "$ns") && [ -n "$file" ]; do
		i=$((i + 1))
		[ "$i" -lt 30 ] || { echo "the run that was stopped left nothing" >&2; return 1; }
		sleep 2
	done
	[ "$(grep -c '"first"' "$file")" -eq 1 ] && [ "$(grep -c 'the run ended before the second measurement; the first was' "$file")" -eq 7 ] \
		|| { cat "$file" >&2; echo "the run that was stopped did not leave its first measurement" >&2; return 1; }
	account="--as=system:serviceaccount:$ns:hadron-bench"
	[ "$(kubectl -n "$ns" auth can-i create configmaps "$account")" = yes ] || return 1
	for verb in get list update patch delete; do
		[ "$(kubectl -n "$ns" auth can-i "$verb" configmaps "$account" || true)" = no ] \
			|| { echo "the benchmark account may $verb ConfigMaps" >&2; return 1; }
	done
	[ "$(kubectl -n "$ns" auth can-i get secrets "$account" || true)" = no ] || return 1
	echo "benchmarks: two runs, one after the other, were kept and collected, and so was one that was stopped"
}

run_case() { # run_case <namespace> <helm values args...>
	ns=$1; shift
	kubectl -n "$ns" create secret tls hadron-tls --cert="$WORK/tls.crt" --key="$WORK/tls.key"
	start_client "$ns"

	say "$ns: helm install"
	# shellcheck disable=SC2046
	helm install hadron "$CHART" -n "$ns" $(common_args) "$@" || { diagnose "$ns"; exit 1; }
	exercise "$ns" SMA || { diagnose "$ns"; exit 1; }
	no_restarts "$ns" || { diagnose "$ns"; exit 1; }

	# An upgrade runs migrations as a pre-upgrade hook and rolls the pods: the annotation
	# changes the pod template, so every pod is replaced. The API is polled through the Service
	# from before the upgrade until the old pods are gone, and no request may fail.
	say "$ns: helm upgrade, polling the API throughout"
	before=$(api_pods "$ns")
	[ "$(echo "$before" | wc -w)" -eq 2 ] || { echo "expected 2 API pods before the upgrade, got: $before" >&2; exit 1; }
	start_poll "$ns" || { diagnose "$ns"; exit 1; }
	# shellcheck disable=SC2046
	helm upgrade hadron "$CHART" -n "$ns" $(common_args) "$@" \
		--set-string podAnnotations.test/rollout="$(date +%s)" || { diagnose "$ns"; exit 1; }
	kubectl -n "$ns" get job hadron-migrate -o jsonpath='{.status.succeeded}' | grep -q 1 \
		|| { echo "the pre-upgrade migrate hook did not succeed" >&2; diagnose "$ns"; exit 1; }
	pods_replaced "$ns" "$before" || { diagnose "$ns"; exit 1; }
	echo "pods replaced: $before -> $(api_pods "$ns")"
	# A little longer, so the poll also covers the moments after the last old pod went.
	sleep 3
	stop_poll "$ns" || { diagnose "$ns"; exit 1; }
	exercise "$ns" SMB || { diagnose "$ns"; exit 1; }
	no_restarts "$ns" || { diagnose "$ns"; exit 1; }
	if [ -n "${BENCHMARKS:-}" ]; then
		say "$ns: benchmarks"
		benchmarks "$ns" smoke-sma "$@" || { diagnose "$ns"; exit 1; }
	fi

	helm uninstall hadron -n "$ns" --wait > /dev/null
	kubectl delete namespace "$ns" --wait=false > /dev/null
}

if [ -z "${ONLY_BACKUP:-}" ]; then
# --- postgres.mode: external -----------------------------------------------------------------
NS=hadron-test-external
kubectl delete namespace "$NS" --ignore-not-found --wait > /dev/null
kubectl create namespace "$NS"
PGPASS=$(openssl rand -hex 16)
kubectl -n "$NS" create secret generic pg-admin --from-literal=password="$PGPASS"
kubectl -n "$NS" create secret generic hadron-db \
	--from-literal=url="postgres://hadron:$PGPASS@postgres:5432/hadron?sslmode=disable"
kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: apps/v1
kind: Deployment
metadata: { name: postgres }
spec:
  selector: { matchLabels: { app: postgres } }
  template:
    metadata: { labels: { app: postgres } }
    spec:
      containers:
        - name: postgres
          image: postgres:16
          env:
            - { name: POSTGRES_DB, value: hadron }
            - { name: POSTGRES_USER, value: hadron }
            - name: POSTGRES_PASSWORD
              valueFrom: { secretKeyRef: { name: pg-admin, key: password } }
          readinessProbe:
            exec: { command: ["pg_isready", "-U", "hadron", "-d", "hadron"] }
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata: { name: postgres }
spec:
  selector: { app: postgres }
  ports: [{ port: 5432 }]
YAML
kubectl -n "$NS" rollout status deploy/postgres --timeout=180s
BENCHMARKS=1
run_case "$NS" --set postgres.mode=external --set postgres.external.existingSecret=hadron-db

BENCHMARKS=

# --- postgres.mode: cnpg ---------------------------------------------------------------------
NS=hadron-test-cnpg
kubectl delete namespace "$NS" --ignore-not-found --wait > /dev/null
kubectl create namespace "$NS"
run_case "$NS" --set postgres.mode=cnpg
fi

# --- Backup to object storage, then restore into a fresh cluster ------------------------------

# ensure_plugin: the Barman Cloud plugin, and cert-manager, which issues the certificates the
# operator and the plugin talk over. Both are installed only if the cluster lacks them.
ensure_plugin() {
	if ! kubectl get crd certificates.cert-manager.io > /dev/null 2>&1; then
		say "installing cert-manager"
		kubectl apply -f "$CERT_MANAGER_MANIFEST" > /dev/null
		for d in cert-manager cert-manager-cainjector cert-manager-webhook; do
			kubectl -n cert-manager rollout status "deploy/$d" --timeout=180s
		done
	fi
	if ! kubectl get crd objectstores.barmancloud.cnpg.io > /dev/null 2>&1; then
		say "installing the Barman Cloud plugin"
		# The manifest holds Certificates, which cert-manager's webhook must admit: it can
		# refuse for a few seconds after its pod reports ready.
		i=0
		until kubectl apply -f "$BARMAN_PLUGIN_MANIFEST" > "$WORK/plugin.out" 2>&1; do
			i=$((i + 1))
			[ "$i" -lt 20 ] || { cat "$WORK/plugin.out" >&2; echo "the Barman Cloud plugin did not install" >&2; return 1; }
			sleep 3
		done
	fi
	kubectl wait --for=condition=Established crd/objectstores.barmancloud.cnpg.io --timeout=60s > /dev/null
	kubectl -n cnpg-system rollout status deploy/barman-cloud --timeout=180s
}

# wait_backups <namespace> <count>: until that many backups have completed.
wait_backups() {
	i=0
	while [ "$i" -lt 90 ]; do
		done_=$(kubectl -n "$1" get backups.postgresql.cnpg.io \
			-o jsonpath='{range .items[*]}{.status.phase}{"\n"}{end}' 2>/dev/null | grep -c '^completed$' || true)
		[ "$done_" -ge "$2" ] && return 0
		i=$((i + 1)); sleep 4
	done
	kubectl -n "$1" get backups.postgresql.cnpg.io -o wide >&2 || true
	kubectl -n "$1" get objectstores.barmancloud.cnpg.io -o yaml >&2 2> /dev/null || true
	kubectl -n "$1" logs hadron-pg-1 --all-containers --tail=40 >&2 || true
	return 1
}

# backup_restore <method> <backup namespace> <restore namespace>: a MinIO pod stands in for
# the S3 store. The source instance backs up to it with the given method; a second release in
# another namespace is created from that backup with the same method and must serve the same
# data, including the original API key.
backup_restore() {
	METHOD=$1
	NS=$2
	RNS=$3
	kubectl delete namespace "$NS" "$RNS" --ignore-not-found --wait > /dev/null
	kubectl create namespace "$NS"
	kubectl create namespace "$RNS"
	S3_KEY=$(openssl rand -hex 8)
	S3_SECRET=$(openssl rand -hex 20)
	for n in "$NS" "$RNS"; do
		kubectl -n "$n" create secret generic hadron-backup \
			--from-literal=access-key-id="$S3_KEY" --from-literal=secret-access-key="$S3_SECRET"
		kubectl -n "$n" create secret tls hadron-tls --cert="$WORK/tls.crt" --key="$WORK/tls.key"
		start_client "$n"
	done
	kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: apps/v1
kind: Deployment
metadata: { name: minio }
spec:
  selector: { matchLabels: { app: minio } }
  template:
    metadata: { labels: { app: minio } }
    spec:
      securityContext: { runAsUser: 65532, runAsGroup: 65532, fsGroup: 65532 }
      volumes:
        - { name: data, emptyDir: {} }
      initContainers:
        # A directory under the data root is a bucket.
        - name: make-bucket
          image: busybox:1.36
          command: ["mkdir", "-p", "/data/backups"]
          volumeMounts: [{ name: data, mountPath: /data }]
      containers:
        - name: minio
          image: cgr.dev/chainguard/minio:latest
          args: ["server", "/data"]
          volumeMounts: [{ name: data, mountPath: /data }]
          env:
            - name: MINIO_ROOT_USER
              valueFrom: { secretKeyRef: { name: hadron-backup, key: access-key-id } }
            - name: MINIO_ROOT_PASSWORD
              valueFrom: { secretKeyRef: { name: hadron-backup, key: secret-access-key } }
          readinessProbe:
            httpGet: { path: /minio/health/ready, port: 9000 }
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata: { name: minio }
spec:
  selector: { app: minio }
  ports: [{ port: 9000 }]
YAML
	kubectl -n "$NS" rollout status deploy/minio --timeout=180s
	S3_ENDPOINT="http://minio.$NS.svc:9000"

	say "$NS: helm install with backups on, method $METHOD"
	# shellcheck disable=SC2046
	helm install hadron "$CHART" -n "$NS" $(common_args) --set postgres.mode=cnpg $(store_args backup) \
		|| { diagnose "$NS"; exit 1; }
	# The schedule takes one backup immediately.
	wait_backups "$NS" 1 || { echo "the scheduled backup did not complete" >&2; diagnose "$NS"; exit 1; }
	echo "backup ($METHOD): the scheduled backup completed"
	got=$(kubectl -n "$NS" get backups.postgresql.cnpg.io -o jsonpath='{.items[0].spec.method}')
	[ "$got" = "$METHOD" ] || { echo "the scheduled backup used method '$got', want $METHOD" >&2; exit 1; }

	# Write data after that backup, then take a second one on demand.
	exercise "$NS" BKP || { diagnose "$NS"; exit 1; }
	SRC_KEY=$key
	SRC_SLUG=$slug
	if [ "$METHOD" = plugin ]; then
		kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata: { name: on-demand }
spec:
  cluster: { name: hadron-pg }
  method: plugin
  pluginConfiguration: { name: barman-cloud.cloudnative-pg.io }
YAML
	else
		kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata: { name: on-demand }
spec:
  cluster: { name: hadron-pg }
YAML
	fi
	wait_backups "$NS" 2 || { echo "the on-demand backup did not complete" >&2; diagnose "$NS"; exit 1; }
	echo "backup ($METHOD): the on-demand backup completed"
	# WAL archiving works too: a restore needs the WAL written after the base backup.
	kubectl -n "$NS" wait --for=condition=ContinuousArchiving clusters.postgresql.cnpg.io/hadron-pg --timeout=120s \
		> /dev/null || { echo "WAL archiving is not working" >&2; diagnose "$NS"; exit 1; }
	echo "backup ($METHOD): WAL is being archived"

	say "$RNS: helm install from the backup, method $METHOD"
	# The restored database keeps backing up, to its own folder.
	# shellcheck disable=SC2046
	helm install hadron "$CHART" -n "$RNS" $(common_args) --set postgres.mode=cnpg \
		$(store_args recovery) --set postgres.cnpg.recovery.objectStore.serverName=hadron-pg \
		$(store_args backup) --set postgres.cnpg.backup.objectStore.serverName=hadron-pg-restored \
		|| { diagnose "$RNS"; exit 1; }

	# The restored instance serves the ticket written before the backup, to the original key.
	body=$(call "$RNS" --retry 10 --retry-all-errors --retry-delay 3 --connect-timeout 5 \
		-H "X-API-Key: $SRC_KEY" "http://hadron/api/v1/projects/$SRC_SLUG/tickets/BKP-1") || true
	echo "$body" | grep -q '"title":"Smoke ticket"' \
		|| { echo "restored instance did not return the ticket: $body" >&2; diagnose "$RNS"; exit 1; }
	echo "restore ($METHOD): the restored instance serves the source's ticket to the source's API key"
	wait_backups "$RNS" 1 || { echo "the restored database did not back up" >&2; diagnose "$RNS"; exit 1; }
	echo "restore ($METHOD): the restored database backs up to its own folder"

	helm uninstall hadron -n "$RNS" --wait > /dev/null
	helm uninstall hadron -n "$NS" --wait > /dev/null
	kubectl delete namespace "$NS" "$RNS" --wait=false > /dev/null
}

store_args() { # store_args <backup|recovery>: reads METHOD and S3_ENDPOINT
	echo "--set postgres.cnpg.backup.method=$METHOD \
		--set postgres.cnpg.$1.enabled=true \
		--set postgres.cnpg.$1.objectStore.destinationPath=s3://backups/hadron \
		--set postgres.cnpg.$1.objectStore.endpointURL=$S3_ENDPOINT \
		--set postgres.cnpg.$1.objectStore.existingSecret=hadron-backup"
}

# The methods run side by side, each in its own two namespaces and its own subshell, so that
# the second adds little to the time the test takes. Each writes to a log, printed in turn.
pids=
for method in $BACKUP_METHODS; do
	case "$method" in
		barmanObjectStore) set -- hadron-test-backup hadron-test-restore ;;
		plugin) ensure_plugin; set -- hadron-test-plugin-backup hadron-test-plugin-restore ;;
		*) echo "unknown backup method: $method" >&2; exit 1 ;;
	esac
	( backup_restore "$method" "$1" "$2" ) > "$WORK/backup-$method.log" 2>&1 &
	pids="$pids $method:$!"
done
failed=
for entry in $pids; do
	method=${entry%%:*}
	wait "${entry##*:}" || failed="$failed $method"
	say "backup and restore, method $method"
	cat "$WORK/backup-$method.log"
done
[ -z "$failed" ] || { echo "backup and restore failed with:$failed" >&2; exit 1; }

say "chart installs in both database modes; backs up and restores with: $BACKUP_METHODS"
