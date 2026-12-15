// The local history of a file, and of a folder's files, deleted ones too.
import { useState } from "preact/hooks";
import "./history.css";
import { Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { onFilesChanged } from "../compare/follow.ts";
import { useLoad } from "../app/load.ts";
import type { Tab } from "../app/layout.ts";
import { Compare } from "../editor/views.ts";
import { baseOf } from "../files/ops.ts";
import { plural, visible } from "../app/text.ts";
import type { HistoryEntry, HistoryFile } from "../../../proto/ts/proto.ts";
import { authorLabel, entryLabel, readIfThere, readNow, readVersion, whenLabel } from "./model.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ReadFailed } from "../app/ReadFailed.tsx";

export function FileHistory({ tab }: { tab: Extract<Tab, { kind: "history" }> }) {
  const app = useApp();
  useAppPick("projectId");
  const ref = app.fileRef(tab);
  // A change on disk to the file adds a version and changes the text now.
  const follow = (again: () => void) => [onFilesChanged(app.transport, ref.projectId, ref.checkout, again, [ref.path])];
  const list = useLoad(() => app.transport.call("history.list", ref), [ref.projectId, tab.path, tab.checkout], { follow });
  const [chosen, setChosen] = useState<string>();
  const entries = list.value?.entries;
  const shown = entries?.find((e) => e.id === chosen) ?? entries?.[0];
  const texts = useLoad(
    async () => (shown ? Promise.all([readVersion(app.transport, ref, shown.id), readNow(app.transport, ref)]) : undefined),
    [shown?.id, ref.projectId, tab.path, tab.checkout],
    { follow },
  );

  if (list.error) return <ReadFailed load={list} title="Cannot show the history" />;
  if (!entries) return <Loading text="Loading history..." load={list} />;
  if (!entries.length || !shown) {
    return <Placeholder>No versions of {visible(baseOf(tab.path))} are kept yet. One is kept each time the file is opened, saved or changed.</Placeholder>;
  }
  const name = visible(baseOf(tab.path));
  const restore = (e: HistoryEntry) =>
    void app.attempt(async () => {
      const existed = (await readIfThere(app.transport, ref)) !== undefined;
      await app.transport.call("history.restore", { ...ref, id: e.id });
      // Newest first: the version the restore wrote, then what the file held before it.
      const [now, before] = existed ? (await app.transport.call("history.list", ref)).entries : [];
      const undo = now?.restored && before
        ? {
            label: "Undo",
            // Only while the file still holds the restored text: a write since is kept.
            run: () =>
              void app.attempt(async () => {
                await app.transport.call("history.restore", { ...ref, id: before.id, while: now.id });
                app.say(`${name} is back as it was before the restore.`);
                list.again();
              }),
          }
        : undefined;
      app.say(`${name} is back to the version of ${whenLabel(e.at)}. What it held before is kept in its history.`, undo);
      setChosen(undefined);
      list.again();
    });
  return (
    <div class="history">
      <ul class="history-list" aria-label={`Versions of ${visible(baseOf(tab.path))}`}>
        {entries.map((e) => (
          <li key={e.id}>
            <button type="button" class={"row list-row" + (e === shown ? " is-selected" : "")} aria-pressed={e === shown} onClick={() => setChosen(e.id)}>
              <span class="list-title">{whenLabel(e.at)}</span>
              <span class="list-line">
                {authorLabel(e.by)}
                {e.restored ? " (restored)" : ""}
              </span>
            </button>
          </li>
        ))}
      </ul>
      <div class="history-compare">
        <div class="history-bar">
          <span class="muted">Left: {entryLabel(shown)}. Right: the file now.</span>
          <OwnerButton small onClick={() => restore(shown)}>
            Restore this version
          </OwnerButton>
        </div>
        {texts.error ? (
          <ReadFailed load={texts} title="Cannot show this version" />
        ) : texts.value ? (
          <Compare path={tab.path} left={texts.value[0]} right={texts.value[1]} names={[`Version of ${whenLabel(shown.at)}`, "The file now"]} />
        ) : (
          <Loading text="Opening..." load={texts} />
        )}
      </div>
    </div>
  );
}

export function FolderHistory({ tab }: { tab: Extract<Tab, { kind: "folderHistory" }> }) {
  const app = useApp();
  useAppPick("projectId");
  const ref = app.fileRef(tab);
  const list = useLoad(() => app.transport.call("history.folder", ref), [ref.projectId, tab.path, tab.checkout], {
    follow: (again) => [onFilesChanged(app.transport, ref.projectId, ref.checkout, again, [ref.path])],
  });
  const where = tab.path || "the project";
  if (list.error) return <ReadFailed load={list} title="Cannot show the history" />;
  if (!list.value) return <Loading text="Loading history..." load={list} />;
  if (!list.value.files.length) return <Placeholder>No versions of files in {where} are kept yet. One is kept each time a file is opened, saved or changed.</Placeholder>;
  const row = (f: HistoryFile) => (
    <li key={f.latest.path}>
      <button type="button" class="row list-row" onClick={() => app.open({ kind: "history", path: f.latest.path, checkout: tab.checkout })}>
        <span class="list-title">
          {visible(f.latest.path)}
          {f.exists ? "" : " (deleted)"}
        </span>
        <span class="list-line">
          {entryLabel(f.latest)}, {plural(f.count, "version")}
        </span>
      </button>
    </li>
  );
  return (
    <div class="history history-folder">
      <ul class="history-list" aria-label={`Files in ${where} with versions kept`}>
        {list.value.files.map(row)}
      </ul>
    </div>
  );
}
