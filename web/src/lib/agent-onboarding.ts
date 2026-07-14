import type { Project } from "./types";

// apiUrl returns the address agents should use to reach the API. The SPA is
// served by the API itself in production; in dev the Vite server runs on
// :18882 and proxies to the API on :18881.
function apiUrl(): string {
  const origin = window.location.origin;
  return origin.replace(/:18882$/, ":18881");
}

// buildAgentOnboarding renders a copy-paste block for a coding agent's
// prompt (CLAUDE.md, system prompt, etc.) with everything it needs to
// connect to this project and follow the expected workflow.
export function buildAgentOnboarding(project: Project, apiKey?: string | null): string {
  const url = apiUrl();
  const key = apiKey ?? "hdn_proj_...   # paste this project's API key";
  const prefix = project.code ? `${project.code}-1, ${project.code}-2, ...` : "display IDs";

  return `## Hadron Work Management

This project tracks its work in Hadron (project "${project.name}", tickets numbered ${prefix}).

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

Preferred for Claude Code — register the MCP server (16 tools; set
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

Lowest token overhead — skip MCP and use the REST API directly with curl.
Nothing is loaded into context up front; fetch the compact reference on
demand:

\`\`\`bash
curl -s ${url}/api/v1/agent-api   # full curl-first reference (~1 page)
\`\`\`

All agent endpoints live under \`${url}/api/v1/projects/${project.slug}\`
with header \`X-API-Key: $HADRON_API_KEY\`. Core loop: GET /ignite →
GET /tickets/next → POST /tickets/{id}/claim → POST .../log, .../notes,
.../criteria/{ac-id} → POST .../complete → POST .../cost.

### Workflow

1. Start every session with \`hadron ignite\` (MCP: \`hadron_ignite\`) — it briefs you on remembered project notes, your in-progress work, and the ready queue.
2. \`hadron next\` gets the highest-priority ready ticket (blocked tickets are skipped). Claim it with \`hadron claim <id>\` before working.
3. Read the linked spec (\`hadron spec <id>\`) for full context before writing code.
4. Report as you go: \`hadron note <id> "..."\`, \`hadron log <id> "..."\`, \`hadron criterion <id> ac-1 pass\`.
5. Complete with evidence — a summary is required: \`hadron done <id> --summary="what was done" --commit=SHA --verified="how it was checked"\`. Then report cost: \`hadron cost <id> --tokens-in=N --tokens-out=N --dollars=N\`.
6. Before filing new work, \`hadron search "draft title"\` — if a similar ticket exists, update or link it (\`hadron link A duplicates B\`) instead of duplicating. When creating via API, always send an Idempotency-Key header.
7. Learned a durable convention, gotcha, or decision? \`hadron remember "insight"\` — future sessions start with it.

Ticket IDs like ${project.code ? `${project.code}-7` : "HDN-7"} work everywhere a UUID does. Full guide: ${url}/api/v1/onboarding · REST reference: ${url}/api/v1/agent-api
`;
}
