// @vitest-environment jsdom
import { afterEach, beforeAll, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { Markdown } from "./markdown";
import { TextWithReferences, TicketReferenceLink } from "./ticket-references";
import { loadMarkdown } from "@/lib/markdown-part";
import { splitReferences } from "@/lib/ticket-references";
import type { TicketReference } from "@/lib/types";

// With the renderer here, Markdown renders at once.
beforeAll(async () => void (await loadMarkdown()));
afterEach(cleanup);

const seven: TicketReference = {
  display_id: "HDN-7",
  ticket_id: "t-7",
  title: "Seventh",
  status: "in_review",
};
const eight: TicketReference = {
  display_id: "HDN-8",
  ticket_id: "t-8",
  title: "Eighth",
  status: "done",
  deleted: true,
};
const references = [seven, eight];

function links() {
  return screen.queryAllByRole("link").map((a) => `${a.textContent}>${a.getAttribute("href")}`);
}

describe("splitReferences", () => {
  it("returns the text whole when nothing was resolved", () => {
    expect(splitReferences("see HDN-7", undefined)).toEqual(["see HDN-7"]);
    expect(splitReferences("see HDN-7", [])).toEqual(["see HDN-7"]);
    expect(splitReferences("", references)).toEqual([""]);
  });

  it("cuts the text at each resolved reference", () => {
    expect(splitReferences("HDN-7 then HDN-8.", references)).toEqual([seven, " then ", eight, "."]);
    expect(splitReferences("(HDN-7)", references)).toEqual(["(", seven, ")"]);
  });

  it("leaves a display id the server did not resolve as text", () => {
    expect(splitReferences("HDN-9 and HDN-7", references)).toEqual(["HDN-9 and ", seven]);
    expect(splitReferences("only HDN-9", references)).toEqual(["only HDN-9"]);
  });

  it("matches whole words in capitals only, and not inside a URL", () => {
    for (const text of [
      "HDN-72",
      "XHDN-7",
      "xHDN-7",
      "HDN-7x",
      "HDN-7_a",
      "hdn-7",
      "https://example.com/tickets/HDN-7",
      "see https://example.com/HDN-7?x=1 there",
    ]) {
      expect(splitReferences(text, references)).toEqual([text]);
    }
    expect(splitReferences("https://example.com/HDN-7 HDN-7", references)).toEqual([
      "https://example.com/HDN-7 ",
      seven,
    ]);
  });
});

describe("TicketReferenceLink", () => {
  it("links to the ticket page, coloured from the theme, with the title and status as a tooltip", () => {
    render(
      <MemoryRouter>
        <TicketReferenceLink slug="hadron" reference={seven} />
      </MemoryRouter>,
    );
    const link = screen.getByRole("link", { name: "HDN-7" });
    expect(link.getAttribute("href")).toBe("/projects/hadron/tickets/HDN-7");
    expect(link.getAttribute("title")).toBe("Seventh (in review)");
    expect(link.className).toContain("text-primary");
    expect(link.className).not.toContain("line-through");
  });

  it("strikes through a deleted ticket and says so", () => {
    render(
      <MemoryRouter>
        <TicketReferenceLink slug="hadron" reference={eight} />
      </MemoryRouter>,
    );
    const link = screen.getByRole("link", { name: "HDN-8" });
    expect(link.getAttribute("title")).toBe("Eighth (deleted)");
    expect(link.className).toContain("line-through");
  });
});

describe("TextWithReferences", () => {
  it("renders resolved references as links and everything else as text", () => {
    const { container } = render(
      <MemoryRouter>
        <span>
          <TextWithReferences
            slug="hadron"
            text="Same cause as HDN-7, not HDN-9 <b>bold</b>"
            references={references}
          />
        </span>
      </MemoryRouter>,
    );
    expect(container.textContent).toBe("Same cause as HDN-7, not HDN-9 <b>bold</b>");
    expect(links()).toEqual(["HDN-7>/projects/hadron/tickets/HDN-7"]);
    expect(container.querySelector("b")).toBeNull();
  });

  it("renders plain text when there are no references", () => {
    const { container } = render(
      <MemoryRouter>
        <TextWithReferences slug="hadron" text="HDN-7 unresolved" />
      </MemoryRouter>,
    );
    expect(container.textContent).toBe("HDN-7 unresolved");
    expect(links()).toEqual([]);
  });
});

describe("Markdown with references", () => {
  const text = [
    "# About HDN-7",
    "",
    "Follows **HDN-7** and HDN-8, not HDN-9.",
    "",
    "- item HDN-7",
    "",
    "Inline `HDN-7` stays code. [HDN-7 docs](https://example.com/docs) stays the author's link.",
    "",
    "```",
    "HDN-7 in a block",
    "```",
  ].join("\n");

  it("links references in text, headings, emphasis and lists", () => {
    const { container } = render(
      <MemoryRouter>
        <Markdown slug="hadron" references={references}>
          {text}
        </Markdown>
      </MemoryRouter>,
    );
    expect(links()).toEqual([
      "HDN-7>/projects/hadron/tickets/HDN-7",
      "HDN-7>/projects/hadron/tickets/HDN-7",
      "HDN-8>/projects/hadron/tickets/HDN-8",
      "HDN-7>/projects/hadron/tickets/HDN-7",
      "HDN-7 docs>https://example.com/docs",
    ]);
    expect(container.querySelector("strong a")?.getAttribute("title")).toBe("Seventh (in review)");
    const deleted = screen.getByRole("link", { name: "HDN-8" });
    expect(deleted.className).toContain("line-through");
    expect(deleted.getAttribute("title")).toBe("Eighth (deleted)");
    // Code is left alone, and so is a name with no ticket behind it.
    expect(container.querySelector("code a")).toBeNull();
    expect(container.querySelector("pre")?.textContent).toContain("HDN-7 in a block");
    expect(container.textContent).toContain("not HDN-9.");
  });

  it("does not let a reference's title break out of the link", () => {
    const hostile: TicketReference = { ...seven, title: '"><img src=x onerror=alert(1)>' };
    const { container } = render(
      <MemoryRouter>
        <Markdown slug="hadron" references={[hostile]}>
          see HDN-7
        </Markdown>
      </MemoryRouter>,
    );
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByRole("link", { name: "HDN-7" }).getAttribute("title")).toContain("<img");
  });

  it("renders as before without references or without a slug", () => {
    render(<Markdown>{"see HDN-7"}</Markdown>);
    expect(links()).toEqual([]);
    cleanup();
    render(<Markdown references={references}>{"see HDN-7"}</Markdown>);
    expect(links()).toEqual([]);
    cleanup();
    render(<Markdown slug="hadron">{"see [a link](https://example.com)"}</Markdown>);
    expect(links()).toEqual(["a link>https://example.com"]);
  });
});
