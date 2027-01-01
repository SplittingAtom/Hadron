// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";

// Each test starts without the renderer, as a browser does.
beforeEach(() => void vi.resetModules());
afterEach(() => {
  cleanup();
  vi.doUnmock("./markdown-renderer");
});

it("shows the text as written until the renderer is here", async () => {
  const { Markdown } = await import("./markdown");
  const { container } = render(<Markdown>{"# Title\n\nsome **bold** text"}</Markdown>);
  expect(container.querySelector(".prose")?.textContent).toBe("# Title\n\nsome **bold** text");
  expect(await screen.findByRole("heading", { name: "Title" })).toBeTruthy();
  expect(screen.getByText("bold").tagName).toBe("STRONG");
  expect(container.querySelectorAll(".prose")).toHaveLength(1);
});

it("renders at once when the renderer was loaded before", async () => {
  const { loadMarkdown } = await import("@/lib/markdown-part");
  await loadMarkdown();
  const { Markdown } = await import("./markdown");
  render(<Markdown>{"# Title"}</Markdown>);
  expect(screen.getByRole("heading", { name: "Title" })).toBeTruthy();
});

it("keeps the text when the renderer cannot be loaded", async () => {
  vi.doMock("./markdown-renderer", () => {
    throw new Error("gone");
  });
  const { loadMarkdown } = await import("@/lib/markdown-part");
  const { Markdown } = await import("./markdown");
  render(<Markdown>{"# Title"}</Markdown>);
  expect(await loadMarkdown()).toBeUndefined();
  expect(screen.getByText("# Title")).toBeTruthy();
});
