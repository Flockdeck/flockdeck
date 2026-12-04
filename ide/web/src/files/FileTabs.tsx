// The editor tab of a file (d-editor, s-error, x-file-errors) and its compare
// view (x-compare).
import { useEffect } from "preact/hooks";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { useStore } from "../app/store.ts";
import { CodeEditor } from "../editor/CodeEditor.tsx";
import { Compare } from "../editor/Compare.tsx";
import { fileKey, type Buffer } from "./buffers.ts";

type FileTabOf<K> = Extract<Tab, { kind: K }>;

function useBuffer(tab: { path: string; checkout: string }) {
  const app = useApp();
  const ref = app.fileRef(tab);
  const key = fileKey(ref);
  const buffer = useStore(app.buffers.store).all[key];
  const connected = useAppState().conn.status === "connected";
  useEffect(() => {
    if (connected) void app.buffers.open(ref);
  }, [key, connected]);
  return { key, buffer };
}

function Changed(p: { tabKey: string; buffer: Buffer; tab: { path: string; checkout: string }; comparing?: boolean }) {
  const app = useApp();
  const gone = p.buffer.disk!.text === undefined;
  const disabledReason = app.readOnly ? "Not available while read only" : undefined;
  return (
    <Banner tone="error" title={gone ? "Deleted on disk" : "Changed on disk"}>
      <span>{p.comparing ? "Left: on disk. Right: your unsaved text." : "The file changed while you had unsaved edits."}</span>
      {!gone && !p.comparing && (
        <Button small onClick={() => app.open({ kind: "compare", path: p.tab.path, checkout: p.tab.checkout })}>
          Compare
        </Button>
      )}
      <Button small disabledReason={disabledReason} onClick={() => void app.buffers.keepMine(p.tabKey)}>
        Keep mine
      </Button>
      <Button small onClick={() => app.buffers.takeTheirs(p.tabKey)}>
        {gone ? "Discard my text" : "Take theirs"}
      </Button>
    </Banner>
  );
}

function Crumbs(p: { path: string }) {
  const app = useApp();
  return <div class="crumbs">{[app.project?.name, ...p.path.split("/")].join(" / ")}</div>;
}

export function FileTab({ tab }: { tab: FileTabOf<"file"> }) {
  const app = useApp();
  const { key, buffer } = useBuffer(tab);
  const reload = () => {
    app.buffers.forget(key);
    void app.buffers.open(app.fileRef(tab));
  };
  let body;
  if (!buffer || buffer.status === "loading") body = <Loading text="Opening..." />;
  else if (buffer.status === "binary") body = <div class="centre">This file is not text</div>;
  else if (buffer.status === "tooLarge") {
    body = (
      <div class="centre">
        <b>Too large to edit</b>
        <span class="muted">The limit is 5 MB.</span>
      </div>
    );
  } else if (buffer.status === "error") {
    body = (
      <Banner tone="error" title="Cannot open file">
        <span>{buffer.error}</span>
        <Button small onClick={reload}>
          Retry
        </Button>
      </Banner>
    );
  } else {
    body = (
      <>
        {buffer.disk && <Changed tabKey={key} buffer={buffer} tab={tab} />}
        {buffer.saveError && (
          <Banner tone="error" title="Not saved">
            <span>{buffer.saveError}</span>
            <Button small onClick={() => void app.buffers.save(key)}>
              Retry
            </Button>
          </Banner>
        )}
        <CodeEditor
          key={key}
          id={key}
          path={tab.path}
          text={buffer.text}
          revision={buffer.revision}
          readOnly={app.readOnly}
          line={tab.line}
          onChange={(text) => app.buffers.edit(key, text)}
          onCursor={(line, col) => {
            if (app.activeTabId() === tabId(tab)) app.store.set({ cursor: { line, col } });
          }}
        />
      </>
    );
  }
  return (
    <div class="file-tab" data-editor={key}>
      <Crumbs path={tab.path} />
      {body}
    </div>
  );
}

export function CompareTab({ tab }: { tab: FileTabOf<"compare"> }) {
  const { key, buffer } = useBuffer(tab);
  if (!buffer || buffer.status !== "ready") return <Loading text="Opening..." />;
  if (!buffer.disk) return <Placeholder>There is nothing left to compare.</Placeholder>;
  return (
    <div class="file-tab">
      <Changed tabKey={key} buffer={buffer} tab={tab} comparing />
      <Compare path={tab.path} left={buffer.disk.text ?? ""} right={buffer.text} />
    </div>
  );
}
