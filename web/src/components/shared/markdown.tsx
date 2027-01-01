import { memo, useEffect, useState } from "react";
import { loadMarkdown, markdownRenderer, type MarkdownProps } from "@/lib/markdown-part";

// Markdown renders text. With a project slug and the references the server
// resolved for the text, the ticket display ids in it become links. Until the
// renderer is here the text is shown as it was written, in the same type, so
// that little moves when it arrives. Typing beside a text does not render it again.
export const Markdown = memo(function Markdown(props: MarkdownProps) {
  const [Renderer, setRenderer] = useState(markdownRenderer);
  useEffect(() => {
    if (Renderer) return;
    let gone = false;
    void loadMarkdown().then((loaded) => {
      if (!gone) setRenderer(() => loaded);
    });
    return () => {
      gone = true;
    };
  }, [Renderer]);

  if (Renderer) return <Renderer {...props} />;
  return (
    <div className="prose max-w-none dark:prose-invert">
      <p className="break-words whitespace-pre-wrap">{props.children}</p>
    </div>
  );
});
