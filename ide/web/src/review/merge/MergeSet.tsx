// Merging every worktree of a set at once: each repository's branch into its
// own project folder, in turn, after one confirmation that names them all.
import type { MergeState } from "../../../../proto/ts/proto.ts";
import { useApp } from "../../app/ctx.ts";
import { useAction } from "../../app/action.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { ErrorText } from "../../controls/index.ts";
import { nameList, plural, visible } from "../../app/text.ts";
import { conflictWarning, selfMerge } from "../model.ts";
import { errorText } from "../../app/errors.ts";

/** A worktree of the set, as merging all reads it. */
export interface SetMerge {
  path: string;
  name: string;
  merge: MergeState;
}

/** The members with something to merge: a branch that is its project's own, or has no commits of its own, is left be. */
export const toMergeInSet = (members: readonly SetMerge[]): SetMerge[] => members.filter((m) => !selfMerge(m.merge) && m.merge.commits > 0);

/** text ending in one full stop, as a host's message may already. */
const ended = (text: string) => text.replace(/\.?$/, ".");

/** Why the set cannot be merged at once, naming the first worktree in the way, if it cannot. */
export function setBlocked(members: readonly SetMerge[]): string | undefined {
  const left = toMergeInSet(members);
  if (left.length === 0) return "Nothing in the set is left to merge.";
  for (const m of left) {
    if (m.merge.blocked) return `${visible(m.name)} cannot be merged: ${ended(m.merge.blocked)} Merge the others on their own cards.`;
    const warning = conflictWarning(m.merge);
    if (warning) return `${visible(m.name)}: ${warning}. Merge it on its own card, where its conflicts can be resolved.`;
  }
  return undefined;
}

/** What merging all said: those merged, the one it stopped at and why, and those after it, not merged. */
export function setMergedText(merged: readonly string[], stopped?: { name: string; why: string }, after: readonly string[] = []): string {
  const done = merged.length ? `Merged ${merged.map(visible).join(", ")}.` : "";
  const stop = stopped ? `Stopped at ${visible(stopped.name)}: ${ended(stopped.why)}${merged.length || after.length ? "" : " Nothing was merged."}` : "";
  const left = stopped && after.length ? `${nameList(after.map(visible), 4)} ${after.length === 1 ? "was" : "were"} not merged.` : "";
  return [done, stop, left].filter(Boolean).join(" ");
}

/** What merging all came to: what to say, and the files left in conflict by the one it stopped at, if any. */
export interface SetMerged {
  text: string;
  conflicts?: string[];
}

/**
 * Merge all, on the card of one worktree of a set. It reads each member's
 * merge as it asks, so the confirmation names what is there now, and merges
 * only the commits it named; it stops at the first that fails.
 */
export function MergeSet({ projectId, members, done }: { projectId: string; members: readonly { path: string; name: string }[]; done: (merged: SetMerged) => void }) {
  const app = useApp();
  const action = useAction();
  const ask = async () => {
    const read = await Promise.all(
      members.map(async (m) => ({ ...m, merge: await app.transport.call("vcs.mergePreview", { projectId, checkout: m.path, summary: true }) })),
    );
    const left = toMergeInSet(read);
    const why = setBlocked(read);
    if (why) throw new Error(why);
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
  const mergeAll = async (left: readonly SetMerge[]): Promise<SetMerged> => {
    const merged: string[] = [];
    for (const [i, m] of left.entries()) {
      const after = left.slice(i + 1).map((x) => x.name);
      try {
        const result = await app.transport.call("vcs.merge", { projectId, checkout: m.path, commit: m.merge.commit, intoCommit: m.merge.intoCommit });
        if (result.conflicts?.length) {
          const why = `the merge has ${plural(result.conflicts.length, "conflicting file")}, left in its project folder to resolve`;
          return { text: setMergedText(merged, { name: m.name, why }, after), conflicts: result.conflicts.map((c) => c.path) };
        }
      } catch (e) {
        return { text: setMergedText(merged, { name: m.name, why: errorText(e, app.machine) }, after) };
      }
      merged.push(m.name);
    }
    return { text: setMergedText(merged) };
  };
  return (
    <>
      <OwnerButton disabledReason={action.busy ? "Reading the set..." : undefined} onClick={() => void action.run(ask)}>
        {/* Not counted here: only reading each one says which have something to merge, and the confirmation counts those. */}
        Merge all...
      </OwnerButton>
      {action.error && <ErrorText as="span">{action.error}</ErrorText>}
    </>
  );
}
