// Two files of a checkout side by side, or a file beside the clipboard's
// text. Both are read only here; Open opens a file to change it.
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { useStore } from "../app/store.ts";
import { Compare } from "../editor/views.ts";
import { fileKey, type FileRef } from "../files/buffers.ts";
import type { Controller } from "../app/controller.ts";
import { clipboardOf, compareTwo, readWorking, type Side } from "./model.ts";

/** A file as the editor has it, with any unsaved text, or as on disk. */
function useSide(app: Controller, file: FileRef | undefined, treeTick: number) {
  const buffer = useStore(app.buffers.store).all[file ? fileKey(file) : ""];
  const unsaved: Side | undefined = buffer?.status === "ready" ? { kind: "text", text: buffer.text } : undefined;
  const disk = useLoad(async () => (file && !unsaved ? readWorking(app.transport, file) : undefined), [file?.path, !!unsaved, treeTick]);
  return { side: unsaved ?? disk.value, error: disk.error };
}

export function CompareFilesTab({ tab }: { tab: Extract<Tab, { kind: "compareFiles" }> }) {
  const app = useApp();
  const open = useOpen();
  const { treeTick } = useAppPick("treeTick");
  const left = useSide(app, app.fileRef(tab), treeTick);
  const other = tab.with ? app.fileRef({ path: tab.with, checkout: tab.checkout }) : undefined;
  const right = useSide(app, other, treeTick);
  const pasted = tab.with ? undefined : clipboardOf(tabId(tab));
  const rightSide: Side | undefined = tab.with ? right.side : pasted === undefined ? undefined : { kind: "text", text: pasted };
  const rightName = tab.with || "the clipboard";

  if (!tab.with && pasted === undefined) return <Placeholder>The clipboard's text is kept only while the window is open. Compare with the clipboard again.</Placeholder>;
  const error = left.error ?? right.error;
  if (error) return <Banner tone="error" title="Cannot compare">{error}</Banner>;
  if (!left.side || !rightSide) return <Loading text="Opening..." />;
  const c = compareTwo({ name: tab.path, side: left.side }, { name: rightName, side: rightSide });
  const openButton = (path: string) => (
    <Button small variant="link" label={`Open ${path}`} onClick={() => open({ kind: "file", path, checkout: tab.checkout })}>
      Open {path}
    </Button>
  );
  return (
    <div class="file-tab">
      <div class="crumbs">
        <span>
          Left: {tab.path}. Right: {rightName}.{c.kind === "texts" && c.notes.length > 0 ? ` ${c.notes.join(" ")}` : ""}
        </span>
        <span class="grow" />
        {openButton(tab.path)}
        {tab.with && openButton(tab.with)}
      </div>
      {c.kind === "note" ? <Placeholder>{c.note}</Placeholder> : <Compare path={tab.path} left={c.left} right={c.right} names={[tab.path, rightName]} />}
    </div>
  );
}
