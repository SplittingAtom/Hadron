import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";

// Clear under the arrow, then a fade.
const edge = (more: boolean) => (more ? ["1.25rem", "3rem"] : ["0px", "0px"]);

// A row that scrolls sideways by itself when it does not fit, so that the page
// does not. An edge with more behind it fades out and has an arrow, and what is
// current in the row is brought into view whenever `current` changes.
export function ScrollRow({
  current,
  className,
  children,
}: {
  /** Names the current item. Another value is another item to bring into view. */
  current: string;
  className?: string;
  children: ReactNode;
}) {
  const row = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState({ left: false, right: false });

  const measure = useCallback(() => {
    const el = row.current;
    if (!el) return;
    // A pixel of tolerance: a zoomed page scrolls by fractions.
    const left = el.scrollLeft > 1;
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
    setMore((was) => (was.left === left && was.right === right ? was : { left, right }));
  }, []);

  useEffect(() => {
    const el = row.current;
    if (!el) return;
    const reveal = () => {
      const item = el.querySelector<HTMLElement>('[aria-current="page"], [data-state="active"]');
      if (item) {
        // Only the row moves: scrollIntoView would move the page too.
        const offset = item.getBoundingClientRect().left - el.getBoundingClientRect().left;
        el.scrollLeft += offset - (el.clientWidth - item.offsetWidth) / 2;
      }
      measure();
    };
    reveal();
    if (typeof ResizeObserver === "undefined") return;
    // A count that arrives later, or a turned phone, moves the items.
    const observer = new ResizeObserver(reveal);
    observer.observe(el);
    if (content.current) observer.observe(content.current);
    return () => observer.disconnect();
  }, [current, measure]);

  const [leftClear, leftFade] = edge(more.left);
  const [rightClear, rightFade] = edge(more.right);
  const fade = `linear-gradient(to right, transparent ${leftClear}, black ${leftFade}, black calc(100% - ${rightFade}), transparent calc(100% - ${rightClear}))`;
  const move = (direction: number) =>
    row.current?.scrollBy({ left: direction * row.current.clientWidth * 0.6, behavior: "smooth" });

  return (
    <div className={cn("relative min-w-0", className)}>
      <div
        ref={row}
        onScroll={measure}
        className="overflow-x-auto overscroll-x-contain [scrollbar-width:none]"
        style={more.left || more.right ? { maskImage: fade } : undefined}
      >
        <div ref={content} className="w-max min-w-full">
          {children}
        </div>
      </div>
      {more.left && <Arrow side="left" onClick={() => move(-1)} />}
      {more.right && <Arrow side="right" onClick={() => move(1)} />}
    </div>
  );
}

// For the pointer only. The keyboard reaches the items themselves, and the row
// follows the focus.
function Arrow({ side, onClick }: { side: "left" | "right"; onClick: () => void }) {
  const Icon = side === "left" ? ChevronLeft : ChevronRight;
  return (
    <button
      type="button"
      aria-hidden
      tabIndex={-1}
      data-side={side}
      onClick={onClick}
      className={cn(
        "absolute inset-y-0 flex w-7 items-center text-muted-foreground hover:text-foreground",
        side === "left" ? "left-0 justify-start" : "right-0 justify-end",
      )}
    >
      <Icon className="h-4 w-4" />
    </button>
  );
}
