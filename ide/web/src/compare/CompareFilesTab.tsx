// Two files of a checkout side by side, or a file beside the clipboard's
// text. The file on the left is the editor's: it can be changed there and
// saved, as in its own tab. The right side is read only.
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { useHeld } from "../files/held.ts";
import { Compare } from "../editor/views.ts";
import { fileKey, isDirty, type Buffer } from "../files/buffers.ts";
import { Changed } from "../files/Changed.tsx";
import { useBuffer } from "../files/FileTabs.tsx";
import { compareTwo, readWorking, type Side } from "./model.ts";
import { clipboardOf } from "./clipboards.ts";
import { onFilesChanged } from "./follow.ts";
import { visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ReadFailed } from "../app/ReadFailed.tsx";

/** What a held file shows as one side, or undefined while it is read. */
function sideOf(b: Buffer | undefined): Side | undefined {
  switch (b?.status) {
    case "ready":
      return { kind: "text", text: b.text };
    case "binary":
    case "tooLarge":
      return { kind: "binary" };
    case "error":
      return { kind: "missing" };
  }
  return undefined;
}

export function CompareFilesTab({ tab }: { tab: Extract<Tab, { kind: "compareFiles" }> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppPick("projectId");
  const { key, buffer } = useBuffer(tab);
  // The right side is the editor's text where another tab has it open, else the disk's.
  const other = tab.with ? app.fileRef({ path: tab.with, checkout: tab.checkout }) : undefined;
  const held = useHeld(other ? fileKey(other) : "");
  const disk = useLoad(async () => (other && held?.status !== "ready" ? readWorking(app.transport, other) : undefined), [tab.with, held?.status === "ready"], {
    follow: (again) => (tab.with ? [onFilesChanged(app.transport, projectId, tab.checkout, again, [tab.with])] : []),
  });
  const pasted = tab.with ? undefined : clipboardOf(tabId(tab));
  const right: Side | undefined = !tab.with ? (pasted === undefined ? undefined : { kind: "text", text: pasted }) : held?.status === "ready" ? { kind: "text", text: held.text } : disk.value;
  const rightName = tab.with || "the clipboard";

  if (!tab.with && pasted === undefined) return <Placeholder>The clipboard's text is kept only while the window is open. Compare with the clipboard again.</Placeholder>;
  if (disk.error) return <ReadFailed load={disk} title="Cannot compare" />;
  const left = sideOf(buffer);
  if (!left || !right) return <Loading text="Opening..." />;
  const c = compareTwo({ name: tab.path, side: left }, { name: rightName, side: right });
  const dirty = !!buffer && isDirty(buffer);
  const editable = buffer?.status === "ready" && !app.readOnly;
  return (
    <div class="file-tab">
      <div class="crumbs">
        <span>
          Left: {visible(tab.path)}
          {dirty ? ", with unsaved changes" : ""}. Right: {rightName}, read only.{c.kind === "texts" && c.notes.length > 0 ? ` ${c.notes.join(" ")}` : ""}
        </span>
        <span class="grow" />
        {dirty && (
          <OwnerButton small busyLabel={buffer.saving ? "Saving..." : undefined} onClick={() => void app.buffers.save(key)}>
            Save
          </OwnerButton>
        )}
        {tab.with && (
          <Button small variant="link" label={`Open ${tab.with}`} onClick={() => open({ kind: "file", path: tab.with, checkout: tab.checkout })}>
            Open {tab.with}
          </Button>
        )}
      </div>
      {/* The file changed on disk while it had unsaved text here: which to keep is asked, as in its own tab. */}
      {buffer?.disk && <Changed tabKey={key} buffer={buffer} tab={tab} />}
      {buffer?.saveError && <Banner tone="error" title="Not saved">{buffer.saveError}</Banner>}
      {c.kind === "note" ? (
        <Placeholder>{c.note}</Placeholder>
      ) : (
        <Compare path={tab.path} left={c.left} right={c.right} names={[tab.path, `${rightName}, read only`]} edit={editable ? (text) => app.buffers.edit(key, text) : undefined} />
      )}
    </div>
  );
}
