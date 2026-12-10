// Read a file and make a small edit. No code intelligence.
import { useEffect, useState } from "preact/hooks";
import { Loading } from "../../app/bits.tsx";
import { useApp, useAppState } from "../../app/ctx.ts";
import { useStore } from "../../app/store.ts";
import { Banner, Button, Placeholder } from "../../controls/index.ts";
import { CodeEditor } from "../../editor/CodeEditor.tsx";
import { Compare } from "../../editor/Compare.tsx";
import { fileKey, isDirty } from "../../files/buffers.ts";
import { Changed } from "../../files/FileTabs.tsx";
import { MaxFileSize } from "../../../../proto/ts/proto.ts";

export function File(p: { path: string; line?: number | undefined }) {
  const app = useApp();
  const { conn, projectId } = useAppState();
  const ref = app.fileRef({ path: p.path, checkout: "" });
  const key = fileKey(ref);
  const buffer = useStore(app.buffers.store).all[key];
  const [comparing, setComparing] = useState(false);
  const connected = conn.status === "connected";
  useEffect(() => {
    if (connected && projectId) void app.buffers.open(ref);
  }, [key, connected]);

  if (!buffer || buffer.status === "loading") return <Loading text="Opening..." />;
  if (buffer.status === "binary") return <Placeholder>This file is not text</Placeholder>;
  if (buffer.status === "tooLarge") return <Placeholder>Too large to edit. The limit is {MaxFileSize >> 20} MB.</Placeholder>;
  if (buffer.status === "error") return <Banner tone="error" title="Cannot open file">{buffer.error}</Banner>;

  const tab = { path: p.path, checkout: "" };
  const compare = comparing && buffer.disk !== undefined;
  return (
    <div class="phone-file">
      {buffer.disk && (
        <Changed
          tabKey={key}
          buffer={buffer}
          tab={tab}
          comparing={compare}
          onCompare={() => setComparing(true)}
          // Read again: it says the file no longer exists, rather than waiting for it.
          onClose={() => (app.buffers.forget(key), void app.buffers.open(ref))}
        />
      )}
      {buffer.saveError && <Banner tone="error" title="Not saved">{buffer.saveError}</Banner>}
      {compare ? (
        <Compare wrap path={p.path} left={buffer.disk!.text ?? ""} right={buffer.text} />
      ) : (
        <CodeEditor
          key={key}
          id={key}
          path={p.path}
          text={buffer.text}
          revision={buffer.revision}
          readOnly={app.readOnly}
          line={p.line}
          onChange={(text) => app.buffers.edit(key, text)}
          onCursor={() => {}}
        />
      )}
      {!app.watchOnly && (
        <div class="phone-file-foot">
          <Button
            variant="primary"
            busyLabel={buffer.saving ? "Saving..." : undefined}
            disabledReason={app.whyReadOnly ?? (buffer.disk ? "Choose what to keep first" : isDirty(buffer) ? undefined : "Nothing has changed")}
            onClick={() => void app.buffers.save(key)}
          >
            Save
          </Button>
          <span class="muted">You are warned if the file changed on disk.</span>
        </div>
      )}
    </div>
  );
}
