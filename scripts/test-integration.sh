#!/bin/sh
# Run the API integration suite against a throwaway PostgreSQL container.
#
# Needs only Docker — no local Go toolchain. The database is created fresh and
# removed afterwards, so the suite never touches a real deployment.
set -eu

NETWORK=hadron-itest
PG=hadron-itest-pg
PGPASS=itest
DSN="postgres://hadron:$PGPASS@$PG:5432/hadron_test?sslmode=disable"

cleanup() {
	docker rm -f "$PG" >/dev/null 2>&1 || true
	docker network rm "$NETWORK" >/dev/null 2>&1 || true
}
trap cleanup EXIT

cleanup
docker network create "$NETWORK" >/dev/null
docker run -d --name "$PG" --network "$NETWORK" \
	-e POSTGRES_DB=hadron_test -e POSTGRES_USER=hadron -e POSTGRES_PASSWORD="$PGPASS" \
	postgres:16 >/dev/null

printf 'waiting for postgres'
i=0
while [ "$i" -lt 60 ]; do
	if docker exec "$PG" pg_isready -U hadron -d hadron_test >/dev/null 2>&1; then
		printf ' ready\n'
		break
	fi
	printf '.'
	i=$((i + 1))
	sleep 1
done
if [ "$i" -ge 60 ]; then
	printf '\npostgres did not become ready in 60s\n' >&2
	exit 1
fi

docker run --rm --network "$NETWORK" \
	-v "$(pwd)":/app -v hadron-gomodcache:/go/pkg/mod -w /app \
	-e HADRON_TEST_DATABASE_URL="$DSN" \
	golang:1.23-alpine go test ./... -count=1 "$@"
