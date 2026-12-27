import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { Link } from "react-router-dom";
import { remarkTicketReferences } from "@/lib/ticket-references";
import type { TicketReference } from "@/lib/types";

// A ticket reference is a link inside the app; a link the author wrote is
// left to the browser.
const components: Components = {
  a(props) {
    const { href, title, className, children } = props;
    const reference = (props as Record<string, unknown>)["data-ticket-reference"];
    if (reference && href) {
      return (
        <Link to={href} title={title} className={className}>
          {children}
        </Link>
      );
    }
    return (
      <a href={href} title={title}>
        {children}
      </a>
    );
  },
};

// Markdown renders text. With a project slug and the references the server
// resolved for the text, the ticket display ids in it become links.
export function Markdown({
  children,
  slug,
  references,
}: {
  children: string;
  slug?: string;
  references?: TicketReference[];
}) {
  const linked = slug && references?.length;
  return (
    <div className="prose max-w-none dark:prose-invert">
      <ReactMarkdown
        remarkPlugins={
          linked ? [remarkGfm, [remarkTicketReferences, { slug, references }]] : [remarkGfm]
        }
        rehypePlugins={[rehypeHighlight]}
        components={linked ? components : undefined}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}
