// The form that writes the prompt to queue for a session (Queue.tsx). Its
// code loads the first time it opens, not with the session's tab.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Button, TextArea } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { queuePrompt } from "./actions.ts";
import { focusNearWhenGone } from "../controls/opener.ts";

/**
 * Writes the prompt to queue, in place of one queued before. It opens with
 * the focus in its field; Escape is Cancel, and either way out leaves the
 * focus on the nearest control, such as the queued prompt's Clear.
 */
export function QueueForm(p: { session: Session; onDone: () => void }) {
  const app = useApp();
  const [text, setText] = useState(() => (p.session.queued ?? "").replace(/\r/g, "\n"));
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector("textarea")?.focus(), []);
  const done = () => (focusNearWhenGone(form.current), p.onDone());
  return (
    <form
      ref={form}
      class="queue-form"
      onKeyDown={(e) => e.key === "Escape" && done()}
      onSubmit={(e) => {
        e.preventDefault();
        void queuePrompt(app, p.session, text).then((ok) => ok && done());
      }}
    >
      <TextArea label="Next prompt, sent when Claude waits" rows={2} value={text} onInput={setText} />
      <div class="actions">
        <OwnerButton submit variant="primary" disabledReason={text.trim() ? undefined : "Write the prompt to queue"}>
          Queue
        </OwnerButton>
        <Button onClick={done}>Cancel</Button>
      </div>
    </form>
  );
}
