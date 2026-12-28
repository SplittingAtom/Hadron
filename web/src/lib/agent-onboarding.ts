import type { Project } from "./types";

export type OnboardingMode = "mcp" | "rest";

// apiUrl returns the address agents should use to reach the API. The SPA is
// served by the API itself in production; in dev the Vite server runs on
// :18882 and proxies to the API on :18881.
function apiUrl(): string {
  const origin = window.location.origin;
  return origin.replace(/:18882$/, ":18881");
}

function header(project: Project): string {
  const prefix = project.code ? `${project.code}-1, ${project.code}-2, ...` : "display IDs";
  return `## Hadron Work Management

This project tracks its work in Hadron (project "${project.name}", tickets numbered ${prefix}).
`;
}

function exampleId(project: Project): string {
  return project.code ? `${project.code}-7` : "HDN-7";
}

// buildMcpOnboarding renders the MCP/CLI connection path: install the hadron
// binary, export env vars, register the MCP server with Claude Code.
function buildMcpOnboarding(project: Project, url: string, key: string): string {
  return `${header(project)}
If the \`hadron\` binary is not on PATH, install it (static, no dependencies):

\`\`\`bash
# On the Hadron host:
docker cp hadron-api:/usr/local/bin/hadron ~/.local/bin/hadron
# On other machines, download a release build:
curl -L https://github.com/SplittingAtom/Hadron/releases/latest/download/hadron-linux-amd64 \\
  -o ~/.local/bin/hadron && chmod +x ~/.local/bin/hadron
\`\`\`

Connect via environment variables:

\`\`\`bash
export HADRON_API_URL=${url}
export HADRON_PROJECT=${project.slug}
export HADRON_API_KEY=${key}
\`\`\`

Register the MCP server with Claude Code (deprecated: an MCP server at
${url}/mcp replaces this command in a coming release; 16 tools; set
HADRON_MCP_TOOLSET=worker for implementation agents or planner for
triage agents):

\`\`\`bash
claude mcp add hadron \\
  --env HADRON_API_URL=${url} \\
  --env HADRON_PROJECT=${project.slug} \\
  --env HADRON_API_KEY=$HADRON_API_KEY \\
  --env HADRON_MCP_TOOLSET=worker \\
  -- hadron mcp-server
\`\`\`

### Workflow

1. Start every session with \`hadron ignite\` (MCP: \`hadron_ignite\`) — it briefs you on remembered project notes, your in-progress work, and the ready queue.
2. \`hadron next\` gets the highest-priority ready ticket (blocked tickets are skipped). Claim it with \`hadron claim <id>\` before working.
3. Read the linked spec (\`hadron spec <id>\`) for full context before writing code.
4. Report as you go: \`hadron note <id> "..."\`, \`hadron log <id> "..."\`, \`hadron criterion <id> ac-1 pass\`.
5. Complete with evidence — a summary is required: \`hadron done <id> --summary="what was done" --commit=SHA --verified="how it was checked"\`. Then report cost: \`hadron cost <id> --tokens-in=N --tokens-out=N --dollars=N\`.
6. Before filing new work, \`hadron search "draft title"\` — if a similar ticket exists, update or link it (\`hadron link A duplicates B\`) instead of duplicating. When creating via API, always send an Idempotency-Key header.
7. Learned a durable convention, gotcha, or decision? \`hadron remember "insight"\` — future sessions start with it.

Ticket IDs like ${exampleId(project)} work everywhere a UUID does. Full guide: ${url}/api/v1/onboarding · REST reference: ${url}/api/v1/agent-api
`;
}

// buildRestOnboarding renders the curl-only connection path: no binary, no
// MCP tool schemas in context — the compact reference is fetched on demand.
function buildRestOnboarding(project: Project, url: string, key: string): string {
  return `${header(project)}
Connect via the REST API — plain curl, nothing to install, no MCP tool
schemas loaded into context:

\`\`\`bash
export HADRON_API_URL=${url}
export HADRON_PROJECT=${project.slug}
export HADRON_API_KEY=${key}
BASE="$HADRON_API_URL/api/v1/projects/$HADRON_PROJECT"
AUTH="X-API-Key: $HADRON_API_KEY"
\`\`\`

Every request: \`curl -s -H "$AUTH" ...\`; POSTs also need
\`-H "Content-Type: application/json"\`. Responses use a \`{"data": ...}\`
envelope. Fetch the compact endpoint reference (~1 page, exact request
bodies) on demand:

\`\`\`bash
curl -s $HADRON_API_URL/api/v1/agent-api
\`\`\`

### Workflow

1. Start every session with \`GET $BASE/ignite?agent=<your-id>\` — it briefs you on remembered project notes, your in-progress work, and the ready queue.
2. \`GET $BASE/tickets/next\` gets the highest-priority ready ticket (blocked tickets are skipped). Claim it: \`POST $BASE/tickets/{id}/claim\` with \`{"agent_id": "...", "agent_provider": "..."}\`.
3. Read the linked spec (\`GET $BASE/specs/<spec_id>\`) for full context before writing code.
4. Report as you go: \`POST .../log {"message": "..."}\`, \`POST .../notes {"notes": "..."}\`, \`POST .../criteria/ac-1 {"passed": true}\`.
5. Complete with evidence — a summary is required: \`POST .../complete {"summary": "...", "commit_sha": "...", "verification": "..."}\`. Then \`POST .../cost {"tokens_in": N, "tokens_out": N, "dollars": N}\` (numbers, not strings).
6. Before filing new work, \`GET $BASE/tickets/search?q=...\` — if a similar ticket exists, update or link it (\`POST .../links {"ticket_id": "...", "link_type": "duplicates"}\`) instead of duplicating. Always send an Idempotency-Key header on \`POST $BASE/tickets\`.
7. Learned a durable convention, gotcha, or decision? \`POST $BASE/memories {"body": "..."}\` — future sessions start with it.

Ticket IDs like ${exampleId(project)} work everywhere a UUID does. Full reference: ${url}/api/v1/agent-api · guide: ${url}/api/v1/onboarding
`;
}

// buildAgentOnboarding renders a copy-paste block for a coding agent's
// prompt (CLAUDE.md, system prompt, etc.) with everything it needs to
// connect to this project and follow the expected workflow.
export function buildAgentOnboarding(
  project: Project,
  apiKey: string | null | undefined,
  mode: OnboardingMode,
): string {
  const url = apiUrl();
  const key = apiKey ?? "hdn_proj_...   # paste this project's API key";
  return mode === "rest"
    ? buildRestOnboarding(project, url, key)
    : buildMcpOnboarding(project, url, key);
}
