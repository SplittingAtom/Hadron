# Hadron sign-in and roles

The requirement for signing in to Hadron and for roles (HDN-135). Approved by the project's owner on
2026-12-28. Section numbers and requirement ids are those tickets refer to. Source: Hadron v0.3.0.

People sign in to the Hadron web UI with their Catalyst account and see only the projects they have
been given. Site roles say who runs Hadron; project roles say what a person can do in a project.
Anyone with access can make an API key that carries no more than their own rights.

Sign-in is a setting. With it off, Hadron works as it does today, which is how the free Docker
Compose edition runs.

## 1. What exists today

| Fact | Source |
|---|---|
| Hadron has no users. A key belongs to one project and is an `agent` or an `owner` key. | `migrations/009`, `011` |
| Reads need no key unless `REQUIRE_API_KEY` is set. That setting also locks out the web UI, which sends no key. | `internal/api/middleware/auth.go` |
| A write needs a key, or an `Origin` header that matches the server. The code itself calls that "a guardrail for a trusted network, not a security boundary". | same, `originChecker` |
| So anyone who can reach Hadron can read every project and, by sending that header, create or delete projects and create agent keys. | same; `internal/api/router.go` |
| Any project's key can create a new project. | `RequireAnyKeyOrBrowser` |
| Deciding a gate, reopening a ticket and changing an agent cap need an owner key, which the web UI asks for and holds in memory. | `RequireOwnerKey`; `web/src/lib/owner-key.ts` |
| A project holds at most 10 keys. | `internal/api/router.go` |
| Who did something is free text in every table (`author`, `assigned_to`, `decided_by` and others). | `migrations/001`, `016`, `017` |
| `/mcp` always needs a key, as a bearer token or `X-API-Key`. | `internal/api/middleware/mcp.go` |
| Catalyst has an OAuth authorization server: authorization code with PKCE, tokens bound to one registered address, introspection that returns the person and their groups. | Catalyst's documentation |
| Its tokens never carry super admin, and deactivating a person ends their connections. | same |

## 2. Scope

**In:** sign-in through Catalyst, site and project roles, membership by person or group, personal and
project-owned keys, a provisioning key, a read-only MCP tool set, attribution, an audit log, archiving
projects, and a staged rollout.

**Out of version 1:**

- Roles on sub-projects. Access is per project; a sub-project only groups work.
- Signing in to `/mcp` with a Catalyst token. It is wanted later, but such a token
  names a person and not a project, and Hadron's MCP server takes its project from the key. It needs
  its own design. Keys remain the way into `/mcp`.
- Other identity providers directly. An organization connects its provider to Catalyst.
- Custom roles, notifications, and rewriting who did what in old records.

## 3. What was agreed

By the owner, 2026-12-28.

| # | Decision |
|---|---|
| A1 | Catalyst is the user management. Site roles are **Hadron Admin** and **Hadron User**. Admins create and delete projects and change Hadron's settings. |
| A2 | Project roles are **Admin** (anything in the project), **Contributor** (creates and edits) and **Viewer** (reads). |
| A3 | Every user can create API keys scoped to a project. |
| 1 | Hadron Admins see every project, and that access is logged. |
| 2 | Catalyst groups decide the site role. Project roles are kept in Hadron and given to a person or a Catalyst group. |
| 3 | A personal key never does more than its creator can do at that moment. It stops working when the creator loses access. |
| 4 | Gates and reopening belong to Project Admins who are signed in as a person. No key can do either. |
| 5 | Project-owned keys exist beside personal ones. Only Project Admins create them, and they outlive the person who did. |
| 6 | Sign-in is a setting, so the Compose edition works without Catalyst. |
| 7 | Contributors also edit specs, decisions and notes, and run lanes. Settings, members, project-owned keys and gates stay with Project Admins. |

## 4. Signing in

### 4.1 Choice of mechanism

**Hadron is an OAuth client of Catalyst's authorization server.** The alternative was a session cookie
shared across a parent domain. OAuth works with any hostnames, shares no secret between the two
products, and gives Hadron a token only Hadron can use in place of the person's full Catalyst session.

