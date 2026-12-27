// Paths and lengths of time for the activity feed's rows.

export function ticketPath(projectSlug: string, ticket: string) {
  return `/projects/${projectSlug}/tickets/${ticket}`;
}

export function lanePath(projectSlug: string, laneDisplayId: string) {
  return `/projects/${projectSlug}/lanes/${laneDisplayId}`;
}

// A length of time in the largest unit that fits: 45 s, 12 min, 3 h, 2 d.
export function formatSpan(seconds: number) {
  if (seconds < 60) return `${Math.max(0, Math.floor(seconds))} s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min`;
  if (seconds < 48 * 3600) return `${Math.floor(seconds / 3600)} h`;
  return `${Math.floor(seconds / 86400)} d`;
}
