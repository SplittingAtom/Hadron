// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { ThemeToggle } from "./theme-toggle";
import { SpecStatusBadge, TicketStatusBadge } from "./status-badge";
import { TypeBadge } from "./type-badge";
import { PriorityIndicator } from "./priority-indicator";
import { TicketStatusStrip } from "./ticket-status-strip";
import { Markdown } from "./markdown";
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

describe("Markdown", () => {
  it("renders in the prose style", () => {
    const { container } = render(<Markdown>{"# Title\n\nSome **bold** text."}</Markdown>);
    expect(container.querySelector(".prose")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Title" })).toBeTruthy();
  });
});
