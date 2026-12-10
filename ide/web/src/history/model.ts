// Commits and their history, as the views show them.
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import type { MenuItem } from "../app/bits.tsx";
import type { Tab } from "../app/layout.ts";
import { day } from "../app/time.ts";
import { baseOf } from "../files/ops.ts";

/** A commit id as people read it. */
export const shortId = (id: string) => id.slice(0, 8);

/** A commit's author and date on one line. */
export const byline = (c: CommitInfo) => `${c.author}, ${whenText(c.date)}`;

/** A date, with the year when it is not this year's. */
export function whenText(iso: string, now = new Date()): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  return at.getFullYear() === now.getFullYear() ? day(at) : `${day(at)} ${at.getFullYear()}`;
}

type HistoryTab = Extract<Tab, { kind: "history" }>;

export function historyTitle(t: HistoryTab): string {
  if (t.path) return `${baseOf(t.path)} history`;
  return t.ref ? `${t.ref} history` : "History";
}

/** The "Show history" item every menu of a file has. */
export const historyItem = (open: (t: Tab) => void, checkout: string, path: string, separated = false): MenuItem => ({
  label: "Show history",
  separated,
  run: () => open({ kind: "history", checkout, path }),
});
