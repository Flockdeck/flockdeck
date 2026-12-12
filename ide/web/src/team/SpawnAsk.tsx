// A helper that needs your yes. Refuse has the focus, so that
// typing meant for a terminal cannot start one.
import type { SpawnRequest } from "../../../proto/ts/proto.ts";
import { Button, Dialog } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useTeam } from "./state.ts";
import { plural, visible } from "../app/text.ts";

/** more: how many other helpers wait for an answer after this one. */
function Ask({ ask, more }: { ask: SpawnRequest; more: number }) {
  const app = useApp();
  const action = useAction();
  const sending = !!action.busy;
  const answer = (allow: boolean) => action.attempt(() => app.transport.call("team.approveSpawn", { id: ask.id, allow }));
  const why = sending ? "Sending..." : undefined;
  return (
    <Dialog
      title={`"${ask.parent}" wants to start a helper`}
      onCancel={() => void answer(false)}
      actions={
        <>
          <Button variant="primary" disabledReason={why} onClick={() => void answer(true)}>
            Start helper
          </Button>
          <Button initialFocus disabled={sending} onClick={() => void answer(false)}>
            Refuse
          </Button>
        </>
      }
    >
      <p class="muted">A helper is another Claude session. It works on this task, and its answer goes back to "{ask.parent}".</p>
      <dl class="facts">
        <dt>Task</dt>
        <dd class="spawn-task">{ask.task}</dd>
        <dt>Worktree</dt>
        <dd>{ask.worktree ? `new, ${visible(ask.worktree)}${ask.repos?.length ? ` of ${ask.repos.map(visible).join(", ")}` : ""}` : "shares this folder"}</dd>
        <dt>Model</dt>
        <dd>{ask.model || "Claude's own default"}</dd>
        <dt>Role</dt>
        <dd>{ask.role}</dd>
        <dt>Permission mode</dt>
        <dd>{ask.mode || "your setting"}</dd>
      </dl>
      {more > 0 && <p class="muted">{plural(more, "more helper")} {more === 1 ? "waits" : "wait"} for an answer after this one.</p>}
      {/* The phone has no project settings. */}
      {app.state.width !== "phone" && <p class="muted">To start helpers without being asked, turn off Ask before a session starts a helper in Settings, This project.</p>}
    </Dialog>
  );
}

export function SpawnAsk() {
  const app = useApp();
  const { dialog } = useAppPick("dialog", "conn");
  const pending = useTeam()?.pending ?? [];
  const ask = pending[0];
  // One dialog at a time.
  if (!ask || dialog || app.readOnly) return null;
  return <Ask key={ask.id} ask={ask} more={pending.length - 1} />;
}
