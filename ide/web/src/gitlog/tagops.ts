// What can be done with a tag picked in the Branches popup.
import type { Tag } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";
import { newBranch, type BranchAction, type BranchWindow } from "./branchops.ts";

type Base = { projectId: string; checkout: string };

/** Asks before deleting a tag here, and offers deleting it on the remote too, which asks a second time. */
export function deleteTag(w: BranchWindow, base: Base, name: string): void {
  const del = (remote: boolean) => async () => {
    await w.transport.call("vcs.tagDelete", { ...base, name, ...(remote ? { remote } : {}) });
    w.say(remote ? `Deleted the tag ${visible(name)} here and on the remote.` : `Deleted the tag ${visible(name)}.`);
  };
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Delete the tag ${visible(name)}?`,
      text: "Only the tag here is deleted. If it was pushed, the remote keeps it.",
      action: "Delete",
      busy: "Deleting...",
      danger: true,
      run: del(false),
      other: {
        action: "Delete here and on the remote...",
        run: async () =>
          w.store.set({
            dialog: {
              kind: "confirm",
              title: `Delete ${visible(name)} on the remote too?`,
              text: "Anyone who fetched the tag keeps it, and anything that points at it, such as a release or a build, loses it. This cannot be undone from here.",
              action: "Delete on the remote",
              busy: "Deleting...",
              danger: true,
              run: del(true),
            },
          }),
      },
    },
  });
}

/** The actions for a tag picked in the popup. */
export function tagActions(w: BranchWindow, base: Base, tag: Tag): BranchAction[] {
  return [
    { label: "New branch from here...", run: async () => newBranch(w, base, `refs/tags/${tag.name}`, tag.name) },
    {
      label: "Push tag",
      run: async () => {
        await w.transport.call("vcs.tagPush", { ...base, name: tag.name });
        w.say(`Pushed the tag ${visible(tag.name)}.`);
      },
    },
    { label: "Delete...", danger: true, run: async () => deleteTag(w, base, tag.name) },
  ];
}

/** The tags on each commit, by commit id. */
export function tagsByCommit(tags: Tag[]): Map<string, string[]> {
  const by = new Map<string, string[]>();
  for (const t of tags) by.set(t.commit, [...(by.get(t.commit) ?? []), t.name]);
  return by;
}
