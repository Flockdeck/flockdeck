// The checkout's stashes: changes put aside, to bring back or drop.
import type { Stash } from "../../../proto/ts/proto.ts";
import { Button, ErrorText, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { operate } from "./ops.ts";
import { whenText } from "./model.ts";
import { visible } from "../app/text.ts";
import { ReadFailed, Waiting } from "../app/ReadFailed.tsx";
import { hostHas } from "../app/hostcaps.ts";

/** What Stashes says with none: what a stash is, and where one is made. */
export const noStashesText = "No stashes. A stash sets changes aside without committing them. Stash files from Changes.";

export function StashesTab({ checkout }: { checkout: string }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const base = { projectId: projectId!, checkout };
  const list = useLoad(() => app.transport.call("vcs.stashes", base), [projectId, checkout], {
    follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && (e.checkout ?? "") === checkout && again())],
  });
  const action = useAction();

  if (list.error) return <ReadFailed load={list} title="Cannot list the stashes" />;
  if (!list.value) return <Waiting text="Loading stashes..." load={list} />;
  const why = app.whyReadOnly ?? (action.busy ? "Working..." : undefined);
  const unstash = (s: Stash, keep: boolean) =>
    action.run(() => operate(app, checkout, () => app.transport.call("vcs.unstash", { ...base, id: s.id, keep }), keep ? "Applied the stash." : "Brought the stash back and dropped it."));
  // On the commit it was made on, the stash applies without conflicts.
  const toBranch = (s: Stash) =>
    app.store.set({
      dialog: {
        kind: "rename",
        title: `New branch from the stash ${visible(s.message)}`,
        value: "",
        label: "Branch name",
        action: "Create",
        run: (name) =>
          operate(app, checkout, () => app.transport.call("vcs.stashBranch", { ...base, id: s.id, name }), `Checked out the new branch ${visible(name)} with the stash applied.`),
      },
    });
  // A host that returns the dropped stash can put it back, so a drop is not asked about: Undo is offered.
  const restores = hostHas(app, "restoreDropped");
  const dropNow = (s: Stash) =>
    action.run(async () => {
      const gone = await app.transport.call("vcs.stashDrop", { ...base, id: s.id });
      app.say(`Dropped the stash ${visible(s.message)}.`, {
        label: "Undo",
        run: () =>
          void app.attempt(async () => {
            await app.transport.call("vcs.stashRestore", { ...base, commit: gone.commit, message: gone.message });
            app.say(`The stash ${visible(s.message)} is back.`);
          }),
      });
    });
  const drop = (s: Stash) =>
    restores ? void dropNow(s) : app.store.set({
      dialog: {
        kind: "confirm",
        title: "Drop this stash?",
        text: `${visible(s.message)}. Its changes are lost, and this cannot be undone.`,
        action: "Drop",
        busy: "Dropping...",
        danger: true,
        run: () => app.transport.call("vcs.stashDrop", { ...base, id: s.id }).then(() => undefined),
      },
    });
  return (
    <div class="diff">
      <div class="crumbs">Stashes of this folder, newest first</div>
      {action.error && <ErrorText>{action.error}</ErrorText>}
      {list.value.stashes.length === 0 && <Placeholder action={{ label: "Open Changes", run: () => app.showTool("changes", false) }}>{noStashesText}</Placeholder>}
      <div class="diff-rows" role="list">
        {list.value.stashes.map((s) => (
          <div role="listitem" class="change" key={s.id}>
            <div class="grow change-names">
              <span class="change-path">{visible(s.message)}</span>
              <span class="list-line">{whenText(s.date)}</span>
            </div>
            <Button small variant="link" label={`Pop ${visible(s.message)}`} disabledReason={why} onClick={() => void unstash(s, false)}>
              Pop
            </Button>
            <Button small variant="link" label={`Apply ${visible(s.message)}`} disabledReason={why} onClick={() => void unstash(s, true)}>
              Apply
            </Button>
            <Button small variant="link" label={`To branch: apply ${visible(s.message)} to a new branch`} disabledReason={why} onClick={() => toBranch(s)}>
              To branch...
            </Button>
            <Button small variant="link" label={`${restores ? "Drop" : "Drop..."} ${visible(s.message)}`} disabledReason={why} onClick={() => drop(s)}>
              {restores ? "Drop" : "Drop..."}
            </Button>
          </div>
        ))}
      </div>
    </div>
  );
}
