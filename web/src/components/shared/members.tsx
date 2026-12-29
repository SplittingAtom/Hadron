import { useEffect, useState } from "react";
import { UserPlus, Users } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useAddMember, useMemberSearch, useMembers, useRemoveMember, useSetMemberRole } from "@/hooks/use-members";
import { useMe } from "@/hooks/use-session";
import type { Member, ProjectRole } from "@/lib/types";

// Who has which role in the project: a section of Project Settings, for its
// Admins. People and groups are Catalyst's; Hadron gives them a role here.

const ROLES: { value: ProjectRole; label: string; can: string }[] = [
  { value: "viewer", label: "Viewer", can: "reads everything" },
  { value: "contributor", label: "Contributor", can: "also creates and edits" },
  { value: "admin", label: "Project Admin", can: "also deletes, approves, and manages settings, keys and members" },
];

const selectStyle = "h-8 rounded-md border border-input bg-background px-2 text-sm disabled:opacity-50";

function RoleSelect({ label, value, disabled, onChange }: {
  label: string;
  value: ProjectRole;
  disabled?: boolean;
  onChange: (role: ProjectRole) => void;
}) {
  return (
    <select
      aria-label={label}
      className={selectStyle}
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value as ProjectRole)}
    >
      {ROLES.map((r) => (
        <option key={r.value} value={r.value}>
          {r.label}
        </option>
      ))}
    </select>
  );
}

// Two people can have one name, so a control says whose it is with the email.
const called = ({ name, email }: Pick<Member, "name" | "email">) =>
  name && email ? `${name}, ${email}` : name || email || "Unnamed";

// What waits for a yes: a removal, or a role the person takes from themselves.
type Asked = { id: string; role?: ProjectRole };

