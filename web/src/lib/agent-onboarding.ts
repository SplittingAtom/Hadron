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

// buildMcpOnboarding renders the MCP connection: one command, nothing to
// install. The server itself tells the agent how to work.
function buildMcpOnboarding(project: Project, url: string, key: string): string {
  return `${header(project)}
Connect over MCP. For Claude Code:

\`\`\`bash
export HADRON_API_KEY=${key}
claude mcp add --transport http hadron ${url}/mcp \\
  --header "Authorization: Bearer $HADRON_API_KEY"
\`\`\`

Any other MCP client: Streamable HTTP at ${url}/mcp, with the header
\`Authorization: Bearer <key>\` (or \`X-API-Key: <key>\`).

### Workflow

1. Start every session with \`hadron_brief\`.
2. Claim work with \`hadron_take\` before you start on it: the next ready ticket, or one you name.
3. Report as you go with \`hadron_report\`: progress, criteria results, cost, a milestone, or being blocked.
4. A choice that is the owner's to make is a \`hadron_decision\`.
5. Finish with \`hadron_complete\`: a summary and evidence.
6. Learned a durable convention or gotcha? \`hadron_remember\`: later sessions start with it.

\`hadron_read\` reads any record by its reference, such as ${exampleId(project)}, and \`hadron_find\` searches. Full guide: ${url}/api/v1/onboarding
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
