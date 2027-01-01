import { describe, expect, it } from "vitest";
import { changeTicketView, readTicketView, type TicketView } from "./ticket-view";

const read = (query: string) => readTicketView(new URLSearchParams(query));
const change = (query: string, to: Partial<TicketView>) => changeTicketView(new URLSearchParams(query), to).toString();

const first: TicketView = { search: "", status: "all", type: "all", subProject: "all", hideClosed: true, group: "none", page: 1 };

describe("the address of the ticket table", () => {
  it("says everything the table shows", () => {
    expect(read("search=log+in&status=done&type=bug&sub_project=api&closed=shown&group=tag&page=3")).toEqual({
      search: "log in", status: "done", type: "bug", subProject: "api", hideClosed: false, group: "tag", page: 3,
    });
  });

  it.each(["", "search=+&status=nope&type=Bug&sub_project=&closed=1&group=x&page=0", "page=-1", "page=2.5", "page=two", "status=all"])(
    "ignores what it does not know: %s",
    (query) => {
      expect(read(query)).toEqual(first);
    },
  );

  it("leaves out what is as it starts out", () => {
    expect(change("status=done&page=2&search=x", first)).toBe("");
    expect(change("", { search: " login ", status: "ready", hideClosed: false })).toBe("search=login&status=ready&closed=shown");
  });

  it("goes back to the first page when anything but the page changes", () => {
    expect(change("status=done&page=4", { page: 5 })).toBe("status=done&page=5");
    expect(change("status=done&page=4", { type: "bug" })).toBe("status=done&type=bug");
  });

  it("drops a value it does not know and keeps what is not its own", () => {
    expect(change("status=nope&from=mail", { type: "bug" })).toBe("from=mail&type=bug");
  });
});
