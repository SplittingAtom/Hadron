# Sourced by the scripts in this folder: start `hadron serve` on the throwaway database that
# DATABASE_URL names and make a project. Sets TARGET, SLUG and HADRON_API_KEY, and adds the
# server's process to $pids.
: "${DATABASE_URL:?set DATABASE_URL to a throwaway database, or TARGET and HADRON_API_KEY to a running instance}"
HADRON=${HADRON:-bin/hadron}
TARGET=http://127.0.0.1:$PORT
# The proxy's address is where the suite says its requests come from.
PORT=$PORT CORS_ORIGINS="http://127.0.0.1:$PROXY_PORT,http://localhost:$PROXY_PORT" "$HADRON" serve > "$OUT/hadron.log" 2>&1 &
pids="$pids $!"
i=0
until curl -fsS "$TARGET/ready" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -lt 60 ] || { echo "hadron did not become ready" >&2; tail -20 "$OUT/hadron.log" >&2; exit 1; }
	sleep 0.5
done
SLUG=mcp-$$-$(date +%s)
CODE=M$(date +%s | tail -c 8)
HADRON_API_KEY=$(curl -fsS -X POST "$TARGET/api/v1/projects" -H "Origin: $TARGET" -H 'Content-Type: application/json' \
	-d "{\"name\":\"MCP tests\",\"slug\":\"$SLUG\",\"code\":\"$CODE\"}" \
	| node -pe 'JSON.parse(require("fs").readFileSync(0, "utf8")).data.api_key')