### 4.2 Flow

```mermaid
sequenceDiagram
    participant B as Browser
    participant H as Hadron
    participant C as Catalyst
    B->>H: open a page, no session
    H-->>B: redirect to Catalyst (PKCE, state)
    B->>C: sign in (password or Microsoft)
    C-->>B: back to Hadron with a one-time code
    B->>H: /auth/callback
    H->>C: exchange the code, then introspect the token
    C-->>H: person and groups
    H-->>B: Hadron session cookie, page they asked for
```

### 4.3 Requirements

- **R-SIGN-1.** Hadron uses authorization code with PKCE (S256), a single-use `state`, and checks the
  returned `iss`. It asks for the `read` scope: it needs to know who the person is, not to act in
  Catalyst for them.
- **R-SIGN-2.** Catalyst's tokens stay on the server, encrypted at rest. The browser gets an opaque
  Hadron session cookie: `HttpOnly`, `Secure`, `SameSite=Lax`, for Hadron's host only. Hadron stores
  the session's hash.
- **R-SIGN-3.** A session ends after 8 hours without use and after 12 hours in any case. Both are
  settings. Signing out ends the session in Hadron and revokes its Catalyst token.
- **R-SIGN-4.** Hadron rechecks the person and their groups with Catalyst at most 60 seconds after the
  last check. A deactivated person, or one removed from the Hadron groups, loses access within that
  time.
- **R-SIGN-5.** A state-changing request with a session cookie must come from Hadron's own origin and
  carry a custom header. Neither replaces the session, as the `Origin` check does today.
- **R-SIGN-6.** After sign-in the person returns to the page they asked for. Only paths on Hadron's own
  host are accepted.
- **R-SIGN-7.** If sign-in is switched on and its settings are missing or wrong, Hadron refuses to
  start. It never falls back to open access.
- **R-SIGN-8.** Identity sits behind one internal interface with Catalyst as its only implementation.

## 5. Roles

### 5.1 Site roles

- **R-SITE-1.** Members of the Catalyst group **Hadron Administrators** are Hadron Admins. Members of
  **Hadron Users** are Hadron Users. Anyone in neither is refused at sign-in, with a page that says who
  to ask. The groups are named by id in Hadron's settings, so renaming one changes nothing.
- **R-SITE-2.** The first Admin is whoever Catalyst puts in the Administrators group. There is no local
  account and no default password. `hadron admin recover`, run by the server's operator, gives one
  named person the Admin role for one hour and writes it to the audit log. It does not help while
  Catalyst is down, because that person must still sign in.
- **R-SITE-3.** Hadron Admins have the Project Admin role in every project. A visit to a project they
  are not a member of is logged once per session and project.

### 5.2 Project roles

| Action | Viewer | Contributor | Project Admin | Hadron Admin |
|---|---|---|---|---|
| Read tickets, specs, lanes, decisions, analytics; export CSV | ✓ | ✓ | ✓ | ✓ |
| Create a personal key | read-only | ✓ | ✓ | ✓ |
| Create and edit tickets, specs, decisions, notes, sub-projects | | ✓ | ✓ | ✓ |
| Run lanes, waves, runs and deploy records; submit a gate | | ✓ | ✓ | ✓ |
| Delete tickets, specs and sub-projects | | | ✓ | ✓ |
| Approve a spec | | | ✓ | ✓ |
| Decide a gate, reopen a ticket, change an agent cap | | | ✓ | ✓ |
| Members, project settings, project-owned keys, all keys' revocation | | | ✓ | ✓ |
| Create, archive, restore and delete projects | | | | ✓ |
| Provisioning keys, Hadron settings, the site audit log | | | | ✓ |

**Deleting** and **approving a spec** are for Project Admins only (decision 8). An agent can move a spec
to approved with a key today, although Hadron's own instructions call approval a person's decision.