export function Members({ slug }: { slug: string }) {
  const { data: me } = useMe();
  const { data: list, isLoading, error } = useMembers(slug);
  const setRole = useSetMemberRole(slug);
  const remove = useRemoveMember(slug);
  const [asked, setAsked] = useState<Asked | null>(null);
  const refused = setRole.error ?? remove.error;
  const pending = setRole.isPending || remove.isPending;

  // Lowering or leaving your own Admin role cannot be undone by you. A Hadron
  // Admin keeps every project whatever their role in it.
  const givesUp = (m: Member) =>
    m.role === "admin" && m.kind === "person" && m.principal_id === me?.user?.id && me.user.site_role !== "admin";

  function change(m: Member, role: ProjectRole) {
    remove.reset();
    if (givesUp(m)) setAsked({ id: m.id, role });
    else setRole.mutate({ id: m.id, role });
  }

  function confirm({ id, role }: Asked) {
    setRole.reset();
    remove.reset();
    const done = { onSuccess: () => setAsked(null) };
    if (role) setRole.mutate({ id, role }, done);
    else remove.mutate(id, done);
  }

  return (
    <section aria-labelledby="members" className="space-y-3">
      <h3 id="members" className="flex items-center gap-1.5 text-sm font-medium">
        <Users aria-hidden className="h-4 w-4" />
        Members
      </h3>
      <ul className="text-xs text-muted-foreground">
        {ROLES.map((r) => (
          <li key={r.value}>
            <span className="font-medium">{r.label}</span> {r.can}.
          </li>
        ))}
      </ul>

      {isLoading && <p className="text-sm text-muted-foreground">Loading members...</p>}
      {error && (
        <p role="alert" className="text-sm text-status-error">
          {error.message}
        </p>
      )}
      {list?.length === 0 && (
        <p className="text-sm text-muted-foreground">Nobody yet. Until you add people, only Hadron Admins see this project.</p>
      )}
      {list && list.length > 0 && (
        <ul aria-label="Members of this project" className="divide-y rounded-md border">
          {list.map((m) => {
            const name = m.name || m.email || "Unnamed";
            const mine = m.principal_id === me?.user?.id;
            return (
              <li key={m.id} className="space-y-2 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">
                      {name}
                      {mine && <span className="font-normal text-muted-foreground"> (you)</span>}
                    </p>
                    <p className="truncate text-xs text-muted-foreground">
                      {m.kind === "group" ? "Catalyst group" : m.email}
                      {m.missing && ", which Catalyst no longer has: it gives nobody a role"}
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    <RoleSelect label={`Role of ${called(m)}`} value={m.role} disabled={pending} onChange={(role) => change(m, role)} />
                    <Button
                      variant="outline"
                      size="sm"
                      aria-label={`Remove ${called(m)}`}
                      disabled={pending}
                      onClick={() => {
                        setRole.reset();
                        remove.reset();
                        setAsked({ id: m.id });
                      }}
                    >
                      Remove
                    </Button>
                  </div>
                </div>
                {asked?.id === m.id && (
                  <div role="group" aria-label={`Confirm the change to ${name}`} className="flex flex-wrap items-center gap-2 text-sm">
                    <p>
                      {givesUp(m)
                        ? "You give up your own Project Admin role, and cannot take it back yourself."
                        : `${name} loses this role in the project.`}
                    </p>
                    <span className="flex gap-2">
                      <Button variant="destructive" size="sm" disabled={pending} autoFocus onClick={() => confirm(asked)}>
                        {asked.role ? "Give it up" : "Remove"}
                      </Button>
                      <Button variant="ghost" size="sm" disabled={pending} onClick={() => setAsked(null)}>
                        Cancel
                      </Button>
                    </span>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {refused && (
        <p role="alert" className="text-sm text-status-error">
          {refused.message}
        </p>
      )}

      <AddMember slug={slug} members={list ?? []} />
    </section>
  );
}

function AddMember({ slug, members }: { slug: string; members: Member[] }) {
  const [text, setText] = useState("");
  const [q, setQ] = useState("");
  const [role, setRole] = useState<ProjectRole>("contributor");
  const add = useAddMember(slug);
  const search = useMemberSearch(slug, q);

  // One search for what was typed, once typing pauses.
  useEffect(() => {
    const timer = setTimeout(() => setQ(text.trim()), 300);
    return () => clearTimeout(timer);
  }, [text]);

  const found = q.length >= 2 ? search.data : undefined;
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1">
          <label htmlFor="member-search" className="mb-1 block text-xs font-medium">
            Add a person or a group
          </label>
          <Input
            id="member-search"
            type="search"
            autoComplete="off"
            placeholder="Part of a name or an email"
            maxLength={100}
            value={text}
            onChange={(e) => {
              add.reset();
              setText(e.target.value);
            }}
          />
        </div>
        <RoleSelect label="Role to give" value={role} onChange={setRole} />
      </div>
      <div aria-live="polite" className="text-sm">
        {q.length >= 2 && search.isLoading && <p className="text-muted-foreground">Searching...</p>}
        {found?.items.length === 0 && <p className="text-muted-foreground">Nobody in Catalyst matches "{q}".</p>}
        {found?.more && <p className="text-muted-foreground">There are more matches. Type more of the name.</p>}
      </div>
      {(search.error ?? add.error) && q.length >= 2 && (
        <p role="alert" className="text-sm text-status-error">
          {(add.error ?? search.error)!.message}
        </p>
      )}
      {found && found.items.length > 0 && (
        <ul aria-label="Matches in Catalyst" className="divide-y rounded-md border">
          {found.items.map((c) => {
            const there = members.some((m) => m.kind === c.kind && m.principal_id === c.principal_id);
            return (
              <li key={`${c.kind}-${c.principal_id}`} className="flex items-center justify-between gap-2 p-2">
                <div className="min-w-0">
                  <p className="truncate text-sm">{c.name || c.email}</p>
                  <p className="truncate text-xs text-muted-foreground">{c.kind === "group" ? "Catalyst group" : c.email}</p>
                </div>
                {there ? (
                  <span className="text-xs text-muted-foreground">Already a member</span>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    aria-label={`Add ${called(c)}`}
                    disabled={add.isPending}
                    onClick={() => add.mutate({ kind: c.kind, principal_id: c.principal_id, role }, { onSuccess: () => setText("") })}
                  >
                    <UserPlus aria-hidden className="mr-1 h-4 w-4" />
                    Add
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
