// The git log: commits as the views show them.
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import type { MenuItem } from "../app/bits.tsx";
import type { Tab } from "../app/layout.ts";
import { day } from "../app/time.ts";
import { baseOf } from "../files/ops.ts";

/** A commit id as people read it. */
export const shortId = (id: string) => id.slice(0, 8);

/** A commit's author, the session that made it when that is known, and its
 * date, on one line. */
export const byline = (c: CommitInfo) => `${c.author}${c.session ? ` by ${c.session}` : ""}, ${whenText(c.date)}`;

/** A date, with the year when it is not this year's. */
export function whenText(iso: string, now = new Date()): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  return at.getFullYear() === now.getFullYear() ? day(at) : `${day(at)} ${at.getFullYear()}`;
}

type GitLogTab = Extract<Tab, { kind: "gitLog" }>;

export function gitLogTitle(t: GitLogTab): string {
  if (t.path) return `${baseOf(t.path)} git log`;
  return t.ref ? `${t.ref} git log` : "Git log";
}

/** A file's two histories, side by side in every menu of a file: the versions
 * Flockdeck kept of it, and its commits. */
export const fileHistoryItems = (open: (t: Tab) => void, checkout: string, path: string, separated = false): MenuItem[] => [
  { label: "Local history", separated, run: () => open({ kind: "history", checkout, path }) },
  gitLogItem(open, checkout, path),
];

/** The "Show git history" item, for a file or a checkout's change. */
export const gitLogItem = (open: (t: Tab) => void, checkout: string, path: string, separated = false): MenuItem => ({
  label: "Show git history",
  separated,
  run: () => open({ kind: "gitLog", checkout, path }),
});
