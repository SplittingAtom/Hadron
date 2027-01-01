import { parseGrouping, type TicketGrouping } from "@/lib/tags";
import { allTicketStatuses, allTicketTypes } from "@/lib/ticket-status";
import type { TicketStatus, TicketType } from "@/lib/types";

// What the dashboard's ticket table shows, as its address says it:
// /projects/<slug>?search=login&status=done&page=2. So Back, Forward, a reload
// and a link somebody sends all find the same tickets.

export interface TicketView {
  search: string;
  status: TicketStatus | "all";
  type: TicketType | "all";
  /** A sub-project's slug, or "all". Only the project's list tells whether it exists. */
  subProject: string;
  hideClosed: boolean;
  group: TicketGrouping;
  page: number;
}

const known = <T extends string>(values: T[], asked: string | null): T | "all" =>
  values.find((value) => value === asked) ?? "all";

/** Reads an address. A value it does not know counts as not given. */
export function readTicketView(params: URLSearchParams): TicketView {
  const page = params.get("page") ?? "";
  return {
    search: (params.get("search") ?? "").trim(),
    status: known(allTicketStatuses, params.get("status")),
    type: known(allTicketTypes, params.get("type")),
    subProject: params.get("sub_project") || "all",
    hideClosed: params.get("closed") !== "shown",
    group: parseGrouping(params.get("group")),
    page: /^[1-9]\d{0,6}$/.test(page) ? Number(page) : 1,
  };
}

/**
 * The address after a change. What is as it starts out is left out of it, and a
 * change to anything but the page goes back to the first page.
 */
export function changeTicketView(params: URLSearchParams, change: Partial<TicketView>): URLSearchParams {
  const view = { ...readTicketView(params), page: 1, ...change };
  const next = new URLSearchParams(params);
  const write = (name: string, value: string | false) => (value ? next.set(name, value) : next.delete(name));
  write("search", view.search.trim());
  write("status", view.status !== "all" && view.status);
  write("type", view.type !== "all" && view.type);
  write("sub_project", view.subProject !== "all" && view.subProject);
  write("closed", !view.hideClosed && "shown");
  write("group", view.group !== "none" && view.group);
  write("page", view.page > 1 && String(view.page));
  return next;
}
