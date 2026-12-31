import type { PriorityLevel, Ticket } from "@/lib/types";

// A tag in the web UI is a label in the API: the same list, under the name
// people look for.

export type TicketGrouping = "none" | "priority" | "tag";

export interface TicketGroup {
  // Unique among the groups of one list, whatever a tag is called.
  key: string;
  // The tag itself for a tag's group.
  title: string;
  priority?: PriorityLevel;
  tickets: Ticket[];
}

const priorityOrder: PriorityLevel[] = ["critical", "high", "medium", "low"];

export function parseGrouping(value: string | null): TicketGrouping {
  return value === "priority" || value === "tag" ? value : "none";
}

// The tickets of each priority that has any, most urgent first. Tickets keep
// the order they came in.
export function groupByPriority(tickets: Ticket[]): TicketGroup[] {
  return priorityOrder
    .map((priority) => ({
      key: `priority:${priority}`,
      title: priority,
      priority,
      tickets: tickets.filter((t) => t.priority === priority),
    }))
    .filter((group) => group.tickets.length > 0);
}

// The tickets of each tag, by name, and the ones without a tag last. A ticket
// with several tags is in the group of each.
export function groupByTag(tickets: Ticket[]): TicketGroup[] {
  const byTag = new Map<string, Ticket[]>();
  const untagged: Ticket[] = [];
  for (const ticket of tickets) {
    const tags = new Set(ticket.labels ?? []);
    if (tags.size === 0) untagged.push(ticket);
    for (const tag of tags) {
      const group = byTag.get(tag);
      if (group) group.push(ticket);
      else byTag.set(tag, [ticket]);
    }
  }
  const groups: TicketGroup[] = [...byTag]
    .sort(([a], [b]) => a.localeCompare(b, undefined, { numeric: true }))
    .map(([tag, tagged]) => ({ key: `tag:${tag}`, title: tag, tickets: tagged }));
  if (untagged.length > 0) groups.push({ key: "untagged", title: "No tags", tickets: untagged });
  return groups;
}

// The tags in what somebody typed, which may be several with commas between,
// without the ones in `current`. A tag the project has in another case is
// taken as the project spells it, so that "Web" does not start a second group
// beside "web".
export function newTags(typed: string, current: string[], known: string[]): string[] {
  const added: string[] = [];
  for (const part of typed.split(",")) {
    const text = part.trim();
    if (!text) continue;
    const all = [...current, ...added, ...known];
    const tag = all.includes(text)
      ? text
      : (all.find((k) => k.toLowerCase() === text.toLowerCase()) ?? text);
    if (!current.includes(tag) && !added.includes(tag)) added.push(tag);
  }
  return added;
}
