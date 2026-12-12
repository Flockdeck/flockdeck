// The pairing link of ide/docs/channel.md section 5.1:
//   https://<client origin>/pair#1.<rendezvous>.<secret>.<fingerprint>
import { fromBase64url } from "../net/remote/text.ts";
import type { Bytes } from "../net/remote/secure.ts";

export interface PairLink {
  /** Both stay as the text the relay and host are sent. */
  rendezvous: string;
  secret: string;
  fingerprint: Bytes;
}

/** Reads a link's fragment, with or without the #. */
export function parseFragment(fragment: string): PairLink | undefined {
  const parts = fragment.replace(/^#/, "").split(".");
  if (parts.length !== 4 || parts[0] !== "1") return undefined;
  const [, rendezvous, secret, print] = parts as [string, string, string, string];
  const fingerprint = fromBase64url(print);
  if (fromBase64url(rendezvous)?.length !== 16 || fromBase64url(secret)?.length !== 16 || fingerprint?.length !== 48) return undefined;
  return { rendezvous, secret, fingerprint };
}

/** A pasted link. Only the fragment is read: it names no relay and no page. */
export function parseLink(text: string): PairLink | undefined {
  const at = text.indexOf("#");
  return at < 0 ? undefined : parseFragment(text.slice(at + 1).trim());
}

/**
 * Takes the link out of the address and history as soon as it has been read.
 * Returns undefined if the address carries none.
 */
export function takeFragment(
  location: { hash: string; pathname: string; search: string },
  history: { readonly state?: unknown; replaceState(data: unknown, unused: string, url: string): void },
): string | undefined {
  const emailed = location.pathname === emailLinkPath && location.hash.startsWith("#fdm_");
  if (!location.hash.startsWith("#1.") && !emailed) return undefined;
  const fragment = location.hash;
  // An emailed link's page is the client's own; the code is all it carries.
  // The entry keeps its state, which says how many screens deep it is.
  history.replaceState(history.state ?? null, "", (emailed ? "/" : location.pathname) + location.search);
  return fragment;
}

/** The page an emailed pairing link opens (channel.md 5.7). */
export const emailLinkPath = "/pair/email";

/** The code of an emailed link's fragment, or undefined for anything else. */
export function parseEmailFragment(fragment: string): string | undefined {
  const code = fragment.replace(/^#/, "");
  return /^fdm_[A-Za-z0-9_-]{22}$/.test(code) ? code : undefined;
}
