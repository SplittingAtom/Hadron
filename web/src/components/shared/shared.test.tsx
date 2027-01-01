// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ThemeToggle } from "./theme-toggle";
import { SpecStatusBadge, TicketStatusBadge } from "./status-badge";
import { TypeBadge } from "./type-badge";
import { PriorityIndicator } from "./priority-indicator";
import { TicketStatusStrip } from "./ticket-status-strip";
import { CancelTicketDialog } from "./cancel-ticket-dialog";
import { Markdown } from "./markdown";
import { LogKindBadge } from "./log-kind-badge";
import { StageBadge } from "./stage-badge";
import { stageLabel } from "@/lib/stage";
import type { Ticket } from "@/lib/types";

beforeEach(() => {
  window.localStorage.clear();
  document.documentElement.className = "";
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(cleanup);

describe("ThemeToggle", () => {
  it("cycles through the three themes and stamps each on <html>", () => {
    render(<ThemeToggle />);
    const root = document.documentElement;
    expect(root.className).toBe("");

    fireEvent.click(screen.getByRole("button", { name: "Switch to Dark" }));
    expect(root.className).toBe("dark");

    fireEvent.click(screen.getByRole("button", { name: "Switch to Tokyo Night" }));
    expect(root.className).toBe("tokyo-night");
    expect(window.localStorage.getItem("hadron_theme")).toBe("tokyo-night");

    fireEvent.click(screen.getByRole("button", { name: "Switch to Light" }));
    expect(root.className).toBe("");
  });

  it("starts from the stored theme", () => {
    window.localStorage.setItem("hadron_theme", "tokyo-night");
    render(<ThemeToggle />);
    expect(document.documentElement.className).toBe("tokyo-night");
    expect(screen.getByRole("button", { name: "Switch to Light" })).toBeTruthy();
  });
});

describe("badges and indicators", () => {
  it("label a ticket status in words and colour it from the status tokens", () => {
    render(<TicketStatusBadge status="in_review" />);
    const badge = screen.getByText("in review");
    expect(badge.className).toContain("text-chart-4");
  });

  it("label a spec status", () => {
    render(<SpecStatusBadge status="complete" />);
    expect(screen.getByText("complete").className).toContain("text-status-success");
  });

  it("abbreviate a ticket type", () => {
    render(<TypeBadge type="bug" />);
    expect(screen.getByText("bug").className).toContain("text-status-error");
  });

  it("show priority as filled dots out of four", () => {
    const { container } = render(<PriorityIndicator priority="high" />);
    expect(screen.getByText("high")).toBeTruthy();
    const dots = container.querySelectorAll("span.rounded-full");
    expect(dots.length).toBe(4);
    expect([...dots].filter((d) => d.className.includes("bg-status-warning")).length).toBe(3);
    expect([...dots].filter((d) => d.className.includes("bg-muted")).length).toBe(1);
  });

  it("draw one square per ticket in the status strip, coloured by status", () => {
    const tickets = [
      { id: "1", title: "Done one", status: "done" },
      { id: "2", title: "Blocked one", status: "blocked" },
    ] as Ticket[];
    const { container } = render(
      <MemoryRouter>
        <TicketStatusStrip tickets={tickets} slug="p" />
      </MemoryRouter>,
    );
    const html = container.innerHTML;
    expect(html).toContain("bg-status-success");
    expect(html).toContain("bg-status-error");
  });
});

describe("cancelled tickets", () => {
  it("get a badge of their own, drained of colour and struck through", () => {
    render(<TicketStatusBadge status="cancelled" />);
    const badge = screen.getByText("cancelled");
    expect(badge.className).toContain("text-muted-foreground");
    expect(badge.className).toContain("line-through");
  });

  it("sort last in the status strip and are left out of its total", () => {
    const tickets = [
      { id: "1", title: "Dropped", status: "cancelled" },
      { id: "2", title: "Waiting", status: "backlog" },
      { id: "3", title: "Finished", status: "done" },
    ] as Ticket[];
    render(
      <MemoryRouter>
        <TicketStatusStrip tickets={tickets} slug="p" />
      </MemoryRouter>,
    );
    expect(screen.getByText("1/2 done")).toBeTruthy();
    const squares = [...screen.getByRole("img", { name: "Tickets: 1 done, 1 backlog, 1 cancelled" }).children];
    expect(squares).toHaveLength(3);
    // A picture: nothing in it takes the keyboard.
    expect(squares.filter((s) => s.matches("a, button, [tabindex], [role=link]"))).toEqual([]);
    expect(squares[2].className).toContain("bg-muted-foreground/20");
  });
});

describe("CancelTicketDialog", () => {
  it("does not confirm without a reason, and passes the reason on trimmed", () => {
    const onConfirm = vi.fn();
    render(
      <CancelTicketDialog open onOpenChange={() => {}} ticketTitle="Old idea" onConfirm={onConfirm} />,
    );
    expect(screen.getByText(/"Old idea" will be closed as not done/)).toBeTruthy();

    const confirm = screen.getByRole("button", { name: "Cancel ticket" }) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);

    fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "   " } });
    expect(confirm.disabled).toBe(true);

    fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "  superseded  " } });
    expect(confirm.disabled).toBe(false);
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledWith("superseded");
  });

  it("can be backed out of, waits while the cancel is sent, and shows a refusal", () => {
    const onOpenChange = vi.fn();
    render(
      <CancelTicketDialog
        open
        onOpenChange={onOpenChange}
        ticketTitle="Old idea"
        pending
        error="reason is required"
        onConfirm={() => {}}
      />,
    );
    expect(screen.getByText("reason is required")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Cancelling..." }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Keep ticket" }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});

