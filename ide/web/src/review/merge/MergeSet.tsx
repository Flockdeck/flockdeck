// Merging every worktree of a set at once: each repository's branch into its
// own project folder, in turn, after one confirmation that names them all.
import type { MergeState } from "../../../../proto/ts/proto.ts";
import { useApp } from "../../app/ctx.ts";
import { useAction } from "../../app/action.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { ErrorText } from "../../controls/index.ts";
import { plural, visible } from "../../app/text.ts";
import { conflictWarning, selfMerge } from "../model.ts";

/** A worktree of the set, as merging all reads it. */
export interface SetMerge {
  path: string;
  name: string;
  merge: MergeState;
}

/** The members with something to merge: a branch that is its project's own, or has no commits of its own, is left be. */
export const toMergeInSet = (members: readonly SetMerge[]): SetMerge[] => members.filter((m) => !selfMerge(m.merge) && m.merge.commits > 0);

/** Why the set cannot be merged at once, naming the first worktree in the way, if it cannot. */
export function setBlocked(members: readonly SetMerge[]): string | undefined {
  const left = toMergeInSet(members);
  if (left.length === 0) return "Nothing in the set is left to merge.";
  for (const m of left) {
    if (m.merge.blocked) return `${visible(m.name)} cannot be merged: ${m.merge.blocked}. Merge the others on their own cards.`;
    const warning = conflictWarning(m.merge);
    if (warning) return `${visible(m.name)}: ${warning}. Merge it on its own card, where its conflicts can be resolved.`;
  }
  return undefined;
}

/** What merging all said: those merged, and the one it stopped at and why. */
export function setMergedText(merged: readonly string[], stopped?: { name: string; why: string }): string {
  const done = merged.length ? `Merged ${merged.map(visible).join(", ")}.` : "";
  const stop = stopped ? `Stopped at ${visible(stopped.name)}: ${stopped.why}${merged.length ? "" : " Nothing was merged."}` : "";
  return [done, stop].filter(Boolean).join(" ");
}

/**
 * Merge all, on the card of one worktree of a set. It reads each member's
 * merge as it asks, so the confirmation names what is there now, and merges
 * only the commits it named; it stops at the first that fails.
 */
export function MergeSet({ projectId, members, done }: { projectId: string; members: readonly { path: string; name: string }[]; done: (text: string) => void }) {
  const app = useApp();
  const action = useAction();
  const ask = async () => {
    const read = await Promise.all(
      members.map(async (m) => ({ ...m, merge: await app.transport.call("vcs.mergePreview", { projectId, checkout: m.path, summary: true }) })),
    );
    const why = setBlocked(read);
    if (why) throw new Error(why);
    const left = toMergeInSet(read);
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Merge ${plural(left.length, "worktree")} of the set?`,
        text: "Each branch is merged into its own project folder, in this order. Merging stops at the first that fails.",
        facts: left.map((m): [string, string] => [m.name, `${visible(m.merge.branch)} into ${visible(m.merge.into)}, ${plural(m.merge.commits, "commit")}`]),
        action: "Merge all",
        busy: "Merging...",
        run: async () => done(await mergeAll(left)),
      },
    });
  };
  const mergeAll = async (left: readonly SetMerge[]) => {
    const merged: string[] = [];
    for (const m of left) {
      try {
        const result = await app.transport.call("vcs.merge", { projectId, checkout: m.path, commit: m.merge.commit, intoCommit: m.merge.intoCommit });
        if (result.conflicts?.length) {
          return setMergedText(merged, { name: m.name, why: `the merge has ${plural(result.conflicts.length, "conflicting file")}, left in its project folder to resolve.` });
        }
      } catch (e) {
        return setMergedText(merged, { name: m.name, why: (e as Error).message + "." });
      }
      merged.push(m.name);
    }
    return setMergedText(merged);
  };
  return (
    <>
      <OwnerButton disabledReason={action.busy ? "Reading the set..." : undefined} onClick={() => void action.run(ask)}>
        Merge all {members.length}...
      </OwnerButton>
      {action.error && <ErrorText as="span">{action.error}</ErrorText>}
    </>
  );
}
