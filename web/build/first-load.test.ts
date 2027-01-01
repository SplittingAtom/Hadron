import { describe, expect, it, vi } from "vitest";
import { firstLoadLimit, firstLoadSize } from "./plugins";

const chunk = (fileName: string, size: number, more: object = {}) => ({
  type: "chunk",
  fileName,
  code: "x".repeat(size),
  imports: [] as string[],
  ...more,
});
const bundle = Object.fromEntries(
  [
    chunk("entry.js", 100, {
      isEntry: true,
      imports: ["shared.js", "react.js"],
      modules: { "\0virtual:release-notes": { renderedLength: 40 } },
    }),
    chunk("shared.js", 10, { imports: ["react.js"] }),
    chunk("react.js", 5, { imports: ["entry.js"] }),
    chunk("page.js", 1000, { imports: ["shared.js"] }),
    { type: "asset", fileName: "index.css", source: "y".repeat(500) },
  ].map((file) => [file.fileName, file]),
);

describe("the first load", () => {
  it("is the entry and what it imports, each once, without the release notes", () => {
    expect(firstLoadSize(bundle)).toBe(75);
  });

  function build(limit: number) {
    const context = {
      info: vi.fn(),
      error: (message: string) => {
        throw new Error(message);
      },
    };
    const plugin = firstLoadLimit(limit);
    (plugin.generateBundle as (this: unknown, options: unknown, files: unknown) => void).call(context, {}, bundle);
    return context.info.mock.calls.join();
  }

  it("passes at the limit and fails the build over it", () => {
    expect(build(75)).toContain("75 bytes");
    expect(() => build(74)).toThrow(/75 bytes of script, over the limit of 74/);
  });
});