- **R-ROLE-1.** A person's role in a project is the highest of the one given to them directly and those
  given to their groups.
- **R-ROLE-2.** One policy function answers "may this caller do this action in this project". Every
  route declares its action. A test walks the router and fails on a route that declares none.
- **R-ROLE-3.** A project the caller cannot see answers `404`, the same as one that does not exist. An
  action beyond their role answers `403` and names the role needed.
- **R-ROLE-4.** A project may have no Admin of its own. Hadron Admins see it listed as such and can
  appoint one.

### 5.3 Members

- **R-MEM-1.** A Members page in Project Settings lists people and groups with their role, and adds,
  changes and removes them.
- **R-MEM-2.** Adding uses a search over Catalyst's people and groups. Hadron keeps a
  copy of the id, name and email of people it has seen, and never sends that list anywhere.

### 5.4 Reads that cross projects

- **R-READ-1.** `GET /projects`, `/activity` and `/suggestions` return only the caller's projects.
- **R-READ-2.** `/metrics` carries project names. With sign-in required, it needs its token.
- **R-READ-3.** `/health`, `/ready`, `/version`, `/onboarding`, `/agent-api` and `/openapi.json` stay
  public. A test holds that they contain no project data.

## 6. API keys

### 6.1 Three kinds

| | Personal | Project-owned | Provisioning |
|---|---|---|---|
| Created by | Any member | Project Admin | Hadron Admin |
| Reach | One project | One project | Creates projects, nothing else |
| Rights | Its access level, never above the creator's current role | Viewer or Contributor | Create a project and its first project-owned key |
| Ends when | Creator loses access, expiry, revoked | Expiry, revoked | Expiry, revoked |
| Made for | A person's own agent | Agents a team shares | Setting up projects from a script |

- **R-KEY-1.** A key has an access level, Viewer or Contributor. **No key has Admin rights**, not even a
  Project Admin's: keys are held by agents, and decision 4 depends on it.
- **R-KEY-2.** A personal key's rights are worked out on each request from its level and its creator's
  role, so a demotion takes effect with no change to the key. Losing access suspends the key, and
  regaining it restores the key.
- **R-KEY-3.** A key is shown once. Personal keys expire after 90 days by default and 365 at most.
- **R-KEY-4.** The limit of 10 keys per project becomes 10 personal keys per person and project, and 50
  project-owned keys per project. Both are settings.
- **R-KEY-5.** People see and revoke their own keys. Project Admins see and revoke every key of the
  project, with its owner and when it was last used.
- **R-KEY-6.** A provisioning key can also revoke the keys it created. It cannot read any project.

### 6.2 What changes for existing keys

With sign-in off, nothing changes. When sign-in is required:

- Existing agent keys become project-owned Contributor keys and keep working for tickets, specs and
  lanes, over REST and MCP.
- They **lose** what is now a Project Admin's: changing project settings, managing keys, deleting, and
  creating projects. Automation that does any of these must move first.
- **Owner keys stop deciding gates and reopening tickets**, and become Contributor keys. The web UI no
  longer asks for one; the signed-in person's role is enough.

### 6.3 MCP

- **R-MCP-1.** A fourth tool set, `reader`: `hadron_brief`, `hadron_read` and `hadron_find`. Viewer
  keys always carry it.
- **R-MCP-2.** Every tool checks the same policy as REST. A tool set decides what an agent is shown and
  is never the control.
- **R-MCP-3.** The existing three sets keep their tools and token targets. This changes the MCP server
  spec (HDN-S4), which must be updated first, with a measured target for `reader`.

## 7. Records and audit

- **R-AUD-1.** New records carry the person's id beside today's text. A personal key's work reads
  "agent-name for Ada"; a project-owned key's reads as the key's name. Old records are not changed.
- **R-AUD-2.** An audit log, append-only through the application, records: sign-in, refusal and
  sign-out; membership and role changes; keys created, rotated and revoked; project creation, archive,
  restore and deletion; settings changes; gate decisions; reopening; and Hadron Admin visits (R-SITE-3).
  Never a key, token or session value.
