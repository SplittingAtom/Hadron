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

  it("labels a status in words", () => {
    expect(statusLabel("changes_requested")).toBe("changes requested");
    expect(statusLabel("cancelled")).toBe("cancelled");
  });
});
