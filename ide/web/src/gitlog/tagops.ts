// What can be done with a tag picked in the Branches popup.
import type { Tag } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";
import { newBranch, type BranchAction, type BranchWindow } from "./branchops.ts";

type Base = { projectId: string; checkout: string };

/**
 * Deletes a tag here, or here and on the remote. With undo, the host returns
 * what the tag held, and Undo makes it again exactly; on the remote it is gone
 * for good.
 */
function del(w: BranchWindow, base: Base, name: string, remote: boolean, undo: boolean) {
  return async () => {
    const gone = await w.transport.call("vcs.tagDelete", { ...base, name, ...(remote ? { remote } : {}) });
    if (remote || !undo) return w.say(remote ? `Deleted the tag ${visible(name)} here and on the remote.` : `Deleted the tag ${visible(name)}.`);
    w.say(`Deleted the tag ${visible(name)}.`, {
      label: "Undo",
      run: () =>
        void w.transport.call("vcs.tagRestore", { ...base, name, object: gone.object }).then(
          () => w.say(`The tag ${visible(name)} is back.`),
          (e: unknown) => w.say(`Cannot put the tag ${visible(name)} back: ${e instanceof Error ? e.message : String(e)}`),
        ),
    });
  };
}

/** Asks before deleting a tag on the remote, which nothing brings back. */
function deleteOnRemote(w: BranchWindow, base: Base, name: string): void {
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Delete ${visible(name)} on the remote too?`,
      text: "Anyone who fetched the tag keeps it, and anything that points at it, such as a release or a build, loses it. This cannot be undone.",
      action: "Delete on the remote",
      busy: "Deleting...",
      danger: true,
      run: del(w, base, name, true, false),
    },
  });
}

/** Asks before deleting a tag a host cannot put back, and offers deleting it on the remote too, which asks a second time. */
function askDeleteTag(w: BranchWindow, base: Base, name: string): void {
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Delete the tag ${visible(name)}?`,
      text: "Only the tag here is deleted. If it was pushed, the remote keeps it. This cannot be undone.",
      action: "Delete",
      busy: "Deleting...",
      danger: true,
      run: del(w, base, name, false, false),
      other: { action: "Delete here and on the remote...", run: async () => deleteOnRemote(w, base, name) },
    },
  });
}

/**
 * The actions for a tag picked in the popup. With undo, the host can put a
 * deleted tag back, so deleting it here is not asked about.
 */
export function tagActions(w: BranchWindow, base: Base, tag: Tag, undo: boolean): BranchAction[] {
  return [
    { label: "New branch from here...", run: async () => newBranch(w, base, `refs/tags/${tag.name}`, tag.name) },
    {
      label: "Push tag",
      run: async () => {
        await w.transport.call("vcs.tagPush", { ...base, name: tag.name });
        w.say(`Pushed the tag ${visible(tag.name)}.`);
      },
    },
    ...(undo
      ? [
          { label: "Delete", danger: true, run: del(w, base, tag.name, false, true) },
          { label: "Delete here and on the remote...", danger: true, run: async () => deleteOnRemote(w, base, tag.name) },
        ]
      : [{ label: "Delete...", danger: true, run: async () => askDeleteTag(w, base, tag.name) }]),
  ];
}

/** The tags on each commit, by commit id. */
export function tagsByCommit(tags: Tag[]): Map<string, string[]> {
  const by = new Map<string, string[]>();
  for (const t of tags) by.set(t.commit, [...(by.get(t.commit) ?? []), t.name]);
  return by;
}
