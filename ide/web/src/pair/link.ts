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
  history: { replaceState(data: unknown, unused: string, url: string): void },
): string | undefined {
  if (!location.hash.startsWith("#1.")) return undefined;
  const fragment = location.hash;
  history.replaceState(null, "", location.pathname + location.search);
  return fragment;
}
