// The prompt queued for a session: the host types it once Claude waits at its
// prompt, so the next instruction can be written while Claude works.
import { useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Button, TextArea } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { visible } from "../app/text.ts";
import { queuePrompt } from "./actions.ts";

/** What is queued, with Clear. Nothing while nothing is. */
export function QueuedLine(p: { session: Session }) {
  const app = useApp();
  if (!p.session.queued) return null;
  return (
    <div class="queued" role="status">
      <span class="muted">Sent when Claude waits:</span>
      <span class="queued-text">{visible(p.session.queued.replace(/\r/g, "\n"))}</span>
      <OwnerButton small variant="link" onClick={() => queuePrompt(app, p.session, "")}>
        Clear
      </OwnerButton>
    </div>
  );
}

/** Writes the prompt to queue, in place of one queued before. */
export function QueueForm(p: { session: Session; onDone: () => void }) {
  const app = useApp();
  const [text, setText] = useState(() => (p.session.queued ?? "").replace(/\r/g, "\n"));
  return (
    <form
      class="queue-form"
      onSubmit={(e) => {
        e.preventDefault();
        void queuePrompt(app, p.session, text).then((ok) => ok && p.onDone());
      }}
    >
      <TextArea label="Next prompt, sent when Claude waits" rows={2} value={text} onInput={setText} />
      <div class="actions">
        <OwnerButton submit variant="primary" disabledReason={text.trim() ? undefined : "Write the prompt to queue"}>
          Queue
        </OwnerButton>
        <Button onClick={p.onDone}>Cancel</Button>
      </div>
    </form>
  );
}
