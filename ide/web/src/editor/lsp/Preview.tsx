// The preview of an edit to several files, such as a rename: each file and
// each place it changes, shown as Replace in files shows its matches.
import { Button, Dialog, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { plural } from "../../app/text.ts";
import type { EditPreview } from "./model.ts";
import "../../search/replace.css";
import "./preview.css";

// Places listed in all; more are counted.
const maxShown = 300;

export interface EditsDialog {
  kind: "edits";
  title: string;
  files: EditPreview[];
  /** The button that makes the edit. */
  action: string;
  run: () => Promise<void>;
}

/** What an edit changes, file by file, with a summary line for a screen reader's first read. */
export function previewSummary(files: EditPreview[]): string {
  const places = files.reduce((n, f) => n + f.matches.length, 0);
  return `${plural(places, "change")} in ${plural(files.length, "file")}.`;
}

export function EditsPreview({ d, close }: { d: EditsDialog; close: () => void }) {
  const action = useAction();
  let left = maxShown;
  const run = () =>
    action.run(async () => {
      await d.run();
      close();
    });
  return (
    <Dialog
      title={d.title}
      onCancel={close}
      actions={
        <>
          <Button variant="primary" busyLabel={action.busy ? "Applying..." : undefined} onClick={() => void run()}>
            {d.action}
          </Button>
          <Button initialFocus onClick={close}>
            Cancel
          </Button>
        </>
      }
    >
      <p>{previewSummary(d.files)} Files without unsaved edits are saved, and their local history keeps the version before.</p>
      {d.files.map((f) => {
        const shown = f.matches.slice(0, Math.max(0, left));
        left -= shown.length;
        return (
          <section class="replace-file" key={f.path}>
            <b>{f.path}</b>
            {f.unsaved && <span class="muted">Has unsaved edits: the change is made in the editor and left unsaved with them.</span>}
            {shown.map((m, i) => (
              <div class="replace-match edit-match" key={i}>
                <span class="replace-line muted">{m.line}</span>
                <code class="replace-text">
                  {m.before}
                  <del>{m.text}</del>
                  <ins>{m.with}</ins>
                  {m.after}
                </code>
              </div>
            ))}
            {shown.length < f.matches.length && <span class="muted">{plural(f.matches.length - shown.length, "more change")} not listed.</span>}
          </section>
        );
      })}
      {action.error && <ErrorText>{action.error}</ErrorText>}
    </Dialog>
  );
}
