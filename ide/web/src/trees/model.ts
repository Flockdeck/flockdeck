// Overlap between sessions that share a folder, from the files each one's hooks
// reported. Overlap between working trees comes from the host, from git.
import type { Session, Worktree } from "../../../proto/ts/proto.ts";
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

/** The names a new worktree's branch cannot take: every branch, not only those with a worktree. */
export const takenBranches = (worktrees: readonly Worktree[], branches: readonly string[]): string[] => [
  ...new Set([...branches, ...worktrees.map((w) => w.branch).filter(Boolean)]),
];
