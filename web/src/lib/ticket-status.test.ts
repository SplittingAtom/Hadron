import { describe, expect, it } from "vitest";
import {
  allTicketStatuses,
  closedTicketStatuses,
  isClosed,
  openTicketStatuses,
  statusLabel,
  ticketTransitions,
} from "./ticket-status";

describe("ticket statuses", () => {
  it("counts done and cancelled as closed, and nothing else", () => {
    expect(closedTicketStatuses).toEqual(["done", "cancelled"]);
    expect(isClosed("done")).toBe(true);
    expect(isClosed("cancelled")).toBe(true);
    for (const status of openTicketStatuses) {
      expect(isClosed(status)).toBe(false);
    }
    expect([...openTicketStatuses, ...closedTicketStatuses].sort()).toEqual([...allTicketStatuses].sort());
  });

  it("lets every open status be cancelled", () => {
    for (const status of openTicketStatuses) {
      expect(ticketTransitions[status]).toContain("cancelled");
    }
  });

  it("offers no move out of a closed status", () => {
    expect(ticketTransitions.done).toEqual([]);
    expect(ticketTransitions.cancelled).toEqual([]);
  });

  it("has a list of moves for every status, each to another status", () => {
    expect(Object.keys(ticketTransitions).sort()).toEqual([...allTicketStatuses].sort());
    for (const status of allTicketStatuses) {
      for (const target of ticketTransitions[status]) {
        expect(allTicketStatuses).toContain(target);
        expect(target).not.toBe(status);
      }
    }
  });

  // The table is the server's (ticket-transitions.json, held to
  // models.ValidTicketTransitions by a Go test). These are the three moves the
  // hand-written table had wrong.
  it("sends blocked and sent-back work to ready, and nothing back to the backlog", () => {
    expect(ticketTransitions.blocked).toContain("ready");
    expect(ticketTransitions.changes_requested).toContain("ready");
    expect(ticketTransitions.ready).not.toContain("backlog");
  });

  it("labels a status in words", () => {
    expect(statusLabel("changes_requested")).toBe("changes requested");
    expect(statusLabel("cancelled")).toBe("cancelled");
  });
});
