import { Fragment } from "react";
import { Link } from "react-router-dom";
import { referenceTitle, splitReferences, ticketPath } from "@/lib/ticket-references";
import type { TicketReference } from "@/lib/types";

// A reference shown as a link to its ticket. A deleted ticket still has a
// page, so it stays a link, struck through.
export function TicketReferenceLink({
  slug,
  reference,
}: {
  slug: string;
  reference: TicketReference;
}) {
  return (
    <Link
      to={ticketPath(slug, reference.display_id)}
      title={referenceTitle(reference)}
      className={`font-medium text-primary hover:underline${reference.deleted ? " line-through" : ""}`}
    >
      {reference.display_id}
    </Link>
  );
}

// Plain text with the ticket references in it shown as links.
export function TextWithReferences({
  slug,
  text,
  references,
}: {
  slug: string;
  text: string;
  references?: TicketReference[];
}) {
  return (
    <>
      {splitReferences(text, references).map((segment, i) =>
        typeof segment === "string" ? (
          <Fragment key={i}>{segment}</Fragment>
        ) : (
          <TicketReferenceLink key={i} slug={slug} reference={segment} />
        ),
      )}
    </>
  );
}
