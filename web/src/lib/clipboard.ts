// copyText copies to the clipboard, working around navigator.clipboard being
// unavailable in non-secure contexts (plain-HTTP LAN addresses): it falls
// back to a hidden textarea + execCommand("copy"). Returns false only when
// both paths fail, so callers can tell the user to copy manually.
//
// container: where to mount the fallback textarea. Inside a focus-trapping
// dialog, pass an element within the dialog — mounting to document.body puts
// the textarea outside the trap, which steals focus back and empties the
// selection before execCommand runs.
export async function copyText(text: string, container?: HTMLElement | null): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // fall through to the legacy path
    }
  }

  const parent = container ?? document.body;
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.position = "fixed";
  ta.style.top = "0";
  ta.style.opacity = "0";
  parent.appendChild(ta);
  ta.focus();
  ta.select();
  ta.setSelectionRange(0, text.length);
  try {
    return document.execCommand("copy");
  } catch {
    return false;
  } finally {
    parent.removeChild(ta);
  }
}
