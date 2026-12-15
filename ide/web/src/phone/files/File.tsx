// Read a file and make a small edit, and look back through its local history
// and git history. No code intelligence.
import { DiskMerge } from "../../files/DiskMerge.tsx";
import { useEffect, useRef, useState } from "preact/hooks";
import { Loading } from "../../app/bits.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useHeld } from "../../files/held.ts";
import { Banner, Button, Placeholder } from "../../controls/index.ts";
import { CodeEditor, Compare } from "../../editor/views.ts";
import { fileKey, isDirty } from "../../files/buffers.ts";
import { Changed } from "../../files/Changed.tsx";
import { MaxFileSize } from "../../../../proto/ts/proto.ts";
import { Histories, type HistoryView } from "./Histories.tsx";
import { OwnerButton } from "../../app/owner.tsx";

// The views the file's head opens, in the order of its buttons.
const looks: HistoryView["kind"][] = ["history", "gitLog", "compareRef"];

export function File(p: { path: string; checkout?: string | undefined; line?: number | undefined; onOpenFile: (path: string) => void }) {
  const app = useApp();
  const { conn, projectId } = useAppPick("conn", "projectId");
  // The project folder's, unless opened from a session's terminal in its worktree.
  const checkout = p.checkout ?? "";
  const ref = app.fileRef({ path: p.path, checkout });
  const key = fileKey(ref);
  const buffer = useHeld(key);
  const [comparing, setComparing] = useState(false);
  const [looking, setLooking] = useState<HistoryView>();
  const connected = conn.status === "connected";
  // Back from a history gives the focus to the button that opened it, drawn again.
  const head = useRef<HTMLDivElement>(null);
  const opened = useRef<HistoryView["kind"]>(undefined);
  useEffect(() => {
    if (looking || !opened.current) return;
    head.current?.querySelectorAll("button")[looks.indexOf(opened.current)]?.focus();
    opened.current = undefined;
  }, [looking]);
  const look = (view: HistoryView) => {
    opened.current = view.kind;
    // In a folder of repositories, a git view is of the one that holds the file.
    setLooking(app.gitTab(view) as HistoryView);
  };
  useEffect(() => {
    if (connected && projectId) void app.buffers.open(ref);
  }, [key, connected]);

  if (looking) {
    return (
      <Histories
        first={looking}
        onClose={() => setLooking(undefined)}
        onOpenFile={(path) => (path === p.path ? setLooking(undefined) : p.onOpenFile(path))}
      />
    );
  }
  const heads = (
    <div class="phone-file-head" ref={head}>
      <Button small onClick={() => look({ kind: "history", path: p.path, checkout })}>
        Local history
      </Button>
      <Button small onClick={() => look({ kind: "gitLog", path: p.path, checkout })}>
        Git history
      </Button>
      <Button small onClick={() => look({ kind: "compareRef", path: p.path, checkout })}>
        Compare with branch...
      </Button>
    </div>
  );
  if (!buffer || buffer.status === "loading") return <Loading text="Opening..." />;
  if (buffer.status === "binary") return <div class="phone-file">{heads}<Placeholder>This file is not text</Placeholder></div>;
  if (buffer.status === "tooLarge") return <Placeholder>Too large to edit. The limit is {MaxFileSize >> 20} MB.</Placeholder>;
  if (buffer.status === "error") return <Banner tone="error" title="Cannot open the file">{buffer.error}</Banner>;

  if (buffer.merging) return <DiskMerge bufferKey={key} path={p.path} text={buffer.text} />;
  const tab = { path: p.path, checkout };
  const compare = comparing && buffer.disk !== undefined;
  return (
    <div class="phone-file">
      {heads}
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
          <OwnerButton
            variant="primary"
            busyLabel={buffer.saving ? "Saving..." : undefined}
            disabledReason={buffer.disk ? "Choose what to keep first" : isDirty(buffer) ? undefined : "Nothing has changed"}
            onClick={() => void app.save(key)}
          >
            Save
          </OwnerButton>
          <span class="muted">You are warned if the file changed on disk.</span>
        </div>
      )}
    </div>
  );
}
