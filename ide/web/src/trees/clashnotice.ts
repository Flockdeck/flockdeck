// The notice of trees newly predicted to conflict. It loads with the first
// such clash, not with the first screen.
import type { Overlap, WorktreeList } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";
import { treeName } from "./forecast.ts";

/** The notice of new clashes: which trees, in which files, and what keeps them apart. */
export function newClashText(list: WorktreeList, clashes: readonly Overlap[]): string {
  const name = (path: string) => treeName(list, path);
  const files = (o: Overlap) => {
    const shown = o.conflicts!.slice(0, 3).map(visible).join(", ");
    return o.conflicts!.length > 3 ? `${shown} and ${o.conflicts!.length - 3} more` : shown;
  };
  const each = clashes.map((o, i) => `${name(o.a)} and ${name(o.b)}${i === 0 ? " are now predicted to conflict" : ""} in ${files(o)}`);
  const all = each.length > 1 ? `${each.slice(0, -1).join(", ")}, and ${each.at(-1)}` : (each[0] ?? "");
  // With the project folder's branch, as once another worktree is merged into
  // it, there is no merging that one first: the worktree is rebased onto it.
  const main = (path: string) => !!list.worktrees.find((w) => w.path === path)?.main;
  const onMain = clashes.every((o) => main(o.a) !== main(o.b));
  if (onMain) {
    const behind = [...new Set(clashes.map((o) => name(main(o.a) ? o.b : o.a)))];
    const base = [...new Set(clashes.map((o) => name(main(o.a) ? o.a : o.b)))];
    const who = behind.length === 1 ? behind[0]! : "each worktree";
    return `${all}. Rebase ${who} onto ${base.length === 1 ? base[0] : "its project branch"} to resolve them in ${behind.length === 1 ? "its" : "its own"} worktree, before it merges.`;
  }
  return `${all}. Merging one first and rebasing the other keeps them apart.`;
}
