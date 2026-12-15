// The tracked files of the working tree that differ from a branch or commit,
// each opening the file at it beside the working copy.
import { Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { BranchPick } from "../gitlog/BranchPick.tsx";
import { ChangedFiles } from "../gitlog/ChangedFiles.tsx";
import { refLabel } from "./model.ts";
import { capital } from "../app/text.ts";
import { onFilesChanged } from "./follow.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

/** The files that differ between two commits, each opening with the older on the left. */
export function CompareCommitsTab({ tab }: { tab: Extract<Tab, { kind: "compareCommits" }> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppPick("projectId");
  const diff = useLoad(() => app.transport.call("vcs.worktreeDiff", { projectId: projectId!, checkout: tab.checkout, ref: tab.ref, from: tab.from }), [projectId, tab.checkout, tab.from, tab.ref]);
  if (diff.error) return <ReadFailed load={diff} title="Cannot compare the commits" />;
  if (!diff.value) return <Loading text="Comparing..." load={diff} />;
  const [older, newer] = [refLabel(tab.from), refLabel(tab.ref)];
  return (
    <div class="diff">
      <p class="muted compare-notes">
        Files that differ from {older}, the older, to {newer}, the newer. Each opens with {older} on the left.
      </p>
      <div class="diff-rows">
        <ChangedFiles
          files={diff.value.files}
          truncated={diff.value.truncated}
          none={`${capital(older)} and ${newer} hold the same files.`}
          // Both sides are read at a commit, by the path from the repository's top.
          show={(f) => open({ kind: "compareRef", path: f.path, checkout: tab.checkout, ref: diff.value!.from ?? tab.from, topAt: diff.value!.commit })}
        />
      </div>
    </div>
  );
}

export function CompareTreeTab({ tab }: { tab: Extract<Tab, { kind: "compareTree" }> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppPick("projectId");
  const diff = useLoad(
    async () => (tab.ref ? app.transport.call("vcs.worktreeDiff", { projectId: projectId!, checkout: tab.checkout, ref: tab.ref }) : undefined),
    [projectId, tab.checkout, tab.ref],
    // A branch moves with a commit in any of the project's checkouts, and the tree with any change to it.
    {
      follow: (again) => [
        app.transport.on("vcs.changed", (e) => e.projectId === projectId && again()),
        onFilesChanged(app.transport, projectId, tab.checkout, again),
      ],
    },
  );
  const isBranch = tab.ref && !/^[0-9a-f]{40,64}$/.test(tab.ref);
  const body = () => {
    if (!tab.ref) return <Placeholder>Pick a branch to compare the working tree with.</Placeholder>;
    if (diff.error) return <ReadFailed load={diff} title="Cannot compare the working tree" />;
    if (!diff.value) return <Loading text="Comparing..." load={diff} />;
    const ref = tab.ref;
    return (
      <>
        <p class="muted compare-notes">Files that differ between {refLabel(ref)} and the working tree. Untracked files are not compared.</p>
        <div class="diff-rows">
          <ChangedFiles
            files={diff.value.files}
            truncated={diff.value.truncated}
            none={`The working tree is the same as ${refLabel(ref)}.`}
            show={(f) => open({ kind: "compareRef", path: f.path, checkout: tab.checkout, ref })}
          />
        </div>
      </>
    );
  };
  return (
    <div class="diff">
      <BranchPick
        label="Compare the working tree with"
        value={tab.ref ?? ""}
        first="Pick a branch"
        extra={tab.ref && !isBranch ? [{ value: tab.ref, label: refLabel(tab.ref) }] : []}
        focus={!tab.ref}
        onPick={(ref) => ref && open({ kind: "compareTree", checkout: tab.checkout, ref })}
      />
      {body()}
    </div>
  );
}
