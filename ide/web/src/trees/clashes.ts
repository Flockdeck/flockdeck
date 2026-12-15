// Which working trees a session's tree is predicted to conflict with, as its
// row and its mark say it. Apart from the forecast, which the entry holds.
import type { Session, WorktreeList } from "../../../proto/ts/proto.ts";
import { treeName, type ForecastState } from "./forecast.ts";
import { plural } from "../app/text.ts";

/** Another working tree that one is predicted to conflict with, and in which files. */
export interface Clash {
  other: string;
  name: string;
  files: string[];
}

/** The working tree a checkout is: the project folder's for "", when it is one repository's. */
function treeOf(list: WorktreeList, checkout: string): string | undefined {
  if (checkout !== "") return checkout;
  const mains = list.worktrees.filter((w) => w.main);
  return mains.length === 1 ? mains[0]!.path : undefined;
}

/** The trees the checkout's tree is predicted to conflict with. */
export function clashesOf(list: WorktreeList | undefined, checkout: string): Clash[] {
  const at = list && treeOf(list, checkout);
  if (!list || !at) return [];
  const name = (path: string) => treeName(list, path);
  return list.overlaps
    .filter((o) => o.conflicts?.length && (o.a === at || o.b === at))
    .map((o) => {
      const other = o.a === at ? o.b : o.a;
      return { other, name: name(other), files: o.conflicts! };
    });
}

/** What a session's mark says: which trees, and in how many files each. */
export function clashText(clashes: readonly Clash[]): string {
  const each = clashes.map((c) => `${c.name} in ${plural(c.files.length, "file")}`);
  const all = each.length > 1 ? `${each.slice(0, -1).join(", ")} and ${each.at(-1)}` : (each[0] ?? "");
  return `Predicted to conflict with ${all}.`;
}

/** What a session's tree is predicted to conflict with, from the window's forecast; none for an ended session. */
export function sessionClashes(f: ForecastState, s: Pick<Session, "projectId" | "checkout" | "state">): Clash[] {
  return s.state === "exited" || f.projectId !== s.projectId ? [] : clashesOf(f.list, s.checkout);
}
