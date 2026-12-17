// What the worktrees view says: of each tree, of the sessions that share a
// folder (shared.ts), and of the overlap between trees, which comes from the
// host, from git.
import { MaxIgnoredPaths, type IgnoredFiles, type MergeOrder, type Overlap, type Session, type Worktree, type WorktreeList } from "../../../proto/ts/proto.ts";
import { baseOf } from "../files/paths.ts";
import { nameList, plural, sizeText, visible } from "../app/text.ts";
import { folderKey } from "../repos/repos.ts";
import { checkoutName } from "../sessions/model.ts";
import type { Shared } from "./shared.ts";

export function sharedText(s: Shared): string {
  const names = s.sessions.map((x) => x.name);
  const who = names.length === 2 ? `${names[0]} and ${names[1]} both` : `${names.length} sessions`;
  const what = s.files.length === 1 ? visible(s.files[0]!) : `${s.files.length} of the same files`;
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

/** The project folder's branch, or its commit when it is on no branch. */
const ontoText = (onto: string) => (onto ? visible(onto) : "the project folder's commit");

/** How far a worktree's branch is behind the project folder's, "" when it is not. */
export function behindText(w: Worktree, onto: string): string {
  if (w.main || w.prunable || !w.behind) return "";
  return `${plural(w.behind, "commit")} behind ${ontoText(onto)}${w.behind >= StaleBehind ? ", stale" : ""}`;
}

/**
 * Where a worktree's branch stands for merging into the project's: whether it
 * merges cleanly now, and which branches would then need a rebase. nameOf
 * names a worktree by its path; "" when the branch was not compared.
 */
export function orderText(o: MergeOrder | undefined, nameOf: (path: string) => string, onto: string): string {
  if (!o) return "";
  if (!o.clean) return `conflicts with ${ontoText(onto)}: rebase it first`;
  if (!o.breaks?.length) return "merges cleanly now";
  const then = o.breaks.map((b) => `${visible(nameOf(b.path))} (${b.files.length === 1 ? visible(b.files[0]!) : plural(b.files.length, "file")})`);
  return `merges cleanly now; then ${then.join(", ")} ${o.breaks.length === 1 ? "needs" : "need"} a rebase`;
}

/** Where the worktree at path stands in the merge order, if it was compared. */
export const orderOf = (list: WorktreeList, path: string): MergeOrder | undefined => list.order?.find((o) => o.path === path);

/** A worktree by its branch, as the overlap and merge order name it. */
export const branchAt = (list: WorktreeList, path: string): string => list.worktrees.find((w) => w.path === path)?.branch ?? path;

/** The branch of the repository's own checkout, which w's branch merges into and is rebased onto. */
export const mainBranch = (list: WorktreeList, w: Pick<Worktree, "repo">): string => list.worktrees.find((x) => x.main && (x.repo ?? "") === (w.repo ?? ""))?.branch ?? "";

/** Where the worktree at path stands for merging, as orderText says it: "" when it was not compared. */
export function mergeLine(list: WorktreeList, path: string): string {
  const w = list.worktrees.find((x) => x.path === path);
  return w ? orderText(orderOf(list, path), (p) => branchAt(list, p), mainBranch(list, w)) : "";
}

/** What the worktree at path shares with the other tree of an overlap: the files, and whether they will conflict. */
export function overlapText(o: Overlap, path: string, nameOf: (path: string) => string): string {
  const other = visible(nameOf(o.a === path ? o.b : o.a));
  const files = o.conflicts ?? o.files;
  const what = files.length === 1 ? visible(baseOf(files[0]!)) : `${files.length} files`;
  return o.conflicts ? `will conflict with ${other} in ${what}` : `${what} shared with ${other}`;
}

/** The files sessions sharing the checkout have both edited, by name; "" for none. */
export function sharedFilesText(overlaps: readonly Shared[], checkout: string): string {
  const files = overlaps.find((s) => s.checkout === checkout)?.files ?? [];
  return files.length ? `${files.map((f) => visible(baseOf(f))).join(", ")} shared` : "";
}

/**
 * The branches that merge cleanly now and make no other conflict, so may land
 * first, by path.
 */
export const landFirst = (order: readonly MergeOrder[]): string[] => order.filter((o) => o.clean && !o.breaks?.length).map((o) => o.path);

/** Which branches may land first, said when more than one was compared; "" otherwise. */
export function landFirstText(list: WorktreeList, nameOf: (path: string) => string): string {
  const first = list.order && list.order.length > 1 ? landFirst(list.order) : [];
  return first.length ? `Can land first, breaking no other branch: ${first.map((p) => visible(nameOf(p))).join(", ")}.` : "";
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

/**
 * What discarding a worktree's work deletes, said before it goes: its
 * folder, its branch with the commits not merged into, and its work not
 * committed, and which running sessions end first.
 */
export function discardText(w: Pick<Worktree, "path" | "branch" | "ahead" | "dirty">, into: string, running: readonly string[], ignored: string): string {
  const work = [
    w.ahead ? `${plural(w.ahead, "commit")} not merged${into ? ` into ${visible(into)}` : ""}` : "",
    w.dirty ? `${plural(w.dirty, "file")} not committed` : "",
  ].filter(Boolean);
  const what = w.branch ? `the folder ${visible(w.path)} and its branch ${visible(w.branch)}` : `the folder ${visible(w.path)}`;
  return [
    `Deletes ${what}${work.length ? `, with ${work.join(" and ")}` : ""}. The work is deleted, not merged. The audit log names a commit that holds it for 30 days.`,
    running.length ? `${nameList(running.map(visible), 3)} ${running.length === 1 ? "is" : "are"} ended first.` : "",
    ignored,
  ]
    .filter(Boolean)
    .join(" ");
}

/**
 * A worktree's name: its folder's, but for one in a worktree set, whose
 * folder is named for its repository, the set's folder and the repository,
 * so that it does not read as the repository itself.
 */
export function treeName(w: Pick<Worktree, "path" | "repo">): string {
  const path = w.path.replaceAll("\\", "/").replace(/\/+$/, "");
  if (!w.repo || !folderKey(path).endsWith("/" + folderKey(w.repo))) return checkoutName({ checkout: w.path });
  return checkoutName({ checkout: path.slice(0, -w.repo.length - 1) }) + "/" + visible(w.repo);
}

/** The project's own worktrees, past the main one and any whose folder is gone. */
export const ownTrees = (list: WorktreeList) => list.worktrees.filter((w) => !w.main && !w.prunable);

/** The worktrees whose branch is not merged yet: those with work left to merge. */
export const toMerge = (list: WorktreeList) => ownTrees(list).filter((w) => !w.merged);

/** Said at the top of Review with branches to merge. */
export const toMergeText = (n: number) => `${plural(n, "branch", "branches")} to merge`;

/**
 * The other repositories of the worktree set that the worktree at checkout
 * belongs to, as paths from the set's folder, from the session started in
 * the set; none for a worktree in no set.
 */
export function setOthers(sessions: readonly Pick<Session, "checkout" | "worktrees">[], checkout: string): string[] {
  const key = folderKey(checkout);
  return setMembers(sessions, checkout)
    .filter((m) => folderKey(m.path) !== key)
    .map((m) => m.name);
}

/**
 * Every worktree of the set that the worktree at checkout belongs to, its own
 * included, with each one's name from the set's folder; none for a worktree
 * in no set.
 */
export function setMembers(sessions: readonly Pick<Session, "checkout" | "worktrees">[], checkout: string): { path: string; name: string }[] {
  const key = folderKey(checkout);
  const s = sessions.find((s) => s.worktrees?.some((w) => folderKey(w) === key));
  if (!s) return [];
  const slashed = (path: string) => path.replaceAll("\\", "/").replace(/\/+$/, "");
  const set = slashed(s.checkout);
  return s.worktrees!.map((path) => ({ path, name: slashed(path).slice(set.length + 1) || path }));
}

/** What a merge card says of the rest of a worktree set, or undefined for no set. */
export const setText = (others: readonly string[]) =>
  others.length ? `One of a worktree set: ${nameList(others.map(visible), 4)} ${others.length === 1 ? "is merged on its own card" : "are merged on their own cards"}.` : undefined;
