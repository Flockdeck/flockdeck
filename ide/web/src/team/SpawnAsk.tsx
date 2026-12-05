// A helper that needs your yes (x-spawn-ask). Refuse has the focus, so that
// typing meant for a terminal cannot start one.
import { useState } from "preact/hooks";
import type { SpawnRequest } from "../../../proto/ts/proto.ts";
import { Button, Dialog } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { useTeam } from "./state.ts";

function Ask({ ask }: { ask: SpawnRequest }) {
  const app = useApp();
  const [sending, setSending] = useState(false);
  const answer = async (allow: boolean) => {
    setSending(true);
    await app.attempt(() => app.transport.call("team.approveSpawn", { id: ask.id, allow }));
    setSending(false);
  };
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
          <button type="button" class="btn" data-initial-focus disabled={sending} onClick={() => void answer(false)}>
            Refuse
          </button>
        </>
      }
    >
      <dl class="facts">
        <dt>Task</dt>
        <dd class="spawn-task">{ask.task}</dd>
        <dt>Worktree</dt>
        <dd>{ask.worktree ? `new, ${ask.worktree}` : "shares this folder"}</dd>
        <dt>Model</dt>
        <dd>{ask.model || "Claude's own default"}</dd>
        <dt>Role</dt>
        <dd>{ask.role}</dd>
        <dt>Permission mode</dt>
        <dd>{ask.mode || "your setting"}</dd>
      </dl>
    </Dialog>
  );
}

export function SpawnAsk() {
  const app = useApp();
  const { dialog } = useAppState();
  const ask = useTeam()?.pending[0];
  // One dialog at a time.
  if (!ask || dialog || app.readOnly) return null;
  return <Ask key={ask.id} ask={ask} />;
}