describe("Markdown", () => {
  it("renders in the prose style", async () => {
    const { container } = render(<Markdown>{"# Title\n\nSome **bold** text."}</Markdown>);
    expect(container.querySelector(".prose")).toBeTruthy();
    expect(await screen.findByRole("heading", { name: "Title" })).toBeTruthy();
  });
});

describe("LogKindBadge", () => {
  it("labels a kind in words, coloured from the tone tokens", () => {
    render(<LogKindBadge kind="queue_drop" />);
    expect(screen.getByText("queue drop").className).toContain("text-status-error");
    cleanup();
    render(<LogKindBadge kind="warning" />);
    expect(screen.getByText("warning").className).toContain("text-status-warning");
  });

  it("shows nothing for info, or for an entry from a server that sends no kind", () => {
    expect(render(<LogKindBadge kind="info" />).container.innerHTML).toBe("");
    expect(render(<LogKindBadge />).container.innerHTML).toBe("");
  });
});

describe("StageBadge", () => {
  it("names the stage in words, coloured from the tone tokens", () => {
    render(<StageBadge stage="in_merge_queue" />);
    const badge = screen.getByLabelText("Stage: in merge queue");
    expect(badge.textContent).toBe("in merge queue");
    expect(badge.className).toContain("text-status-info");
    cleanup();

    render(<StageBadge stage="waiting_on_owner" />);
    expect(screen.getByLabelText("Stage: waiting on owner").className).toContain("text-status-warning");
    cleanup();

    render(<StageBadge stage="in_ci" />);
    expect(screen.getByText("in CI").getAttribute("title")).toContain("Derived");
  });

  it("has a label for every stage, and words for one this build does not know", () => {
    const stages = ["building", "in_ci", "in_review", "in_merge_queue", "merged", "deployed", "waiting_on_owner"] as const;
    expect(stages.map(stageLabel)).toEqual([
      "building", "in CI", "in review", "in merge queue", "merged", "deployed", "waiting on owner",
    ]);
    render(<StageBadge stage={"in_canary" as never} />);
    expect(screen.getByLabelText("Stage: in canary").className).toContain("text-muted-foreground");
  });

  it("shows nothing for a ticket with no stage", () => {
    expect(render(<StageBadge />).container.innerHTML).toBe("");
  });
});
