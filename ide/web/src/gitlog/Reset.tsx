// The Reset dialog: how a reset of the branch to a commit of the log leaves
// the files, and what it takes away, read from the host before anything moves.
import { useState } from "preact/hooks";
import type { ResetMode, ResetPreview } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Segmented } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { plural, visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import { operate } from "./ops.ts";
import { shortId } from "./model.ts";
import { ReadFailed, Waiting } from "../app/ReadFailed.tsx";

export interface ResetSpec {
  checkout: string;
  commit: string;
  /** HEAD as the log showed it. */
  head: string;
}

const modes: { value: ResetMode; label: string }[] = [
  { value: "mixed", label: "Mixed" },
  { value: "soft", label: "Soft" },
  { value: "hard", label: "Hard" },
];

/** What a reset in mode takes away, in words. */
export function resetText(p: ResetPreview, mode: ResetMode, commit: string): string[] {
  const branch = p.branch ? visible(p.branch) : "the folder";
  const lines = [`${plural(p.commits, "commit")} leave ${branch}.${p.unique > 0 ? ` ${p.unique === p.commits ? (p.unique === 1 ? "It is" : "They are") : `${p.unique} of them are`} on no other branch or tag.` : ""}`];
  if (mode === "soft") lines.push("Your files are not changed: the changes those commits made stay staged.");
  else if (mode === "mixed") lines.push("Your files are not changed: the changes those commits made are left in them, unstaged.");
  else {
    const named = p.files.map(visible).join(", ") + (p.filesTotal > p.files.length ? ` and ${p.filesTotal - p.files.length} more` : "");
    lines.push(
      `Your files become as they were at ${shortId(commit)}: the changes those commits made${p.filesTotal > 0 ? `, and the uncommitted changes to ${plural(p.filesTotal, "file")} (${named}),` : ""} are dropped.`,
      "Local history keeps a copy of each file it changes.",
    );
  }
  // The commits stay in git's reflog, so the branch can go back to them.
  lines.push(mode === "hard" && p.filesTotal > 0 ? "Undo, offered after, moves the branch back to its commits; the uncommitted changes come back only from local history." : "Undo, offered after, moves the branch back.");
  return lines;
}

export function ResetDialog({ spec, close }: { spec: ResetSpec; close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const [mode, setMode] = useState<ResetMode>("mixed");
  const base = { projectId: projectId!, checkout: spec.checkout };
  const preview = useLoad(() => app.transport.call("vcs.resetPreview", { ...base, commit: spec.commit, expectedHead: spec.head }), [spec.checkout, spec.commit, spec.head]);
  const run = useAction();
  const reset = () =>
    run.run(async () => {
      // Undo resets back to where the branch was, in the same mode, while it is still where this left it.
      const undo = () =>
        void app.attempt(async () => {
          await operate(app, spec.checkout, () => app.transport.call("vcs.reset", { ...base, commit: spec.head, mode, expectedHead: spec.commit }), `The branch is back at ${shortId(spec.head)}.`);
        });
      await operate(app, spec.checkout, () => app.transport.call("vcs.reset", { ...base, commit: spec.commit, mode, expectedHead: spec.head }), `Reset the branch to ${shortId(spec.commit)}.`, { label: "Undo", run: undo });
      close();
    });
  return (
    <Dialog
      title={`Reset the branch to ${shortId(spec.commit)}?`}
      onCancel={close}
      actions={
        <>
          <Button onClick={close}>Cancel</Button>
          <OwnerButton variant="danger" disabledReason={preview.value ? undefined : "Reading what the reset changes"} busyLabel={run.busy ? "Resetting..." : undefined} onClick={() => void reset()}>
            {mode === "hard" ? "Reset hard" : "Reset"}
          </OwnerButton>
        </>
      }
    >
      <Segmented label="How the files are left" value={mode} onChange={setMode} options={modes} />
      <ReadFailed load={preview} />
      {!preview.value && !preview.error && <Waiting text="Reading what the reset changes..." load={preview} />}
      {preview.value && (
        <div class="reset-text" aria-live="polite">
          {resetText(preview.value, mode, spec.commit).map((l) => (
            <p key={l}>{l}</p>
          ))}
        </div>
      )}
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
