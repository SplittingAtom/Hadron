import { statusLabel } from "@/lib/ticket-status";
import type { TicketReference } from "@/lib/types";

// The shape of a display id as a whole word, as the server finds it (see
// FindTicketReferences in internal/models/reference.go). The server decides
// which of them name a ticket; this only finds where they are in the text.
const referencePattern = /(?<![\p{L}\p{N}_])[A-Z][A-Z0-9]{1,9}-[0-9]{1,9}(?![\p{L}\p{N}_])/gu;

export type ReferenceSegment = string | TicketReference;

function inUrl(text: string, start: number, end: number): boolean {
  const from = text.slice(0, start).search(/\S*$/);
  const rest = text.slice(end).search(/\s/);
  const to = rest < 0 ? text.length : end + rest;
  return text.slice(from, to).includes("://");
}

// splitReferences cuts text into plain strings and the references between
// them. A display id the server did not resolve stays part of the text.
export function splitReferences(
  text: string,
  references: TicketReference[] | undefined,
): ReferenceSegment[] {
  if (!references?.length) return [text];
  const known = new Map(references.map((r) => [r.display_id, r]));
  const segments: ReferenceSegment[] = [];
  let last = 0;
  for (const match of text.matchAll(referencePattern)) {
    const reference = known.get(match[0]);
    const end = match.index + match[0].length;
    if (!reference || inUrl(text, match.index, end)) continue;
    if (match.index > last) segments.push(text.slice(last, match.index));
    segments.push(reference);
    last = end;
  }
  if (last < text.length || segments.length === 0) segments.push(text.slice(last));
  return segments;
}

export function ticketPath(slug: string, displayId: string): string {
  return `/projects/${slug}/tickets/${displayId}`;
}

export function referenceTitle(reference: TicketReference): string {
  const state = reference.deleted ? "deleted" : statusLabel(reference.status);
  return `${reference.title} (${state})`;
}

// The part of a Markdown syntax tree this file reads and writes.
interface MarkdownNode {
  type: string;
  value?: string;
  url?: string;
  title?: string | null;
  data?: { hProperties?: Record<string, string> };
  children?: MarkdownNode[];
}

// Where a display id inside a link or a definition would be: left alone.
// Code holds no text nodes, so code spans and blocks are never touched.
const skipped = new Set(["link", "linkReference", "definition"]);

function linkReferences(node: MarkdownNode, slug: string, references: TicketReference[]) {
  if (!node.children || skipped.has(node.type)) return;
  node.children = node.children.flatMap((child): MarkdownNode[] => {
    if (child.type !== "text" || child.value === undefined) {
      linkReferences(child, slug, references);
      return [child];
    }
    return splitReferences(child.value, references).map((segment) =>
      typeof segment === "string"
        ? { type: "text", value: segment }
        : {
            type: "link",
            url: ticketPath(slug, segment.display_id),
            title: referenceTitle(segment),
            data: {
              hProperties: {
                "data-ticket-reference": segment.display_id,
                ...(segment.deleted ? { className: "line-through" } : {}),
              },
            },
            children: [{ type: "text", value: segment.display_id }],
          },
    );
  });
}

// A remark plugin that turns the ticket references in Markdown text into
// links, marked with data-ticket-reference so they can be told from links the
// author wrote. A deleted ticket's link is struck through.
export function remarkTicketReferences(options: { slug: string; references: TicketReference[] }) {
  return (tree: MarkdownNode) => linkReferences(tree, options.slug, options.references);
}
