// The owner key, while the browser holds one.
//
// A few actions are the owner's alone: deciding a gate, reopening a closed
// ticket, changing an agent cap. The server refuses them without an owner
// API key, so the web UI asks the owner for the key and sends it with those
// requests. This module is the only place the key is kept, and it is kept
// as narrowly as the UI can manage:
//
//   - in this module's memory, for this tab only. It is never written to
//     localStorage, sessionStorage, a cookie, the address, the query cache,
//     React state or the console. A reload, a closed tab or leaving the page
//     forgets it;
//   - for OWNER_KEY_IDLE_MS without use at most, then it is forgotten;
//   - per project: an owner key is a key of one project and is never sent to
//     another project's routes;
//   - read by the API client alone (ownerKeySecret is called only from
//     lib/api.ts; a test holds that), which sends it in the X-API-Key header
//     of the owner-only requests and of no other request.
//
// What the rest of the UI can see is HeldOwnerKey: the key's name and prefix
// as the server lists them, never the secret.
//
// None of this is the control. The server decides who may approve a gate;
// the UI only carries the key to it.

/** How long a held key may go unused before it is forgotten: 30 minutes. */
export const OWNER_KEY_IDLE_MS = 30 * 60_000;

/** Every key starts with this; text that does not is not sent anywhere. */
export const KEY_PREFIX = "hdn_proj_";

/** The part of a key the server lists: the prefix and eight characters. */
export const LISTED_PREFIX_LENGTH = 17;

/** What the UI may show about the key it holds. Never the secret. */
export interface HeldOwnerKey {
  /** The key's name, as the owner gave it. */
  name: string;
  /** The first characters of the key, as the server lists every key. */
  prefix: string;
}

interface Held {
  secret: string;
  info: HeldOwnerKey;
  timer: ReturnType<typeof setTimeout>;
}

const held = new Map<string, Held>();
const listeners = new Set<() => void>();

function changed() {
  for (const listener of listeners) listener();
}

/** Calls listener when a key is held or forgotten; returns the unsubscribe. */
export function subscribeOwnerKey(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** What is held for the project, without the secret; undefined when nothing is. */
export function heldOwnerKey(slug: string): HeldOwnerKey | undefined {
  return held.get(slug)?.info;
}

/** Forgets the project's key, or every key when no project is named. */
export function forgetOwnerKey(slug?: string): void {
  const slugs = slug === undefined ? [...held.keys()] : [slug];
  let any = false;
  for (const s of slugs) {
    const entry = held.get(s);
    if (!entry) continue;
    clearTimeout(entry.timer);
    held.delete(s);
    any = true;
  }
  if (any) changed();
}

function idleTimer(slug: string) {
  return setTimeout(() => forgetOwnerKey(slug), OWNER_KEY_IDLE_MS);
}

/**
 * Holds a key the server has just accepted as an owner key of the project.
 * Only the API client calls this, after it has verified the key.
 */
export function holdOwnerKey(slug: string, secret: string, info: HeldOwnerKey): void {
  const before = held.get(slug);
  if (before) clearTimeout(before.timer);
  held.set(slug, { secret, info: { name: info.name, prefix: info.prefix }, timer: idleTimer(slug) });
  changed();
}

/**
 * The secret, for the X-API-Key header of an owner-only request. Only the
 * API client calls this. Using the key starts its idle time again.
 */
export function ownerKeySecret(slug: string): string | undefined {
  const entry = held.get(slug);
  if (!entry) return undefined;
  clearTimeout(entry.timer);
  entry.timer = idleTimer(slug);
  return entry.secret;
}

/** Takes the secret out of a text, should a message ever repeat it. */
export function withoutSecret(text: string, secret: string | undefined): string {
  return secret ? text.split(secret).join("[the key]") : text;
}

// A page kept in the browser's back-forward cache keeps its memory, so
// leaving the page forgets the key before the page can be restored with it.
if (typeof window !== "undefined") {
  window.addEventListener("pagehide", () => forgetOwnerKey());
}
