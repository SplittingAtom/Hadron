import { useMe } from "@/hooks/use-session";
import { useProject } from "@/hooks/use-projects";
import type { ProjectRole } from "@/lib/types";

const rank: Record<ProjectRole, number> = { viewer: 1, contributor: 2, admin: 3 };

/** What the page offers a person in a project. */
export interface May {
  /** Somebody is signed in, and what they may do is their role's. */
  signedIn: boolean;
  /** Somebody signed in with a role here, who may have API keys of their own. */
  keys: boolean;
  /** Create and edit, and run lanes. */
  work: boolean;
  /** Delete, approve, decide, and change settings and members. */
  admin: boolean;
  /** A signed-in Hadron Admin: archive, restore and delete the project. */
  site: boolean;
}

/**
 * What to offer in this project. It only keeps controls away that the server
 * would refuse; the server decides. With nobody signed in everything is
 * offered, as without sign-in. Until a signed-in person's role is known,
 * nothing is. An archived project is read-only for everybody.
 */
export function useMay(slug: string): May {
  const { data: me } = useMe();
  const { data: project } = useProject(slug, 10_000);
  const signedIn = Boolean(me?.user) || project?.your_role !== undefined;
  const inUse = !project?.archived_at;
  if (!signedIn) return { signedIn, keys: false, work: inUse, admin: inUse, site: false };
  const has = project?.your_role ? rank[project.your_role] : 0;
  return {
    signedIn,
    keys: inUse && has >= rank.viewer,
    work: inUse && has >= rank.contributor,
    admin: inUse && has >= rank.admin,
    site: me?.user?.site_role === "admin",
  };
}
