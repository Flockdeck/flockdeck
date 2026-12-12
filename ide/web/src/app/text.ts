// Small pieces of wording that several views share.
import type { Checkout } from "../../../proto/ts/proto.ts";

/** The line ending a text is written with: CRLF if it has any, else LF. The editors split and join lines with it. */
export const eolOf = (text: string) => (text.includes("\r\n") ? "\r\n" : "\n");

/** A size in bytes, as people read one: 15 bytes, 2 KB, 3.0 MB. */
export function sizeText(bytes: number): string {
  if (bytes < 1024) return plural(bytes, "byte");
  if (bytes < 1 << 20) return `${Math.round(bytes / 1024)} KB`;
  if (bytes < 1 << 30) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
  return `${(bytes / (1 << 30)).toFixed(1)} GB`;
}

export const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

/** Names as a sentence lists them, up to max and then how many more: "a, b and 2 more". */
export function nameList(names: readonly string[], max = 3): string {
  const shown = names.length > max ? [...names.slice(0, max), `${names.length - max} more`] : [...names];
  return shown.length < 2 ? (shown[0] ?? "") : `${shown.slice(0, -1).join(", ")} and ${shown.at(-1)}`;
}

export const aheadBehind = ({ ahead, behind, newBranch }: Pick<Checkout, "ahead" | "behind" | "newBranch">) =>
  [newBranch ? "new branch" : "", ahead ? `${ahead} ahead` : "", behind ? `${behind} behind` : ""].filter(Boolean).join(", ") || "up to date";

/**
 * An error as text, with the detail the host sent under it. A git error's
 * message is "git <command>: " and the first lines of the detail, so a line
 * the message already holds is not repeated.
 */
export const withDetail = (e: unknown) => {
  const { message, detail } = e as { message: string; detail?: string };
  if (!detail) return message;
  const said = new Set(message.split("\n").flatMap((l) => [l.trim(), l.replace(/^git [^:]*: /, "").trim()]));
  return [message, ...detail.split("\n").filter((l) => !said.has(l.trim()))].join("\n");
};

/** A release tag as people read it: "v1.2.0" and "ide-v0.1.3" lose their prefix. */
export const versionName = (tag: string) => tag.replace(/^(ide-)?v(?=\d)/, "");

/** The host's reason, which starts in lower case with no full stop, made a sentence. */
export const sentence = (text: string) => capital(text).replace(/\.?$/, ".");

/** The text with its first letter a capital. */
export const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Control and bidirectional characters, shown so that text cannot hide or reorder itself. */
export const visible = (s: string): string =>
  s.replace(/[^\P{Cc}\n\t]|\p{Cf}|\p{Zl}|\p{Zp}/gu, (c) => `\\u{${c.codePointAt(0)!.toString(16)}}`);
