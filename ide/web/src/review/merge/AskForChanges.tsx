// Asking the session that made a branch for changes, from its merge card. The
// request is queued: the host types it once Claude waits at its prompt, which
// is at once if it already does, and never answers a question with it.
import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useAction } from "../../app/action.ts";
import { Button, ErrorText, TextArea } from "../../controls/index.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { askTarget, askText, whyNotAsk } from "../model.ts";

export function AskForChanges({ checkout }: { checkout: string }) {
  const app = useApp();
  const { projectId, sessions = [] } = useAppPick("projectId", "sessions");
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const action = useAction();
  const target = askTarget(sessions, projectId ?? "", checkout);
  const why = whyNotAsk(target);
  if (!open) {
    return (
      <OwnerButton disabledReason={why} onClick={() => setOpen(true)}>
        Ask for changes...
      </OwnerButton>
    );
  }
  const send = () =>
    action.run(async () => {
      await app.transport.call("sessions.queue", { id: target!.id, text: askText(target!.queued, text) });
      await app.loadSessions();
      app.say(target!.state === "working" ? `Queued for ${target!.name}, to send once it waits at its prompt.` : `Sent to ${target!.name}.`);
      setText("");
      setOpen(false);
    });
  return (
    <form class="ask-changes" onSubmit={(e) => (e.preventDefault(), void send())}>
      <TextArea label={`What should ${target?.name ?? "the session"} change?`} value={text} onInput={setText} rows={3} />
      <div class="actions">
        <Button submit variant="primary" disabledReason={why ?? (action.busy ? "Sending..." : !text.trim() ? "Say what to change" : undefined)}>
          {action.busy ? "Sending..." : "Send"}
        </Button>
        <Button onClick={() => setOpen(false)}>Cancel</Button>
      </div>
      {action.error && <ErrorText>{action.error}</ErrorText>}
    </form>
  );
}
