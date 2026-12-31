import { describe, expect, it } from "vitest";
import { ticket } from "@/test/fixtures";
import { groupByPriority, groupByTag, newTags, parseGrouping } from "./tags";

const shape = (groups: ReturnType<typeof groupByTag>) =>
  groups.map((g) => [g.title, g.tickets.map((t) => t.id)]);

describe("grouping tickets", () => {
  it("puts the most urgent priority first and leaves out the empty ones", () => {
    const all = [
      ticket({ id: "a", priority: "low" }),
      ticket({ id: "b", priority: "critical" }),
      ticket({ id: "c", priority: "low" }),
    ];
    expect(shape(groupByPriority(all))).toEqual([["critical", ["b"]], ["low", ["a", "c"]]]);
  });

  it("lists a ticket under each of its tags, and untagged tickets last", () => {
    const all = [
      ticket({ id: "a" }),
      ticket({ id: "b", labels: ["web", "p10", "web"] }),
      ticket({ id: "c", labels: ["p2"] }),
      ticket({ id: "d", labels: null as unknown as string[] }),
    ];
    expect(shape(groupByTag(all))).toEqual([
      ["p2", ["c"]],
      ["p10", ["b"]],
      ["web", ["b"]],
      ["No tags", ["a", "d"]],
    ]);
  });

  it("keeps a tag called 'No tags' apart from the tickets without one", () => {
    const groups = groupByTag([ticket({ id: "a", labels: ["No tags"] }), ticket({ id: "b" })]);
    expect(new Set(groups.map((g) => g.key)).size).toBe(2);
  });

  it("takes only the groupings there are from the address", () => {
    expect(["priority", "tag", "colour", null].map(parseGrouping)).toEqual([
      "priority", "tag", "none", "none",
    ]);
  });
});

describe("tags somebody typed", () => {
  it("splits at commas and drops blanks and repeats", () => {
    expect(newTags(" web, ,api,web ", ["api"], [])).toEqual(["web"]);
  });

  it("takes the project's spelling, unless the exact tag exists", () => {
    expect(newTags("WEB", [], ["web"])).toEqual(["web"]);
    expect(newTags("WEB", [], ["web", "WEB"])).toEqual(["WEB"]);
    expect(newTags("Web", ["web"], [])).toEqual([]);
  });
});
