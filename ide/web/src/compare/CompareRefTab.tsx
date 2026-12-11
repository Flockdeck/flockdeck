// A file at a branch or commit, on the left, beside the working copy, with
// any unsaved text, on the right. The phone shows them in one column.
import type { ComponentChildren } from "preact";
import { Announce, Banner, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { useStore } from "../app/store.ts";
import { Compare } from "../editor/views.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { baseOf } from "../files/ops.ts";
import { BranchPick } from "../gitlog/BranchPick.tsx";
import { compare, readAtRef, readWorking, refLabel, type Side } from "./model.ts";
import { onFilesChanged } from "./follow.ts";
import { visible } from "../app/text.ts";

export function CompareRefTab({ tab }: { tab: Extract<Tab, { kind: "compareRef" }> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId, width } = useAppPick("projectId", "width");
  const unified = width === "phone";
  const file = app.fileRef(tab);
  const buffer = useStore(app.buffers.store).all[fileKey(file)];
  // Unsaved text is the working copy as the editor has it.
  const unsaved: Side | undefined = buffer?.status === "ready" ? { kind: "text", text: buffer.text } : undefined;
  const isBranch = tab.ref && !/^[0-9a-f]{40,64}$/.test(tab.ref);
  // A branch moves with a commit in any of the project's checkouts; a commit does not.
  const at = useLoad(async () => (tab.ref ? readAtRef(app.transport, file, tab.ref) : undefined), [tab.path, tab.checkout, tab.ref], {
    follow: (again) => (isBranch ? [app.transport.on("vcs.changed", (e) => e.projectId === projectId && again())] : []),
  });
  const disk = useLoad(() => (unsaved ? Promise.resolve(undefined) : readWorking(app.transport, file)), [tab.path, tab.checkout, !!unsaved], {
    follow: (again) => [onFilesChanged(app.transport, projectId, tab.checkout, again, [tab.path])],
  });
  const working = unsaved ?? disk.value;

  const name = visible(baseOf(tab.path));
  const pick = (
    <BranchPick
      label={`Compare ${name} with`}
      value={tab.ref ?? ""}
      first="Pick a branch"
      extra={tab.ref && !isBranch ? [{ value: tab.ref, label: refLabel(tab.ref) }] : []}
      focus={!tab.ref}
      onPick={(ref) => ref && open({ kind: "compareRef", path: tab.path, checkout: tab.checkout, ref })}
    />
  );
  // What the tab shows, and what a screen reader is told of it: the focus
  // stays on the branch pick while the comparison loads below it.
  const view = (): { said: string; node: ComponentChildren } => {
    if (!tab.ref) return { said: "", node: <Placeholder>Pick a branch to compare {name} with.</Placeholder> };
    const error = at.error ?? disk.error;
    if (error) return { said: "", node: <Banner tone="error" title={`Cannot compare ${name}`}>{error}</Banner> };
    if (!at.value || !working) return { said: "", node: <Loading text="Opening..." /> };
    const c = compare(tab.path, tab.ref, at.value, working);
    if (c.kind === "note") return { said: c.note, node: <Placeholder>{c.note}</Placeholder> };
    const right = buffer && isDirty(buffer) ? "The working copy, with unsaved changes" : "The working copy";
    const sides = unified
      ? `Struck-through lines are ${name} on ${refLabel(tab.ref)}; the rest is ${right.toLowerCase()}.`
      : `Left: ${name} on ${refLabel(tab.ref)}. Right: ${right.toLowerCase()}.`;
    const notes = `${sides} ${c.notes.join(" ")}`.trim();
    return {
      said: notes,
      node: (
        <>
          <p class="muted compare-notes">{notes}</p>
          <Compare path={tab.path} left={c.left} right={c.right} names={[`${name} on ${refLabel(tab.ref)}`, right]} unified={unified} />
        </>
      ),
    };
  };
  const { said, node } = view();
  return (
    <div class="file-tab compare-ref">
      {pick}
      <Announce text={said} />
      {node}
    </div>
  );
}
