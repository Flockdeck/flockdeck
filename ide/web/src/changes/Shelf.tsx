// The shelf: changes put aside as named patches that Flockdeck keeps for the
// repository, outside it. Whole files are shelved from Changes, single hunks
// from a diff, and the Shelf list in Changes brings them back, shows them and
// deletes them.
import { useState } from "preact/hooks";
import type { Shelf, ShelfHunk } from "../../../proto/ts/proto.ts";
import { Button, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { useLoad } from "../app/load.ts";
import type { Controller } from "../app/controller.ts";
import { nameList, plural, visible } from "../app/text.ts";
import { whenText } from "../gitlog/model.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

type Base = { projectId: string; checkout: string };
type ShelfWindow = Pick<Controller, "store" | "transport" | "say" | "refreshStatus" | "state" | "machine">;

/** The name a new shelf is offered: what it holds. */
export const shelfName = (paths: readonly string[]) => (paths.length === 1 ? `Changes to ${paths[0]}` : `Changes to ${paths.length} files`);

/**
 * Asks for a name, then puts what is chosen on a shelf and reverts it in the
 * checkout: whole files, or hunks of one.
 */
export function shelve(w: ShelfWindow, base: Base, what: { paths: string[] } | { path: string; hunks: Omit<ShelfHunk, "path">[] }): void {
  const paths = "paths" in what ? what.paths : [what.path];
  const some = "paths" in what ? (paths.length === 1 ? visible(paths[0]!) : `${paths.length} files`) : `${plural(what.hunks.length, "hunk")} of ${visible(what.path)}`;
  w.store.set({
    dialog: {
      kind: "rename",
      title: `Shelve the changes to ${some}`,
      value: shelfName(paths),
      label: "Name",
      action: "Shelve",
      run: async (name) => {
        const chosen = "paths" in what ? { paths } : { hunks: what.hunks.map((h) => ({ ...h, path: what.path })) };
        const shelf = await w.transport.call("vcs.shelve", { ...base, name, ...chosen });
        w.say(shelvedText(some, hostHas(w, "shelveLeft") ? (shelf.left ?? []) : []));
        await w.refreshStatus();
      },
    },
  });
}

/**
 * What a shelve did: the files written while it was made were left as they
 * are, since each holds what the shelf does not.
 */
export function shelvedText(some: string, left: readonly string[]): string {
  if (left.length === 0) return `Shelved the changes to ${some}.`;
  const names = nameList(left.map(visible), 5);
  return `Shelved the changes to ${some}. ${names} changed while shelving, so ${left.length === 1 ? "it was" : "they were"} left as ${left.length === 1 ? "it is" : "they are"}.`;
}

/** The repository's shelves, newest first, under the changed files. */
export function ShelfList({ base }: { base: Base }) {
  const app = useApp();
  const list = useLoad(() => app.transport.call("vcs.shelves", base), [base.projectId, base.checkout], {
    skip: app.readOnly,
    follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === base.projectId && again())],
  });
  const action = useAction();
  const [shown, setShown] = useState<{ id: string; diff: string }>();
  const shelves = list.value?.shelves ?? [];
  if (app.readOnly) return null;
  if (list.error) return <ReadFailed load={list} title="Cannot list the shelves" />;
  if (shelves.length === 0) return null;
  const why = action.busy ? "Working..." : undefined;

  const unshelve = (s: Shelf) =>
    action.run(async () => {
      try {
        const res = await app.transport.call("vcs.unshelve", { ...base, id: s.id });
        const failed = res.failed ?? [];
        if (failed.length === 0) app.say(`Unshelved ${visible(s.name)}.`);
        else app.store.set({ gitError: `${failed.map(visible).join(", ")} did not apply cleanly: a conflict is marked in the file to resolve, and a file git could not merge is left as it was. The shelf ${visible(s.name)} is kept.` });
      } finally {
        await app.refreshStatus();
        await list.again();
      }
    });
  const preview = (s: Shelf) =>
    action.run(async () => {
      if (shown?.id === s.id) return setShown(undefined);
      const d = await app.transport.call("vcs.shelfDiff", { ...base, id: s.id });
      setShown({ id: s.id, diff: d.diff.replaceAll("\r\n", "\n") });
    });
  const remove = (s: Shelf) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete the shelf ${visible(s.name)}?`,
        text: `Its changes to ${plural(s.files.length, "file")} are lost, and this cannot be undone.`,
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.shelfDrop", { ...base, id: s.id });
          if (shown?.id === s.id) setShown(undefined);
          await list.again();
        },
      },
    });

  return (
    <section class="shelf" aria-label="Shelf">
      <h3 class="shelf-title">Shelf</h3>
      {action.error && <ErrorText>{action.error}</ErrorText>}
      <div role="list">
        {shelves.map((s) => (
          <div key={s.id} role="listitem">
            <div class="change">
              <div class="grow change-names">
                <span class="change-path" title={s.files.map(visible).join("\n")}>
                  {visible(s.name)}
                </span>
                <span class="list-line">
                  {plural(s.files.length, "file")}, {whenText(s.date)}
                </span>
              </div>
              <Button small variant="link" label={`Unshelve ${visible(s.name)}`} disabledReason={why} onClick={() => void unshelve(s)}>
                Unshelve
              </Button>
              <Button small variant="link" label={`${shown?.id === s.id ? "Hide" : "Show"} the diff of ${visible(s.name)}`} pressed={shown?.id === s.id} disabledReason={why} onClick={() => void preview(s)}>
                Diff
              </Button>
              <Button small variant="link" label={`Delete ${visible(s.name)}`} disabledReason={why} onClick={() => remove(s)}>
                Delete...
              </Button>
            </div>
            {shown?.id === s.id && (
              <pre class="output shelf-diff" aria-label={`Diff of ${visible(s.name)}`}>
                {visible(shown.diff)}
              </pre>
            )}
          </div>
        ))}
      </div>
    </section>
  );
}
