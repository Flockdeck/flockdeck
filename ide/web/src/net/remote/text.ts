// Encodings, and the cleaning of names the other side chose.
import type { Bytes } from "./secure.ts";

export function toBase64url(bytes: Uint8Array): string {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
}

/** Strict: no padding, no other alphabet, and no spare bits. */
export function fromBase64url(text: string): Bytes | undefined {
  if (!/^[A-Za-z0-9_-]*$/.test(text) || text.length % 4 === 1) return undefined;
  const s = atob(text.replaceAll("-", "+").replaceAll("_", "/"));
  const out = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
  return toBase64url(out) === text ? out : undefined;
}

// What the host's CleanName removes: anything not graphic (control, format,
// private use, unassigned, surrogate, line and paragraph separators), the
// replacement character, and what is ignored when shown, variation selectors
// included.
const hidden = /[^\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}]|[\p{Default_Ignorable_Code_Point}\ufffd]/gu;

/**
 * A machine or device name as ide/docs/channel.md section 5.4 cleans it: none of the characters
 * above, and at most 64 characters.
 */
export function cleanName(name: unknown, fallback = "unnamed machine"): string {
  if (typeof name !== "string") return fallback;
  const kept = [...name.replace(hidden, "").trim()].slice(0, 64).join("").trim();
  return kept || fallback;
}
