import { useMe } from "@/hooks/use-session";
import { useProject } from "@/hooks/use-projects";
import type { ProjectRole } from "@/lib/types";

const rank: Record<ProjectRole, number> = { viewer: 1, contributor: 2, admin: 3 };

/** What the page offers a person in a project. */
export interface May {
  /** Somebody is signed in, and what they may do is their role's. */
  signedIn: boolean;
  /** Create and edit, and run lanes. */
  work: boolean;
  /** Delete, approve, decide, and change settings and members. */
  admin: boolean;
}

/**
 * What to offer in this project. It only keeps controls away that the server
 * would refuse; the server decides. With nobody signed in everything is
 * offered, as without sign-in. Until a signed-in person's role is known,
 * nothing is.
 */
export function useMay(slug: string): May {
  const { data: me } = useMe();
  const { data: project } = useProject(slug);
  const signedIn = Boolean(me?.user) || project?.your_role !== undefined;
  if (!signedIn) return { signedIn, work: true, admin: true };
  const has = project?.your_role ? rank[project.your_role] : 0;
  return { signedIn, work: has >= rank.contributor, admin: has >= rank.admin };
}
