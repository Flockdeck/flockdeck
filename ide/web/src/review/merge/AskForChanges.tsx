// Asking the session that made a branch for changes, from its merge card. The
// request is queued: the host types it once Claude waits at its prompt, which
// is at once if it already does, and never answers a question with it.
import { draftKey, useDraft } from "../../app/draft.ts";
import { useState } from "preact/hooks";
import { isMac, useApp } from "../../app/ctx.ts";
import { useSelect } from "../../app/store.ts";
import { useAction } from "../../app/action.ts";
import { Button, ErrorText, TextArea } from "../../controls/index.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { askTarget, resolvePrompt, whyNotAsk } from "../model.ts";
import { queueAfter } from "../../sessions/actions.ts";
import { isMergeKey } from "./keys.ts";

/** The session to ask about checkout's branch, as much of it as asking shows, so another session's change does not draw it again. */
function useAskTarget(checkout: string) {
  const app = useApp();
  return useSelect(app.store, (st) => {
    const s = askTarget(st.sessions ?? [], st.projectId ?? "", checkout);
    return s && { id: s.id, name: s.name, queued: s.queued, state: s.state, ended: s.state === "exited" };
  });
}

/**
 * Asks the session that made a branch which would conflict to rebase it onto
 * what it merges into and resolve the conflicts in its own worktree, so the
 * project folder is never left mid-merge.
 */
export function AskToResolve({ checkout, into, files }: { checkout: string; into: string; files: readonly string[] }) {
  const app = useApp();
  const target = useAskTarget(checkout);
  const action = useAction();
  return (
    <>
      <OwnerButton
        disabledReason={whyNotAsk(target) ?? (action.busy ? "Sending..." : undefined)}
        onClick={() => void action.run(async () => app.say(await queueAfter(app, target!, resolvePrompt(into, files))))}
      >
        {target ? `Ask ${target.name} to resolve them` : "Ask the session to resolve them"}
      </OwnerButton>
      {action.error && <ErrorText as="span">{action.error}</ErrorText>}
    </>
  );
}

export function AskForChanges({ checkout }: { checkout: string }) {
  const app = useApp();
  const target = useAskTarget(checkout);
  const [text, setText] = useDraft(app.storage, draftKey(app.machine, `ask.${checkout}`));
  // Half written before the window started again, it is open with its text.
  const [open, setOpen] = useState(() => text !== "");
  const action = useAction();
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
      app.say(await queueAfter(app, target!, text));
      setText("");
      setOpen(false);
    });
  return (
    <form
      class="ask-changes"
      onSubmit={(e) => (e.preventDefault(), void send())}
      onKeyDown={(e) => {
        // Sends here, rather than opening the merge, which the same key does elsewhere on the page.
        if (!isMergeKey(e, isMac())) return;
        e.preventDefault();
        e.stopPropagation();
        if (!why && !action.busy && text.trim()) void send();
      }}
    >
      <TextArea label={`What should ${target?.name ?? "the session"} change?`} hint={`${isMac() ? "Cmd" : "Ctrl"}+Enter sends it.`} value={text} onInput={setText} rows={3} />
      <div class="actions">
        <OwnerButton submit variant="primary" disabledReason={why ?? (action.busy ? "Sending..." : !text.trim() ? "Say what to change" : undefined)}>
          {action.busy ? "Sending..." : "Send"}
        </OwnerButton>
        <Button onClick={() => setOpen(false)}>Cancel</Button>
      </div>
      {action.error && <ErrorText>{action.error}</ErrorText>}
    </form>
  );
}
