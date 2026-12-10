// The local history of a file, and of a folder's files, deleted ones too.
import { useEffect, useState } from "preact/hooks";
import "./history.css";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { Compare } from "../editor/Compare.tsx";
import { baseOf } from "../files/ops.ts";
import { plural } from "../app/text.ts";
import type { HistoryEntry, HistoryFile } from "../../../proto/ts/proto.ts";
import { authorLabel, entryLabel, readNow, readVersion, whenLabel } from "./model.ts";

/**
 * Loads what load gives while the tab is open and connected, and again when
 * files change on disk or again() is called.
 */
function useLoaded<T>(load: () => Promise<T>, deps: unknown[]): { value?: T; error?: string; again(): void } {
  const { treeTick, conn } = useAppState();
  const [tick, setTick] = useState(0);
  const [got, setGot] = useState<{ value?: T; error?: string }>({});
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    load().then(
      (value) => current && setGot({ value }),
      (e: Error) => current && setGot({ error: e.message }),
    );
    return () => {
      current = false;
    };
  }, [...deps, treeTick, tick, conn.status]);
  return { ...got, again: () => setTick((n) => n + 1) };
}

export function FileHistory({ tab }: { tab: Extract<Tab, { kind: "history" }> }) {
  const app = useApp();
  const ref = app.fileRef(tab);
  const list = useLoaded(() => app.transport.call("history.list", ref), [tab.path, tab.checkout]);
  const [chosen, setChosen] = useState<string>();
  const entries = list.value?.entries;
  const shown = entries?.find((e) => e.id === chosen) ?? entries?.[0];
  const texts = useLoaded(
    async () => (shown ? Promise.all([readVersion(app.transport, ref, shown.id), readNow(app.transport, ref)]) : undefined),
    [shown?.id, tab.path, tab.checkout],
  );

  if (list.error) return <Banner tone="error" title="Cannot show the history">{list.error}</Banner>;
  if (!entries) return <Loading text="Loading history..." />;
  if (!entries.length || !shown) {
    return <Placeholder>No versions of {baseOf(tab.path)} are kept yet. One is kept each time the file is opened, saved or changed.</Placeholder>;
  }
  const restore = (e: HistoryEntry) =>
    void app.attempt(async () => {
      await app.transport.call("history.restore", { ...ref, id: e.id });
      app.say(`${baseOf(tab.path)} is back to the version of ${whenLabel(e.at)}. What it held before is kept in its history.`);
      setChosen(undefined);
      list.again();
    });
  return (
    <div class="history">
      <ul class="history-list" aria-label={`Versions of ${baseOf(tab.path)}`}>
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
          <Button small disabledReason={app.whyReadOnly} onClick={() => restore(shown)}>
            Restore this version
          </Button>
        </div>
        {texts.error ? (
          <Banner tone="error" title="Cannot show this version">{texts.error}</Banner>
        ) : texts.value ? (
          <Compare path={tab.path} left={texts.value[0]} right={texts.value[1]} names={[`Version of ${whenLabel(shown.at)}`, "The file now"]} />
        ) : (
          <Loading text="Opening..." />
        )}
      </div>
    </div>
  );
}

export function FolderHistory({ tab }: { tab: Extract<Tab, { kind: "folderHistory" }> }) {
  const app = useApp();
  const list = useLoaded(() => app.transport.call("history.folder", app.fileRef(tab)), [tab.path, tab.checkout]);
  const where = tab.path || "the project";
  if (list.error) return <Banner tone="error" title="Cannot show the history">{list.error}</Banner>;
  if (!list.value) return <Loading text="Loading history..." />;
  if (!list.value.files.length) return <Placeholder>No versions of files in {where} are kept yet.</Placeholder>;
  const row = (f: HistoryFile) => (
    <li key={f.latest.path}>
      <button type="button" class="row list-row" onClick={() => app.open({ kind: "history", path: f.latest.path, checkout: tab.checkout })}>
        <span class="list-title">
          {f.latest.path}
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
