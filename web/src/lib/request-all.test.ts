import { afterEach, describe, expect, it, vi } from "vitest";
import { decisions, LIST_READERS, MAX_PER_PAGE } from "./api";
import { paginate, refuse, strictServer, type Call } from "@/test/strict-server";

// Lists longer than one page, read whole.

afterEach(() => vi.unstubAllGlobals());

const ROUTE = "GET /projects/{slug}/decisions";
const numbered = (from: number, to: number) =>
  Array.from({ length: to - from }, (_, i) => ({ id: String(from + i) }));
const pageOf = (call: Call) => Number(call.query.get("page"));
const ids = async () => (await decisions.listAll("p")).map((d) => d.id);
const asText = (items: { id: string }[]) => items.map((i) => i.id);

// The stand-in server, answering when the test says so and counting how many are waiting.
function slowServer(answer: (call: Call) => unknown) {
  const server = strictServer({ [ROUTE]: answer });
  const waiting: { page: number; go: () => void }[] = [];
  const answered = globalThis.fetch;
  vi.stubGlobal("fetch", async (input: string, init?: RequestInit) => {
    const page = Number(new URL(input, "http://hadron.example.com").searchParams.get("page"));
    await new Promise<void>((go) => waiting.push({ page, go }));
    return answered(input, init);
  });
  const settle = () => new Promise((resolve) => setTimeout(resolve, 5));
  return {
    server,
    pages: () => waiting.map((w) => w.page),
    async release(page: number) {
      waiting.splice(waiting.findIndex((w) => w.page === page), 1)[0].go();
      await settle();
    },
    settle,
  };
}

describe("a list of several pages", () => {
  it("is read at most four pages at a time and keeps its order, whatever the order of the answers", async () => {
    const items = numbered(0, MAX_PER_PAGE * 6 + 7);
    const { server, pages, release, settle } = slowServer(({ query }) => paginate(items, query));
    const all = ids();
    await settle();
    expect(pages()).toEqual([1]);
    await release(1);
    expect(pages()).toEqual([2, 3, 4, 5]);
    expect(LIST_READERS).toBe(4);
    await release(5);
    expect(pages()).toEqual([2, 3, 4, 6]);
    await release(3);
    expect(pages()).toEqual([2, 4, 6, 7]);
    for (const page of [7, 6, 4, 2]) await release(page);
    expect(await all).toEqual(asText(items));
    expect(server.calls).toHaveLength(7);
    expect(server.refusals).toEqual([]);
  });

  it.each([0, 1, MAX_PER_PAGE])("of %i items takes one request", async (length) => {
    const items = numbered(0, length);
    const server = strictServer({ [ROUTE]: ({ query }: Call) => paginate(items, query) });
    expect(await ids()).toEqual(asText(items));
    expect(server.calls).toHaveLength(1);
  });

  it("fails when one page fails, and asks for no more", async () => {
    const items = numbered(0, MAX_PER_PAGE * 9);
    const { server, release, settle, pages } = slowServer((call) =>
      pageOf(call) === 3 ? refuse(500, "INTERNAL", "the database is away") : paginate(items, call.query),
    );
    const all = expect(ids()).rejects.toThrow("the database is away");
    await settle();
    await release(1);
    await release(3);
    await all;
    await release(2);
    expect(pages()).toEqual([4, 5]);
    expect(server.calls).toHaveLength(3);
  });

  it("misses nothing when an item is added at the top between two answers", async () => {
    let items = numbered(0, MAX_PER_PAGE * 3);
    const { release, settle, pages } = slowServer(({ query }) => paginate(items, query));
    const all = ids();
    await settle();
    await release(1);
    await release(3);
    items = [{ id: "new" }, ...items];
    // Page 2 now ends one item earlier than page 3 began.
    await release(2);
    while (pages().length > 0) await release(pages()[0]);
    const read = await all;
    for (const { id } of numbered(0, MAX_PER_PAGE * 3)) expect(read).toContain(id);
  });

  it("follows a list that grows by pages, and stops where one that shrinks ends", async () => {
    let items = numbered(0, MAX_PER_PAGE * 2);
    const server = strictServer({
      [ROUTE]: (call: Call) => {
        if (pageOf(call) === 2) items = numbered(0, MAX_PER_PAGE * 4);
        return paginate(items, call.query);
      },
    });
    expect(await ids()).toEqual(asText(numbered(0, MAX_PER_PAGE * 4)));

    server.calls.length = 0;
    items = numbered(0, MAX_PER_PAGE * 5);
    vi.unstubAllGlobals();
    strictServer({
      [ROUTE]: (call: Call) => {
        const answer = paginate(items, call.query);
        items = numbered(0, MAX_PER_PAGE + 1);
        return answer;
      },
    });
    expect(await ids()).toEqual(asText(numbered(0, MAX_PER_PAGE + 1)));
  });
});
