// Undoing a replace in files: each file goes back to the local history
// version kept just before it, while it is still as the replace left it.
import type { RefusedFile, ReplacedFile } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import { plural } from "../app/text.ts";

/** What an undo did: the files put back, and those left as they are, with why. */
export interface Undone {
  restored: string[];
  left: RefusedFile[];
}

/** Whether any file of a replace can be put back. */
export const undoable = (replaced: ReplacedFile[]): boolean => replaced.some((f) => f.before && f.after);

/** Puts back each replaced file that has not changed since. */
export async function undoReplace(t: Pick<Transport, "call">, at: { projectId: string; checkout: string }, replaced: ReplacedFile[]): Promise<Undone> {
  const out: Undone = { restored: [], left: [] };
  for (const f of replaced) {
    if (!f.before || !f.after) {
      out.left.push({ path: f.path, reason: "local history did not keep it" });
      continue;
    }
    const { entries } = await t.call("history.list", { ...at, path: f.path });
    // Its newest version is no longer the replace's: something wrote it since.
    if (entries[0]?.id !== f.after) {
      out.left.push({ path: f.path, reason: "it changed since the replace" });
      continue;
    }
    await t.call("history.restore", { ...at, path: f.path, id: f.before });
    out.restored.push(f.path);
  }
  return out;
}

export const undoneText = (u: Undone): string => (u.restored.length > 0 ? `Put back ${plural(u.restored.length, "file")}.` : "Nothing was put back.");
