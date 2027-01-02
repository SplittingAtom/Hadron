import { useState } from "react";

/**
 * The value, or while there is none the last one of the same scope: what is on
 * the page stays while other data is read, and when it cannot be.
 */
export function useKept<T>(value: T | undefined, scope: string): T | undefined {
  const [kept, setKept] = useState<{ scope: string; value: T }>();
  if (value !== undefined && (kept?.value !== value || kept.scope !== scope)) setKept({ scope, value });
  return value ?? (kept?.scope === scope ? kept.value : undefined);
}
