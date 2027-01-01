// @vitest-environment jsdom
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { holdOwnerKey } from "@/lib/owner-key";
import { strictServer } from "@/test/strict-server";
import {
  useChangeDependency,
  useChangeTags,
  useCreateTicket,
  useDeleteTicket,
  useReopenTicket,
  useTicketsPaginated,
  useTransitionTicket,
  useUpdateTicket,
} from "./use-tickets";

// Every change to a ticket puts the same reads out of date.

const slug = "p";
const ticketId = "HDN-1";

const changes: [string, () => { mutateAsync: (vars: never) => Promise<unknown> }, unknown][] = [
  ["create", useCreateTicket, { slug, data: { title: "T", description: "D" } }],
  ["update", useUpdateTicket, { slug, ticketId, data: { title: "T" } }],
  ["tags", () => useChangeTags(slug, ticketId), { add: ["web"] }],
  ["transition", useTransitionTicket, { slug, ticketId, status: "ready" }],
  ["delete", useDeleteTicket, { slug, ticketId }],
  ["dependency", useChangeDependency, { slug, ticketId, direction: "blocks", other: "HDN-2", add: true }],
  ["reopen", () => useReopenTicket(slug), { ticketId, reason: "again" }],
];

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("a change to a ticket", () => {
  it.each(changes)("%s refreshes the lists, the figures and the specs' tickets, and not the specs", async (_name, useChange, vars) => {
    strictServer({ "POST /projects/{slug}/tickets/bulk/label": { results: [{ ref: ticketId, ok: true }] } });
    holdOwnerKey(slug, "hdn_owner", { name: "owner", prefix: "hdn_owner" });
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    // The key the dashboard's table really uses.
    const table = renderHook(() => useTicketsPaginated(slug, { page: "1" }, false), { wrapper });
    table.unmount();
    const tableKey = client.getQueryCache().getAll()[0].queryKey;
    const stale = [tableKey, ["tickets", slug, ticketId], ["analytics", slug, undefined], ["specs", slug, "s1", "tickets"]];
    const fresh = [["specs", slug, "s1"], ["specs", slug, "all", undefined], ["tickets", "other", "all"]];
    for (const key of [...stale, ...fresh]) client.setQueryData(key, {});

    const { result } = renderHook(() => useChange(), { wrapper });
    await act(() => result.current.mutateAsync(vars as never));

    expect(stale.map((key) => client.getQueryState(key)?.isInvalidated)).toEqual(stale.map(() => true));
    expect(fresh.map((key) => client.getQueryState(key)?.isInvalidated)).toEqual(fresh.map(() => false));
  });
});
