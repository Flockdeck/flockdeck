// Resolve a merge conflict: each side of one block, and the file
// itself, editable, below.
import { useState } from "preact/hooks";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { closeTab, tabId, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useStore } from "../app/store.ts";
import { CodeEditor } from "../editor/views.ts";
import { conflictEditor, fileKey } from "../files/buffers.ts";
import { hasMarkers, hunks, keep, type Kept } from "./model.ts";
import "./conflict.css";
import { baseOf } from "../files/ops.ts";

export function ConflictTab({ tab }: { tab: Extract<Tab, { kind: "conflict" }> }) {
  const app = useApp();
  const { projectId, status } = useAppPick("projectId", "status", "conn", "layout");
  const ref = app.fileRef(tab);
  const key = fileKey(ref);
  const buffer = useStore(app.buffers.store).all[key];
  const [at, setAt] = useState(0);
  const saving = useAction();
  const why = app.whyReadOnly;
  const params = { projectId: projectId!, checkout: tab.checkout };

  // Read again with git status: an aborted merge leaves nothing to resolve.
  const conflict = useLoad(
    async () => {
      void app.buffers.open(ref);
      const r = await app.transport.call("vcs.conflicts", params);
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
      app.store.set({ tool: "changes" });
      await app.refreshStatus();
    });

  // Taking one side whole drops the other's changes, those git merged without a
  // conflict too, and any edits made here.
  const takeWhole = (side: "ours" | "theirs") =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: side === "ours" ? `Take your ${baseOf(tab.path)} whole?` : `Take their ${baseOf(tab.path)} whole?`,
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
        title: `Delete ${tab.path}?`,
        text: "Deletes the file, with changes from both sides, and resolves the conflict.",
        action: "Delete the file",
        busy: "Deleting...",
        danger: true,
        run: async () => void (await done("delete")),
      },
    });

  const failed = error && (
    <Banner tone="error" title="Not resolved">
      {error}
    </Banner>
  );
  // Reading and resolving conflicts are the Owner's.
  if (app.watchOnly) return <Placeholder>This device can only watch.</Placeholder>;
  if (!file) return failed || <Loading text="Opening..." />;
  if (file === "none") return <Placeholder>{tab.path} has no merge conflict.</Placeholder>;

  const text = buffer?.status === "ready" ? buffer.text : undefined;
  const found = text === undefined ? [] : hunks(text);
  const n = Math.min(at, Math.max(0, found.length - 1));
  const hunk = found[n];
  const whole = !file.ours || !file.theirs || buffer?.status === "binary" || buffer?.status === "tooLarge";
  const busy = saving.busy ? "Saving..." : undefined;
  const unsure = hunk?.ambiguous ? "A line of ======= makes the sides unclear: edit the result by hand" : undefined;

  if (whole) {
    return (
      <div class="file-tab">
        {failed}
        <div class="centre">
          <b>{tab.path}</b>
          <span>
            {!file.ours ? "You deleted this file and they changed it." : !file.theirs ? "They deleted this file and you changed it." : buffer?.status === "tooLarge" ? "Both sides changed a file too large to show." : "Both sides changed a file that is not text."}
          </span>
          <div class="actions">
            {file.ours && (
              <Button disabledReason={why ?? busy} onClick={() => void done("ours")}>
                Keep yours
              </Button>
            )}
            {file.theirs && (
              <Button disabledReason={why ?? busy} onClick={() => void done("theirs")}>
                Keep theirs
              </Button>
            )}
            <Button variant="danger" disabledReason={why ?? busy} onClick={remove}>
              Delete the file
            </Button>
          </div>
        </div>
      </div>
    );
  }
  if (text === undefined) {
    return buffer?.status === "error" ? <Banner tone="error" title="Cannot open file">{buffer.error}</Banner> : <Loading text="Opening..." />;
  }

  const take = (side: Kept) => app.buffers.replace(key, keep(app.buffers.get(key)!.text, hunk!, side));
  // Yours, what both started from when git says, and theirs.
  const columns: { side: Kept; title: string; text: string }[] = hunk
    ? [
        { side: "ours", title: `${hunk.oursName || "ours"} (yours)`, text: hunk.ours },
        ...(hunk.base !== undefined ? [{ side: "base" as const, title: "Before both changes", text: hunk.base }] : []),
        { side: "theirs", title: `${hunk.theirsName || "theirs"} (theirs)`, text: hunk.theirs },
      ]
    : [];
  const keepLabel: Record<Kept, string> = { ours: "Keep yours", base: "Keep the original", theirs: "Keep theirs", both: "Keep both" };
  return (
    <div class="file-tab">
      <Banner tone="error" title="Merge conflict">
        <span>
          {baseOf(tab.path)} changed on both sides.{hunk ? ` ${n + 1} of ${found.length}.` : " No markers are left."}
        </span>
        {found.length > 1 && (
          <>
            <Button small disabledReason={n === 0 ? "This is the first" : undefined} onClick={() => setAt(n - 1)}>
              Previous
            </Button>
            <Button small disabledReason={n === found.length - 1 ? "This is the last" : undefined} onClick={() => setAt(n + 1)}>
              Next
            </Button>
          </>
        )}
        <Button small disabledReason={why ?? busy} onClick={() => takeWhole("ours")}>
          Take yours whole...
        </Button>
        <Button small disabledReason={why ?? busy} onClick={() => takeWhole("theirs")}>
          Take theirs whole...
        </Button>
      </Banner>
      {failed}
      {hunk && (
        <div class={"conflict-sides" + (columns.length === 3 ? " is-three" : "")} role="group" aria-label={`Block ${n + 1}, line ${hunk.line}`}>
          {columns.map((c) => (
            <div class="conflict-side" key={c.side}>
              <div class="conflict-bar">
                <span>{c.title}</span>
                <Button small label={`${keepLabel[c.side]} for block ${n + 1}`} disabledReason={why ?? unsure} onClick={() => take(c.side)}>
                  Keep
                </Button>
              </div>
              {hunk.ambiguous ? (
                <pre>Not shown: see the result below.</pre>
              ) : (
                <pre class={"conflict-lines" + (c.side === "base" ? " is-base" : "")}>
                  {c.text
                    .replace(/\r?\n$/, "")
                    .split("\n")
                    .map((l, i) => (
                      <div key={i}>{l}</div>
                    ))}
                </pre>
              )}
            </div>
          ))}
        </div>
      )}
      <div class="conflict-bar">
        <span>Result, editable</span>
        <Button small disabledReason={why ?? (!hunk ? "No block is left" : unsure)} onClick={() => take("both")}>
          Keep both
        </Button>
        <Button
          small
          variant="primary"
          disabledReason={why ?? busy ?? (hasMarkers(text) ? "Conflict markers remain" : undefined)}
          onClick={() => void done("")}
        >
          Mark resolved
        </Button>
      </div>
      <CodeEditor
        key={key}
        id={key + conflictEditor}
        path={tab.path}
        text={text}
        revision={buffer!.revision}
        readOnly={app.readOnly}
        line={hunk?.line}
        onChange={(t) => app.buffers.edit(key, t)}
        onCursor={() => {}}
      />
    </div>
  );
}
