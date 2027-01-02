#!/bin/sh
# Measure what the MCP server costs an agent in tokens, and fail when a target of
# Specs/Hadron-MCP-server.md is exceeded. See measure.mjs.
#
# Against a server started for the run, on a throwaway database, in a project it fills:
#   DATABASE_URL=postgres://... HADRON=bin/hadron sh test/mcp/measure.sh
# Against an instance that is running. This takes the project's next ready task and completes it:
#   TARGET=https://hadron.example.com SLUG=<project> HADRON_API_KEY=... sh test/mcp/measure.sh
#
# The first form also writes its figure as a benchmark result (test/bench/README.md) when BENCH_OUT
# names a file; BENCH_VERSION is the commit that was built.
#
# Needs node, and curl for the first form.
set -eu

TOKENIZER=4.1.2 # gpt-tokenizer: a change of version is a change of the ruler
HERE=$(cd "$(dirname "$0")" && pwd)
PORT=${PORT:-18993}
PROXY_PORT=$PORT
OUT=${OUT:-$(mktemp -d)}

pids=
cleanup() { for p in $pids; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT INT TERM

SEED=
if [ -z "${TARGET:-}" ]; then
	. "$HERE/start-server.sh"
	SEED=--seed
fi
npm install --silent --no-save --prefix "$OUT" "gpt-tokenizer@$TOKENIZER" >/dev/null
export TARGET SLUG HADRON_API_KEY
TOKENIZER_DIR=$OUT node "$HERE/measure.mjs" $SEED
