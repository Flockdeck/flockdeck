// Undoing one hunk of an agent's committed work from its branch's diff: the
// hunk is taken back out of the file in the agent's worktree, as a change the
// agent sees. The desk and the phone ask the same way.
import type { MergeState } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { visible } from "../app/text.ts";
import { checkoutName } from "../sessions/model.ts";
import { confirmWhileRunning } from "../trees/running.ts";
import type { DiffFile, DiffLine } from "./model.ts";

/** One hunk of a file's branch diff: its place in the file's diff, and its lines. */
export interface Hunk {
  index: number;
  lines: DiffLine[];
}

/** The hunks of a file's diff, in order. */
export function hunksOf(f: DiffFile): Hunk[] {
  const out: Hunk[] = [];
  let lines: DiffLine[] = [];
  for (const l of [...f.lines, null]) {
    if (l) {
      lines.push(l);
      continue;
    }
    if (lines.length > 0) out.push({ index: out.length, lines });
    lines = [];
  }
  return out;
}

/** The hunk's body as git writes it, which the host checks it against. */
export const hunkBody = (h: Hunk) => h.lines.map((l) => `${l.sign}${l.text}`).join("\n");

/** "lines 12 to 18": where the hunk is in the file on the branch. */
export function where(h: Hunk): string {
  const now = h.lines.filter((l) => l.sign !== "-").map((l) => l.line);
  if (now.length === 0) return `near line ${h.lines[0]!.line}`;
  const [a, b] = [Math.min(...now), Math.max(...now)];
  return a === b ? `line ${a}` : `lines ${a} to ${b}`;
}

/**
 * Asks, a second time while a session runs in checkout, then takes hunk h of
 * path back out of the file there, as the branch diff merge showed it. Said
 * once done; a refusal is shown in the dialog.
 */
export function askUndoHunk(app: Controller, projectId: string, checkout: string, merge: MergeState, path: string, h: Hunk) {
  const name = checkoutName({ checkout });
  confirmWhileRunning(app, {
    projectId,
    checkout,
    title: `Undo this change to ${visible(path)}?`,
    text: `Puts ${where(h)} of ${visible(path)} back as ${visible(merge.into)} has them, in ${name}. It is left there as an uncommitted change, which the session working in ${name} sees. Local history keeps the file as it was.`,
    action: "Undo change",
    busy: "Undoing...",
    danger: true,
    whileRunning: (who) => ({
      title: `Undo it while ${who} running?`,
      text: `A running session that still holds the old text of ${visible(path)} may write it back on its next save, and an edit it is making may be lost. Pausing the session first is safer.`,
      action: "Undo anyway",
    }),
    run: async () => {
      await app.transport.call("vcs.undoHunk", {
        projectId,
        checkout,
        path,
        into: merge.intoCommit,
        commit: merge.commit,
        hunk: h.index,
        lines: hunkBody(h),
      });
      app.say(`Undid the change to ${visible(path)} in ${name}. Commit it there, or tell the session.`);
    },
  });
}