- **R-AUD-3.** Project Admins see their project's entries, Hadron Admins see all. Entries are kept for
  365 days, a setting, and pruned by a CronJob. They survive the deletion of their project.
- **R-PROJ-1.** A Hadron Admin archives a project before deleting it. An archived project is read-only
  and hidden from lists. Deleting asks for the project's name and cannot be undone.

## 8. Failure and edge cases

| Case | What happens |
|---|---|
| Catalyst cannot be reached | Nobody new signs in. Project-owned keys keep working. Sessions and personal keys rely on the last good check for up to 1 hour (decision 9), then are refused. |
| Catalyst answers "inactive" | The session ends at once. Catalyst gives the same answer for a revoked token and an internal error of its own, so a fault there can sign people out. |
| Person leaves | Access and personal keys stop within 60 seconds of Catalyst deactivating them. Their records and the project-owned keys they made remain. |
| Person removed only from Microsoft Entra | They keep access until deactivated in Catalyst, because the provider does not tell Catalyst. |
| Person changes groups | Applies at the next check, within 60 seconds. |
| Group deleted in Catalyst | It matches nobody. The Members page marks it as missing. |
| Project moved between instances | Members and personal keys are left out of the export, because their ids belong to one Catalyst. Project-owned keys move as today. |
| Work only some members may see | Anyone with access to the Hadron project can read its tickets. Real privacy needs its own Hadron project. |

## 9. Configuration and data

**Settings.** `HADRON_AUTH_MODE` takes one of three values:

| Mode | Behaviour |
|---|---|
| `off` (default) | As today. |
| `optional` | Sign-in works and signed-in people are held to their role. Requests with neither a session nor a key still pass as today and are counted by route and client. |
| `required` | Every request needs a session or a key. The `Origin` rule no longer allows a write. |

Also: Catalyst's address, client id, resource address, the two group ids, a service-account key for looking people up
and an encryption key, the last two from a Kubernetes Secret. The Helm chart gains these values and
lets the pod reach Catalyst.

**Data**, in additive and reversible migrations: `users`, `sessions`, `project_members`, `audit_log`
and `provisioning_keys`; on `project_api_keys`, the owning person and the access level; on `projects`,
when it was archived; on records with an actor, the person's id.

**No background work in the API process**, as the repo requires. Checks happen during requests; pruning
is a CronJob.

## 10. Phases

Each phase ships on its own and leaves existing projects working.

| Phase | Contents | Done when |
|---|---|---|
| **P1 Identity** | Mode setting, sign-in, sessions, site roles, users table, audit log. | Someone signs in through Catalyst with a password and with Microsoft; someone in neither group is refused; a deactivated person is out within 60 seconds. With mode `off`, the existing test suite passes unchanged. |
| **P2 Roles** | Policy function on every route, Members page, filtered lists, gates and reopening by role, archiving. | A generated test tries every route as each role, a non-member and an anonymous caller, and matches the table in 5.2. |
| **P3 Keys** | Personal, project-owned and provisioning keys; the `reader` tool set; attribution. | Demoting a person narrows their key on its next check. No key of any kind decides a gate. |
| **P4 Enforcement** | `required` mode, report of unsigned callers, operator's guide, security review. | A week in `optional` mode shows no unknown callers; `required` is on; an unsigned read and a write with a forged `Origin` are both refused. |

**Not before P4** does this protect anything: in `optional` mode an unsigned caller can still do what
they can today.

## 11. The last four decisions

By the owner, 2026-12-28.

| # | Decision |
|---|---|
| 8 | Only Project Admins delete tickets, specs and sub-projects, and approve specs. Contributors can cancel a ticket. |
| 9 | When Catalyst is down, sessions and personal keys work for 1 hour after the last good check. It is a setting. Project-owned keys are not affected. |
| 10 | In `required` mode, existing keys lose settings, key management, deletion and project creation (6.2). |
| 11 | The sign-in code lives in the public MIT repository, in the one codebase. |
