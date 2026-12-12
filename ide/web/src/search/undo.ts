// Undoing a replace in files: each file goes back to the local history
// version kept just before it, while it is still as the replace left it.
import type { RefusedFile, ReplacedFile } from "../../../proto/ts/proto.ts";
import { HostError, type Transport } from "../net/transport.ts";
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
    try {
      // The host restores only while the file still holds the replace's
      // version, so a write since, even one history never saw, is kept.
      await t.call("history.restore", { ...at, path: f.path, id: f.before, while: f.after });
      out.restored.push(f.path);
    } catch (e) {
      if (!(e instanceof HostError) || (e.code !== "conflict" && e.code !== "not_found")) throw e;
      out.left.push({ path: f.path, reason: e.code === "conflict" ? "it changed since the replace" : "local history did not keep it" });
    }
  }
  return out;
}

export const undoneText = (u: Undone): string => (u.restored.length > 0 ? `Put back ${plural(u.restored.length, "file")}.` : "Nothing was put back.");
