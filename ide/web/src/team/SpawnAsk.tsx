// A helper that needs your yes. Later has the focus, and Esc is Later too, so
// that typing meant for a terminal neither starts nor refuses one: both are
// always chosen.
import type { SpawnRequest } from "../../../proto/ts/proto.ts";
import { Button, Dialog } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { sharedTeam, useTeam } from "./state.ts";
import { useStore } from "../app/store.ts";
import { plural, visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import type { Controller } from "../app/controller.ts";

/** Starts the helper asked for, or refuses it. */
const answerSpawn = (app: Controller, id: string, allow: boolean) => app.transport.call("team.approveSpawn", { id, allow });

/**
 * Asks once whether to start, or refuse, every helper in asks, then answers
 * each. Those asked for after the question are not in it.
 */
export function answerAll(app: Controller, asks: readonly SpawnRequest[], allow: boolean): void {
  const n = asks.length;
  app.store.set({
    dialog: {
      kind: "confirm",
      title: allow ? `Start ${plural(n, "helper")}?` : `Refuse ${plural(n, "helper")}?`,
      text: allow ? "Each is another Claude session, which works on its task and answers the session that asked for it." : "Each session that asked is told no, and carries on without that helper.",
      facts: asks.map((a) => [a.parent, a.task]),
      action: allow ? "Start all" : "Refuse all",
      busy: allow ? "Starting..." : "Refusing...",
      danger: !allow,
      run: async () => {
        for (const a of asks) await answerSpawn(app, a.id, allow);
      },
    },
  });
}

/** Start all and Refuse all, for two or more helpers waiting. */
export function AnswerAll({ asks }: { asks: readonly SpawnRequest[] }) {
  const app = useApp();
  if (asks.length < 2) return null;
  return (
    <>
      <OwnerButton small onClick={() => answerAll(app, asks, true)}>
        Start all {asks.length}...
      </OwnerButton>
      <OwnerButton small onClick={() => answerAll(app, asks, false)}>
        Refuse all {asks.length}...
      </OwnerButton>
    </>
  );
}

/**
 * A helper waiting for an answer, as the Team views list it, with Start and
 * Refuse there too: with several waiting, each can be answered in any order.
 */
export function AskRow({ ask, class: cls }: { ask: SpawnRequest; class?: string }) {
  const app = useApp();
  const action = useAction();
  const why = action.busy ? "Sending..." : undefined;
  return (
    <div class={"team-ask" + (cls ? ` ${cls}` : "")}>
      <span>
        "{ask.parent}" wants to start a helper: <span class="spawn-task">{ask.task}</span>
      </span>
      <span class="actions">
        <OwnerButton small variant="primary" label={`Start helper for ${ask.parent}`} disabledReason={why} onClick={() => void action.attempt(() => answerSpawn(app, ask.id, true))}>
          Start helper
        </OwnerButton>
        <OwnerButton small label={`Refuse helper for ${ask.parent}`} disabledReason={why} onClick={() => void action.attempt(() => answerSpawn(app, ask.id, false))}>
          Refuse
        </OwnerButton>
      </span>
    </div>
  );
}

/** waiting: every helper this window has not put off, this one first. */
function Ask({ ask, waiting }: { ask: SpawnRequest; waiting: readonly SpawnRequest[] }) {
  const app = useApp();
  const more = waiting.length - 1;
  const later = () => sharedTeam(app).putOff(ask.id);
  const action = useAction();
  const sending = !!action.busy;
  const answer = (allow: boolean) => action.attempt(() => answerSpawn(app, ask.id, allow));
  const why = sending ? "Sending..." : undefined;
  return (
    <Dialog
      title={`"${ask.parent}" wants to start a helper`}
      onCancel={later}
      actions={
        <>
          <Button variant="primary" disabledReason={why} onClick={() => void answer(true)}>
            Start helper
          </Button>
          <Button disabled={sending} onClick={() => void answer(false)}>
            Refuse
          </Button>
          <Button initialFocus hint="It waits in Team until you answer" onClick={later}>
            Later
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
        {ask.provider && (
          <>
            <dt>Provider</dt>
            <dd>{visible(ask.provider)}</dd>
          </>
        )}
        <dt>Model</dt>
        <dd>{ask.model || "Claude's own default"}</dd>
        <dt>Role</dt>
        <dd>{ask.role}</dd>
        <dt>Permission mode</dt>
        <dd>{ask.mode || "your setting"}</dd>
      </dl>
      {more > 0 && (
        <div class="actions">
          <span class="muted grow">
            {plural(more, "more helper")} {more === 1 ? "waits" : "wait"} for an answer after this one.
          </span>
          <AnswerAll asks={waiting} />
        </div>
      )}
      {/* The phone has no project settings. */}
      {app.state.width !== "phone" && <p class="muted">To start helpers without being asked, turn off Ask before a session starts a helper in Settings, This project.</p>}
    </Dialog>
  );
}

export function SpawnAsk() {
  const app = useApp();
  const { dialog } = useAppPick("dialog", "conn");
  const pending = useTeam()?.pending ?? [];
  const { later } = useStore(sharedTeam(app).store);
  // Those put off wait in Team, where they are answered.
  const waiting = pending.filter((a) => !later.has(a.id));
  const ask = waiting[0];
  // One dialog at a time.
  if (!ask || dialog || app.readOnly) return null;
  return <Ask key={ask.id} ask={ask} waiting={waiting} />;
}
