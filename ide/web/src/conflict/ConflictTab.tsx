// Resolve a merge conflict in the merge editor: yours, the result and theirs
// side by side, with the block's original above when git wrote it. The phone,
// too narrow for three panes, lists the blocks one under another, each with
// Keep; editing the result by hand is left to a computer.
import { Banner, Placeholder } from "../controls/index.ts";
import { visible } from "../app/text.ts";
import { useAction } from "../app/action.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useSelect } from "../app/store.ts";
import { fileKey } from "../files/buffers.ts";
import { hasMarkers } from "./model.ts";
import { Resolver } from "./Resolver.tsx";
import "./conflict.css";
import { baseOf } from "../files/ops.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { commitMerge } from "../changes/OperationCard.tsx";
import { underWay } from "../gitlog/ops.ts";
import type { Controller } from "../app/controller.ts";
import { ReadFailed, Waiting } from "../app/ReadFailed.tsx";

/** A merge is under way in checkout. */
const mergingIn = (app: Controller, checkout: string) => {
  const s = app.statusOf(checkout);
  return !!s && underWay(s) === "merge";
};

/** onResolved, when given, is told once the file is resolved: the phone goes back then. */
export function ConflictTab({ tab, onResolved }: { tab: Extract<Tab, { kind: "conflict" }>; onResolved?: () => void }) {
  const app = useApp();
  const { projectId, status, width } = useAppPick("projectId", "status", "conn", "layout", "width");
  const ref = app.fileRef(tab);
  const key = fileKey(ref);
  // This file's buffer alone: the store changes with every edit to any file.
  const buffer = useSelect(app.buffers.store, (s) => s.all[key]);
  const saving = useAction();
  const params = { projectId: projectId!, checkout: tab.checkout };

  // Read again with git status: an aborted merge leaves nothing to resolve.
  const conflict = useLoad(
    async () => {
      const r = await app.transport.call("vcs.conflicts", params);
      // A submodule is a folder, with no text to open.
      if (!r.files.some((f) => f.path === tab.path && f.submodule)) void app.buffers.open(ref);
      return r.files.find((f) => f.path === tab.path) ?? "none";
    },
    [key, status],
    { skip: app.watchOnly },
  );
  const file = conflict.value;

  const done = (take: string) =>
    saving.run(async () => {
      // A failed save leaves its own message on the buffer.
      if (take === "" && !(await app.buffers.save(key))) {
        throw new Error(app.buffers.get(key)?.saveError ?? "The file changed on disk. Open it and choose which version to keep.");
      }
      await app.transport.call("vcs.resolve", { ...params, path: tab.path, take: take || undefined });
      app.buffers.forget(key);
      app.closeIfOpen(tabId(tab));
      app.showPane("changes");
      await app.refreshStatus();
      if (onResolved) return onResolved();
      // The next conflicting file opens in its place, so resolving is not a hunt through Changes.
      const next = app.statusOf(tab.checkout)?.changes.find((c) => c.conflict && c.path !== tab.path);
      if (next) {
        app.open({ kind: "conflict", path: next.path, checkout: tab.checkout });
        app.say(`Resolved ${visible(tab.path)}. Next: ${visible(next.path)}.`);
      } else if (mergingIn(app, tab.checkout)) {
        app.say(`Resolved ${visible(tab.path)}. No conflicts are left: commit the merge to finish it.`, { label: "Commit merge", run: () => void commitMerge(app, tab.checkout) });
      } else app.say(`Resolved ${visible(tab.path)}. No conflicts are left.`);
    });

  // Taking one side whole drops the other's changes, those git merged without a
  // conflict too, and any edits made here.
  const takeWhole = (side: "ours" | "theirs") =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: side === "ours" ? `Take your ${visible(baseOf(tab.path))} whole?` : `Take their ${visible(baseOf(tab.path))} whole?`,
        text: `The file becomes ${side === "ours" ? "yours" : "theirs"} as it was before, and the conflict is resolved. ${side === "ours" ? "Their" : "Your"} changes to it are dropped, including those git merged without a conflict, and so are edits made here.`,
        action: side === "ours" ? "Take yours" : "Take theirs",
        busy: "Resolving...",
        danger: true,
        run: async () => void (await done(side)),
      },
    });

  const remove = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${visible(tab.path)}?`,
        text: "Deletes the file, with changes from both sides, and resolves the conflict.",
        action: "Delete the file",
        busy: "Deleting...",
        danger: true,
        run: async () => void (await done("delete")),
      },
    });

  const text = buffer?.status === "ready" ? buffer.text : undefined;

  const failed = saving.error ? (
    <Banner tone="error" title="Not resolved">
      {saving.error}
    </Banner>
  ) : (
    <ReadFailed load={conflict} title="Cannot read the conflict" />
  );
  // Reading and resolving conflicts are the Owner's.
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  if (!file) return failed || <Waiting text="Opening..." load={conflict} />;
  if (file === "none") return <Placeholder>{visible(tab.path)} has no merge conflict.</Placeholder>;

  const whole = !file.ours || !file.theirs || file.submodule || buffer?.status === "binary" || buffer?.status === "tooLarge";
  const busy = saving.busy ? "Saving..." : undefined;

  if (whole) {
    return (
      <div class="file-tab">
        {failed}
        <div class="centre">
          <b>{visible(tab.path)}</b>
          <span>
            {file.submodule
              ? "Both sides moved this submodule, to different commits. Keep one side's commit."
              : !file.ours ? "You deleted this file and they changed it." : !file.theirs ? "They deleted this file and you changed it." : buffer?.status === "tooLarge" ? "Both sides changed a file too large to show." : "Both sides changed a file that is not text."}
          </span>
          <div class="actions">
            {file.ours && (
              <OwnerButton disabledReason={busy} onClick={() => void done("ours")}>
                Keep yours
              </OwnerButton>
            )}
            {file.theirs && (
              <OwnerButton disabledReason={busy} onClick={() => void done("theirs")}>
                Keep theirs
              </OwnerButton>
            )}
            {!file.submodule && (
              <OwnerButton variant="danger" disabledReason={busy} onClick={remove}>
                Delete the file
              </OwnerButton>
            )}
          </div>
        </div>
      </div>
    );
  }
  if (text === undefined) {
    return buffer?.status === "error" ? <Banner tone="error" title="Cannot open the file">{buffer.error}</Banner> : <Loading text="Opening..." />;
  }

  const wholeButtons = (
    <>
      <OwnerButton small disabledReason={busy} onClick={() => takeWhole("ours")}>
        Take yours whole...
      </OwnerButton>
      <OwnerButton small disabledReason={busy} onClick={() => takeWhole("theirs")}>
        Take theirs whole...
      </OwnerButton>
    </>
  );
  const apply = (
    <OwnerButton small variant="primary" disabledReason={busy ?? (hasMarkers(text) ? "Conflict markers remain" : undefined)} onClick={() => void done("")}>
      Apply
    </OwnerButton>
  );
  return (
    <Resolver
      bufferKey={key}
      path={tab.path}
      text={text}
      lead={`${visible(baseOf(tab.path))} changed on both sides.`}
      finish="Apply resolves the file."
      apply={apply}
      whole={wholeButtons}
      failed={failed}
      narrow={width === "phone"}
    />
  );
}
