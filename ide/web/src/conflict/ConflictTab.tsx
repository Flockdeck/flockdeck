// Resolve a merge conflict in the merge editor: yours, the result and theirs
// side by side, with the block's original above when git wrote it. The phone,
// too narrow for three panes, lists the blocks one under another, each with
// Keep; editing the result by hand is left to a computer.
import { Fragment } from "preact";
import { useMemo, useState } from "preact/hooks";
import { Announce, Banner, Button, Placeholder } from "../controls/index.ts";
import { plural, visible } from "../app/text.ts";
import { useAction } from "../app/action.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { closeTab, tabId, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useSelect } from "../app/store.ts";
import { MergeEditor } from "../editor/views.ts";
import { fileKey } from "../files/buffers.ts";
import { hasMarkers, hunks, keep, sideName, type Kept } from "./model.ts";
import { BlockColumns } from "./BlockColumns.tsx";
import { comboLabel, editorKey, onMac } from "../settings/model.ts";
import "./conflict.css";
import { baseOf } from "../files/ops.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { commitMerge } from "../changes/OperationCard.tsx";
import { underWay } from "../gitlog/ops.ts";
import type { Controller } from "../app/controller.ts";

/** A merge is under way in checkout. */
const mergingIn = (app: Controller, checkout: string) => {
  const s = app.statusOf(checkout);
  return !!s && underWay(s) === "merge";
};

const tookText: Record<Kept, string> = { ours: "Took yours", theirs: "Took theirs", both: "Kept both", base: "Kept the original" };

