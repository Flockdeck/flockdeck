// The prompt queued for a session: the host types it once Claude waits at its
// prompt, so the next instruction can be written while Claude works. The
// form that writes it is QueueForm.tsx, loaded when it opens.
import type { Session } from "../../../proto/ts/proto.ts";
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
