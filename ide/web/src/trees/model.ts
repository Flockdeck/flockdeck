// Overlap between sessions that share a folder, from the files each one's hooks
// reported. Overlap between working trees comes from the host, from git.
import { MaxIgnoredPaths, type IgnoredFiles, type Session, type Worktree } from "../../../proto/ts/proto.ts";
import { plural, sizeText, visible } from "../app/text.ts";
import { checkoutName } from "../sessions/model.ts";

export interface Shared {
  checkout: string;
  files: string[];
  sessions: Session[];
}

export function shared(sessions: Session[]): Shared[] {
  const touched = new Map<string, Map<string, Session[]>>();
  for (const s of sessions) {
    if (s.state === "exited") continue;
    const files = touched.get(s.checkout) ?? new Map<string, Session[]>();
    touched.set(s.checkout, files);
    for (const f of s.filesTouched ?? []) files.set(f, [...(files.get(f) ?? []), s]);
  }
  const out: Shared[] = [];
  for (const [checkout, files] of touched) {
    const both = [...files].filter(([, who]) => who.length > 1);
    if (both.length === 0) continue;
    out.push({ checkout, files: both.map(([f]) => f), sessions: [...new Set(both.flatMap(([, who]) => who))] });
  }
  return out;
}

export function sharedText(s: Shared): string {
  const names = s.sessions.map((x) => x.name);
  const who = names.length === 2 ? `${names[0]} and ${names[1]} both` : `${names.length} sessions`;
  const what = s.files.length === 1 ? s.files[0] : `${s.files.length} of the same files`;
  return `${who} edited ${what}.`;
}

export const sharedTitle = (s: Shared) => `${s.sessions.length === 2 ? "Two" : s.sessions.length} sessions are sharing ${checkoutName(s)}`;

export function stateText(w: Worktree): string {
  if (w.prunable) return "folder is gone";
  if (w.dirty) return `${w.dirty} changed`;
  return !w.main && w.merged ? "merged" : "clean";
}

/** How far behind the project folder a worktree may fall before it is called stale. */
export const StaleBehind = 20;

/** How far a worktree's branch is behind the project folder's, "" when it is not. */
export function behindText(w: Worktree, onto: string): string {
  if (w.main || w.prunable || !w.behind) return "";
  return `${plural(w.behind, "commit")} behind ${visible(onto)}${w.behind >= StaleBehind ? ", stale" : ""}`;
}

/** The names a new worktree's branch cannot take: every branch, not only those with a worktree. */
export const takenBranches = (worktrees: readonly Worktree[], branches: readonly string[]): string[] => [
  ...new Set([...branches, ...worktrees.map((w) => w.branch).filter(Boolean)]),
];

/** What removing a worktree deletes that git does not keep, said in the dialog; "" for nothing. */
export function ignoredText(i: IgnoredFiles): string {
  if (i.count === 0) return "";
  const files = i.more ? `more than ${i.count} ignored files, at least ${sizeText(i.bytes)}` : `${plural(i.count, "ignored file")}, ${sizeText(i.bytes)}`;
  const some = i.more || i.paths.length === MaxIgnoredPaths ? ", among them" : "";
  return `It also deletes ${files}, that git does not keep${some}: ${i.paths.map(visible).join(", ")}.`;
}