/** onResolved, when given, is told once the file is resolved: the phone goes back then. */
export function ConflictTab({ tab, onResolved }: { tab: Extract<Tab, { kind: "conflict" }>; onResolved?: () => void }) {
  const app = useApp();
  const { projectId, status, width } = useAppPick("projectId", "status", "conn", "layout", "width");
  const ref = app.fileRef(tab);
  const key = fileKey(ref);
  // This file's buffer alone: the store changes with every edit to any file.
  const buffer = useSelect(app.buffers.store, (s) => s.all[key]);
  const [at, setAt] = useState(0);
  // Counts the asks to put the caret on block at.
  const [go, setGo] = useState(0);
  // What a screen reader is told of a side taken. The banner, an alert, says
  // which conflict is current.
  const [said, setSaid] = useState("");
  const saving = useAction();
  const why = app.whyReadOnly;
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
  const error = saving.error ?? conflict.error;

  const done = (take: string) =>
    saving.run(async () => {
      // A failed save leaves its own message on the buffer.
      if (take === "" && !(await app.buffers.save(key))) {
        throw new Error(app.buffers.get(key)?.saveError ?? "The file changed on disk. Open it and choose which version to keep.");
      }
      await app.transport.call("vcs.resolve", { ...params, path: tab.path, take: take || undefined });
      app.buffers.forget(key);
      app.setLayout(closeTab(app.state.layout, tabId(tab)));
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
  // Read once a text, not once a render: a large file can hold many blocks.
  const found = useMemo(() => (text === undefined ? [] : hunks(text)), [text]);

  const failed = error && (
    <Banner tone="error" title="Not resolved">
      {error}
    </Banner>
  );
  // Reading and resolving conflicts are the Owner's.
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  if (!file) return failed || <Loading text="Opening..." />;
  if (file === "none") return <Placeholder>{visible(tab.path)} has no merge conflict.</Placeholder>;

  const n = Math.min(at, Math.max(0, found.length - 1));
  const hunk = found[n];
  const whole = !file.ours || !file.theirs || file.submodule || buffer?.status === "binary" || buffer?.status === "tooLarge";
  const busy = saving.busy ? "Saving..." : undefined;
  const unsure = hunk?.ambiguous ? "A line of ======= makes the sides unclear: edit the result by hand" : undefined;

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
    return buffer?.status === "error" ? <Banner tone="error" title="Cannot open file">{buffer.error}</Banner> : <Loading text="Opening..." />;
  }

  const takeIn = (block: number, side: Kept) => {
    const now = app.buffers.get(key)!.text;
    const h = hunks(now)[block];
    if (!h) return;
    const next = keep(now, h, side);
    app.buffers.replace(key, next);
    const left = hunks(next).length;
    setSaid(`${tookText[side]} for conflict ${block + 1}. ${left ? `${plural(left, "conflict")} left.` : "No conflicts are left: Apply resolves the file."}`);
  };
  const show = (block: number) => {
    setAt(block);
    setGo((g) => g + 1);
  };
  const names: [string, string] = [sideName(found[0], "ours"), sideName(found[0], "theirs")];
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

  if (width === "phone") {
    return (
      <div class="file-tab conflict-phone">
        <Banner tone="error" title="Merge conflict">
          <span>
            {visible(baseOf(tab.path))} changed on both sides. {found.length ? `${plural(found.length, "conflict")} left.` : "No markers are left."}
          </span>
          {wholeButtons}
        </Banner>
        {failed}
        {found.map((h, i) =>
          h.ambiguous ? (
            <Placeholder key={i}>Conflict {i + 1}: a line of ======= makes the sides unclear. Resolve it on the desktop.</Placeholder>
          ) : (
            <Fragment key={i}>
              <BlockColumns hunk={h} n={i} take={(side) => takeIn(i, side)} why={why} />
              {h.base === undefined && (
                <OwnerButton small label={`Keep both for conflict ${i + 1}`} onClick={() => takeIn(i, "both")}>
                  Keep both
                </OwnerButton>
              )}
            </Fragment>
          ),
        )}
        <Announce text={said} />
        <div class="conflict-bar">
          <span class="grow muted">To edit the result by hand, resolve it on the desktop.</span>
          {apply}
        </div>
      </div>
    );
  }

  return (
    <div class="file-tab merge-editor">
      <Banner tone="error" title="Merge conflict">
        <span>
          {visible(baseOf(tab.path))} changed on both sides.{hunk ? ` Conflict ${n + 1} of ${found.length}.` : " No markers are left."}
        </span>
        {found.length > 1 && (
          <>
            <Button small label="Previous conflict" shortcut={comboLabel(editorKey("previousConflict"), onMac())} onClick={() => show(n === 0 ? found.length - 1 : n - 1)}>
              Previous
            </Button>
            <Button small label="Next conflict" shortcut={comboLabel(editorKey("nextConflict"), onMac())} onClick={() => show(n === found.length - 1 ? 0 : n + 1)}>
              Next
            </Button>
          </>
        )}
        {/* The keyboard's way to the gutter's buttons; with the original shown, its columns have them. */}
        {hunk && hunk.base === undefined && (
          <>
            <OwnerButton small label={`Take yours for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "ours")}>
              Take yours
            </OwnerButton>
            <OwnerButton small label={`Keep both for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "both")}>
              Keep both
            </OwnerButton>
            <OwnerButton small label={`Take theirs for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "theirs")}>
              Take theirs
            </OwnerButton>
          </>
        )}
        {wholeButtons}
      </Banner>
      {failed}
      {hunk?.base !== undefined && <BlockColumns hunk={hunk} n={n} take={(side) => takeIn(n, side)} why={why ?? unsure} />}
      <MergeEditor
        key={key}
        path={tab.path}
        text={text}
        names={names}
        current={n}
        go={go}
        readOnly={app.readOnly}
        onChange={(t) => app.buffers.edit(key, t)}
        onTake={(block, side) => takeIn(block, side)}
        onCurrent={setAt}
      />
      <Announce text={said} />
      <div class="conflict-bar">
        <span class="grow muted">{hunk ? "The gutter beside each conflict takes yours (»), both (+) or theirs («)." : "No conflict markers are left."}</span>
        {apply}
      </div>
    </div>
  );
}
