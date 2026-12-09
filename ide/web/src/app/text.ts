// Small pieces of wording that several views share.
import type { Checkout } from "../../../proto/ts/proto.ts";

export const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

export const aheadBehind = ({ ahead, behind }: Pick<Checkout, "ahead" | "behind">) =>
  [ahead ? `${ahead} ahead` : "", behind ? `${behind} behind` : ""].filter(Boolean).join(", ") || "up to date";

/** An error as text, with the detail the host sent under it. */
export const withDetail = (e: unknown) => {
  const { message, detail } = e as { message: string; detail?: string };
  return detail ? `${message}\n${detail}` : message;
};

/** A release tag as people read it: "ide-v1.2.0" is "1.2.0". */
export const versionName = (tag: string) => tag.replace(/^ide-v/, "");

/** The host's reason, which starts in lower case with no full stop, made a sentence. */
export const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1).replace(/\.?$/, ".");
