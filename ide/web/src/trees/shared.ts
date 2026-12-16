// Overlap between sessions that share a folder, from the files each one's hooks
// reported, apart from what the worktrees view says of it (model.ts): the
// status bar counts it from the first screen.
import type { Session } from "../../../proto/ts/proto.ts";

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
