// The notice over a file that changed or was deleted on disk while it had
// unsaved edits, with what can be done about it. The phone shows it too.
import { Banner, Button } from "../controls/index.ts";
import { copy } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { sentence, visible } from "../app/text.ts";
import { isDirty, type Buffer } from "./buffers.ts";

/** onCompare and onClose replace how the compare view is opened and a deleted file's view closed. */
export function Changed(p: { tabKey: string; buffer: Buffer; tab: { path: string; checkout: string }; comparing?: boolean; onCompare?: () => void; onClose?: () => void }) {
  const app = useApp();
  useAppPick("conn");
  const close = p.onClose ?? (() => app.pathMoved(p.tab.checkout, p.tab.path));
  const why = p.buffer.disk!.why;
  const gone = p.buffer.disk!.text === undefined && !why;
  const movedTo = p.buffer.disk!.movedTo;
  const disabledReason = app.whyReadOnly;
  // The unsaved text was never on disk, so local history does not have it,
  // and an editor's undo is not there on the phone or once the tab closes.
  // Yours and the disk's changes since it was opened, both kept; where they
  // touch the same lines, resolved as a git merge's conflicts are.
  const merge = async () => {
    const mine = p.buffer.text;
    const conflicts = await app.buffers.merge(p.tabKey);
    if (conflicts === "marked") return app.say("One of the versions already has conflict markers, so they cannot be merged here. Compare them instead");
    if (conflicts === undefined) return app.say("The two versions are too different to merge here. Compare them instead");
    if (conflicts === 0) app.say("Merged your unsaved text with the disk version. Check it, then save", { label: "Undo", run: () => app.buffers.replace(p.tabKey, mine) });
  };
  const useDisk = () => {
    const mine = p.buffer.text;
    app.buffers.takeTheirs(p.tabKey);
    app.say("Your unsaved text was replaced by the disk version", { label: "Undo", run: () => app.buffers.replace(p.tabKey, mine) });
  };
  // Nothing of the user's would be lost by closing it.
  if (gone && !isDirty(p.buffer)) {
    return (
      <Banner
        tone="error"
        title="Deleted on disk"
        actions={
          <>
            <Button small disabledReason={disabledReason} onClick={() => void app.buffers.keepMine(p.tabKey)}>
              Restore it
            </Button>
            <Button small onClick={close}>
              Close
            </Button>
          </>
        }
      >
        <span>The file was deleted. Your editor still has its last text.</span>
      </Banner>
    );
  }
  return (
    <Banner
      tone="error"
      title={movedTo !== undefined ? "Moved on disk" : gone ? "Deleted on disk" : "Changed on disk"}
      actions={
        <>
          {!gone && !why && !p.comparing && (
            <Button small onClick={p.onCompare ?? (() => app.open({ kind: "compare", path: p.tab.path, checkout: p.tab.checkout }))}>
              Compare
            </Button>
          )}
          {movedTo !== undefined && (
            <Button small onClick={() => void app.followMove(p.tabKey)}>
              Follow it there
            </Button>
          )}
          {!gone && !why && (
            <Button small disabledReason={disabledReason} onClick={() => void merge()}>
              Merge
            </Button>
          )}
          {why && (
            <Button small onClick={() => void copy(p.buffer.text).then((ok) => app.say(ok ? "Your text was copied" : "Your text could not be copied. Select it in the editor and copy it before you discard it"))}>
              Copy my text
            </Button>
          )}
          <Button
            small
            disabledReason={disabledReason ?? (why && !p.buffer.disk!.version ? "The file cannot be saved over from here" : undefined)}
            onClick={() => void app.buffers.keepMine(p.tabKey)}
          >
            Keep yours
          </Button>
          <Button
            small
            // A deleted file's text goes with its tab, or the tab would wait for a file that is not there.
            onClick={() => (gone ? close() : useDisk())}
          >
            {gone ? "Discard my text" : "Use disk version"}
          </Button>
        </>
      }
    >
      <span>
        {p.comparing
          ? "Left: on disk. Right: your unsaved text."
          : movedTo !== undefined
            ? `The file was moved to ${visible(movedTo)} while you had unsaved edits.`
            : gone
              ? "The file was deleted while you had unsaved edits."
              : "The file changed while you had unsaved edits."}
        {why ? ` ${sentence(why)} Copy your text if you want to keep it.` : ""}
      </span>
    </Banner>
  );
}
