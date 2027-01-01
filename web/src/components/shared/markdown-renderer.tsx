import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { Link } from "react-router-dom";
import { keyboardScroll } from "@/lib/keyboard-scroll";
import { remarkTicketReferences } from "@/lib/ticket-references";
import type { MarkdownProps } from "@/lib/markdown-part";

// Code wider than the page scrolls by itself.
const plain: Components = {
  pre: ({ className, children }) => (
    <pre ref={keyboardScroll} className={className}>
      {children}
    </pre>
  ),
};

// A ticket reference is a link inside the app; a link the author wrote is
// left to the browser.
const withReferences: Components = {
  ...plain,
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

// The parser and the highlighter: large, so it is a part of the build of its
// own. Pages use Markdown (markdown.tsx), which fetches this.
export function MarkdownRenderer({ children, slug, references }: MarkdownProps) {
  const linked = slug && references?.length;
  return (
    <div className="prose max-w-none dark:prose-invert">
      <ReactMarkdown
        remarkPlugins={
          linked ? [remarkGfm, [remarkTicketReferences, { slug, references }]] : [remarkGfm]
        }
        rehypePlugins={[rehypeHighlight]}
        components={linked ? withReferences : plain}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}
