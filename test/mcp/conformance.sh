#!/bin/sh
# Run the official MCP conformance suite against Hadron's MCP endpoint, at the revision the server
# targets. Exits with the suite's status: non-zero when a check fails that is not listed, with its
# reason, in not-applicable.yml.
#
# Against a server started for the run, on a throwaway database:
#   DATABASE_URL=postgres://... HADRON=bin/hadron sh test/mcp/conformance.sh
# Against an instance that is running, with a key of one of its projects (nothing is written):
#   TARGET=https://hadron.example.com HADRON_API_KEY=... sh test/mcp/conformance.sh
#
# Needs node, and curl for the first form.
set -eu

SUITE=0.2.0
REVISION=2026-07-28
HERE=$(cd "$(dirname "$0")" && pwd)
PORT=${PORT:-18991}
PROXY_PORT=${PROXY_PORT:-18992}
OUT=${OUT:-$(mktemp -d)}

pids=
cleanup() { for p in $pids; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT INT TERM

if [ -z "${TARGET:-}" ]; then
	. "$HERE/start-server.sh"
fi

TARGET=$TARGET HADRON_API_KEY=$HADRON_API_KEY PROXY_PORT=$PROXY_PORT node "$HERE/key-proxy.mjs" &
pids="$pids $!"
sleep 1

npx --yes "@modelcontextprotocol/conformance@$SUITE" server \
	--url "http://127.0.0.1:$PROXY_PORT/mcp" --spec-version "$REVISION" \
	--expected-failures "$HERE/not-applicable.yml" --output-dir "$OUT"
