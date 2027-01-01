const CONTROLS =
  'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex="-1"])';

/**
 * The ref of an element that scrolls by itself. The arrow keys scroll what has
 * the focus or something in it, so one that holds more than it shows and has no
 * control inside takes a tab stop. One that shows everything takes none.
 */
export function keyboardScroll(el: HTMLElement | null) {
  if (!el || typeof ResizeObserver === "undefined") return;
  const named = el.hasAttribute("aria-label");

  const measure = () => {
    // A pixel of tolerance: a zoomed page is laid out in fractions.
    const more = el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1;
    if (more && !el.querySelector(CONTROLS)) {
      el.tabIndex = 0;
      if (named) return;
      el.setAttribute("role", "group");
      el.setAttribute("aria-label", "Scrolls with the arrow keys");
    } else {
      el.removeAttribute("tabindex");
      if (named) return;
      el.removeAttribute("role");
      el.removeAttribute("aria-label");
    }
  };
  const sizes = new ResizeObserver(measure);
  const watch = () => {
    sizes.observe(el);
    for (const child of el.children) sizes.observe(child);
    measure();
  };
  watch();
  const content = new MutationObserver(watch);
  content.observe(el, { childList: true, subtree: true, characterData: true });
  return () => {
    sizes.disconnect();
    content.disconnect();
  };
}
