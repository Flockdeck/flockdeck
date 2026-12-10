// Small pieces of wording that several views share.
import type { Checkout } from "../../../proto/ts/proto.ts";

export const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

export const aheadBehind = ({ ahead, behind }: Pick<Checkout, "ahead" | "behind">) =>
  [ahead ? `${ahead} ahead` : "", behind ? `${behind} behind` : ""].filter(Boolean).join(", ") || "up to date";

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
export const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1).replace(/\.?$/, ".");
