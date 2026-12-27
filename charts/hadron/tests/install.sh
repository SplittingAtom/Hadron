#!/bin/sh
# Install the chart on a real cluster in both database modes and exercise the running API.
# CI runs this on a throwaway kind cluster with the image built from the pull request.
#
#   IMAGE_REPOSITORY=hadron IMAGE_TAG=ci sh charts/hadron/tests/install.sh
#
# Needs kubectl and helm pointed at a cluster you can throw away, the image already loaded
# into it, and (for the cnpg case) the CloudNativePG operator installed. It creates and
# deletes the namespaces hadron-test-external, hadron-test-cnpg, hadron-test-backup and
# hadron-test-restore, and nothing else.
set -eu

CHART=charts/hadron
REPO=${IMAGE_REPOSITORY:?set IMAGE_REPOSITORY}
TAG=${IMAGE_TAG:?set IMAGE_TAG}
HOST=hadron.example.com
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
	call "$ns" -H "X-API-Key: $key" "http://hadron/api/v1/projects/$slug/tickets/search?q=smoke" \
		| grep -q "$code_-1" || { echo "search did not find the ticket" >&2; return 1; }
	echo "api: project, ticket and search work"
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
run_case "$NS" --set postgres.mode=external --set postgres.external.existingSecret=hadron-db

# --- postgres.mode: cnpg ---------------------------------------------------------------------
NS=hadron-test-cnpg
kubectl delete namespace "$NS" --ignore-not-found --wait > /dev/null
kubectl create namespace "$NS"
run_case "$NS" --set postgres.mode=cnpg
fi

# --- Backup to object storage, then restore into a fresh cluster ------------------------------
# A MinIO pod stands in for the S3 store. The source instance backs up to it; a second
# release in another namespace is created from that backup and must serve the same data,
# including the original API key.
NS=hadron-test-backup
RNS=hadron-test-restore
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

store_args() { # store_args <backup|recovery>
	echo "--set postgres.cnpg.$1.enabled=true \
		--set postgres.cnpg.$1.objectStore.destinationPath=s3://backups/hadron \
		--set postgres.cnpg.$1.objectStore.endpointURL=$S3_ENDPOINT \
		--set postgres.cnpg.$1.objectStore.existingSecret=hadron-backup"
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
	kubectl -n "$1" logs hadron-pg-1 --tail=40 >&2 || true
	return 1
}

say "$NS: helm install with backups on"
# shellcheck disable=SC2046
helm install hadron "$CHART" -n "$NS" $(common_args) --set postgres.mode=cnpg $(store_args backup) \
	|| { diagnose "$NS"; exit 1; }
# The schedule takes one backup immediately.
wait_backups "$NS" 1 || { echo "the scheduled backup did not complete" >&2; diagnose "$NS"; exit 1; }
echo "backup: the scheduled backup completed"

# Write data after that backup, then take a second one on demand.
exercise "$NS" BKP || { diagnose "$NS"; exit 1; }
SRC_KEY=$key
SRC_SLUG=$slug
kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata: { name: on-demand }
spec:
  cluster: { name: hadron-pg }
YAML
wait_backups "$NS" 2 || { echo "the on-demand backup did not complete" >&2; diagnose "$NS"; exit 1; }
echo "backup: the on-demand backup completed"

say "$RNS: helm install from the backup"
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
echo "restore: the restored instance serves the source's ticket to the source's API key"
wait_backups "$RNS" 1 || { echo "the restored database did not back up" >&2; diagnose "$RNS"; exit 1; }
echo "restore: the restored database backs up to its own folder"

helm uninstall hadron -n "$RNS" --wait > /dev/null
helm uninstall hadron -n "$NS" --wait > /dev/null
kubectl delete namespace "$NS" "$RNS" --wait=false > /dev/null

say "chart installs in both database modes, backs up and restores"
