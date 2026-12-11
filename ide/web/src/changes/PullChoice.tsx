// Asked when a pull cannot fast-forward: merge the upstream in, or replay the
// branch's commits on top of it. The answer is remembered for the project
// unless the box is unticked.
import { useState } from "preact/hooks";
import type { PullMode } from "../../../proto/ts/proto.ts";
import { Button, Checkbox, Dialog } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { rememberPullMode } from "./pullmode.ts";

export function PullChoiceDialog({ text, close }: { text: string; close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const [remember, setRemember] = useState(true);
  const pull = (mode: PullMode) => {
    if (remember && projectId) rememberPullMode(app.storage, projectId, mode);
    close();
    void app.git("pull", { mode });
  };
  return (
    <Dialog
      title="Merge or rebase?"
      onCancel={close}
      actions={
        <>
          <Button variant="primary" onClick={() => pull("merge")}>
            Merge
          </Button>
          <Button onClick={() => pull("rebase")}>Rebase</Button>
          <Button onClick={() => (close(), void app.git("fetch"))}>Fetch only</Button>
          <Button onClick={close}>Cancel</Button>
        </>
      }
    >
      <p>{text}.</p>
      <p class="muted">Merge adds a commit that joins the two. Rebase replays this branch's commits on top of what was pulled, which rewrites them.</p>
      <Checkbox label="Remember for this project" checked={remember} onChange={setRemember} />
    </Dialog>
  );
}
