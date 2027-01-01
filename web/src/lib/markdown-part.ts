import type { ComponentType } from "react";
import type { TicketReference } from "@/lib/types";

export interface MarkdownProps {
  children: string;
  slug?: string;
  references?: TicketReference[];
}

// The Markdown renderer, once it is here.
let renderer: ComponentType<MarkdownProps> | undefined;

export const markdownRenderer = () => renderer;

/**
 * Fetches the Markdown renderer. Never fails: without it the text is shown as
 * it was written, which is no reason to lose the page.
 */
export async function loadMarkdown(): Promise<ComponentType<MarkdownProps> | undefined> {
  try {
    renderer = (await import("@/components/shared/markdown-renderer")).MarkdownRenderer;
  } catch {
    // The build watcher hears of the failed part by itself.
  }
  return renderer;
}
