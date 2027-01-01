import { Button } from "@/components/ui/button";

// Newer and Older for a list that is read a page at a time, newest first.
// Nothing is shown for a list of one page.
export function LogPages({
  label = "Log pages",
  page,
  pages,
  onPage,
}: {
  label?: string;
  page: number;
  pages: number;
  onPage: (page: number) => void;
}) {
  if (pages <= 1) return null;
  return (
    <nav aria-label={label} className="flex items-center gap-2 text-sm tabular-nums">
      <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        Newer
      </Button>
      <span aria-live="polite">
        Page {page} of {pages}
      </span>
      <Button variant="outline" size="sm" disabled={page >= pages} onClick={() => onPage(page + 1)}>
        Older
      </Button>
    </nav>
  );
}
