// What a session's own tab says of the helpers it started: how many run,
// which wait for the person, whom it cannot answer for, and the way to them.
import type { Session } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { shallowEqual, useSelect } from "../app/store.ts";
import { Button } from "../controls/index.ts";
import { plural, visible } from "../app/text.ts";
import { stateLine } from "./model.ts";
import { useTeam } from "../team/state.ts";

/** The helpers of lead still running, as its tab tells them: "" with none. */
export function helpersText(lead: string, sessions: readonly Session[]): string {
  const mine = sessions.filter((s) => s.parentId === lead && s.state !== "exited");
  if (mine.length === 0) return "";
  const waiting = mine.filter((s) => s.state === "waiting" || s.state === "limited");
  const busy = mine.filter((s) => s.state === "working" || s.state === "starting").length;
  const done = mine.length - waiting.length - busy;
  const parts = [...waiting.map((s) => `${s.name} ${stateLine(s)}, which only you can answer`), busy ? `${busy} working` : "", done ? `${done} at rest` : ""];
  return `${plural(mine.length, "helper")} running: ${parts.filter(Boolean).join(", ")}`;
}

/** The line, with Open for the first waiting helper and Team; the desk's ways to them unless given. */
export function HelpersLine({ session, onOpen, onTeam }: { session: Session; onOpen?: (id: string) => void; onTeam?: () => void }) {
  const app = useApp();
  const mine = useSelect(app.store, (st) => (st.sessions ?? []).filter((s) => s.parentId === session.id && s.state !== "exited"), (a, b) => a.length === b.length && a.every((s, i) => shallowEqual(s, b[i])));
  const text = helpersText(session.id, mine);
  if (!text) return null;
  const first = mine.find((s) => s.state === "waiting" || s.state === "limited");
  return (
    <div class="session-line">
      <span class={first ? "is-waiting ellipsis" : "muted ellipsis"}>{text}</span>
      <span class="grow" />
      {first && (
        <Button small variant="link" onClick={() => (onOpen ?? ((id) => app.openSession(id)))(first.id)}>
          Open {first.name}
        </Button>
      )}
      <Button small variant="link" onClick={() => (onTeam ?? (() => app.showTeamNode(session.id)))()}>
        Show in Team
      </Button>
    </div>
  );
}

/**
 * On a helper's own tab once it has finished: that its answer went back, and
 * the next step, Review its branch, while the session is still open to look at.
 */
export function FinishedLine({ session }: { session: Session }) {
  const app = useApp();
  const finished = useTeam()?.helpers.some((x) => x.sessionId === session.id && x.finished) ?? false;
  const parent = useSelect(app.store, (st) => st.sessions?.find((x) => x.id === session.parentId)?.name);
  if (!finished) return null;
  const review = !app.watchOnly && app.ownBranch(session);
  return (
    <div class="session-line">
      <span class="muted ellipsis">{`Finished. Its answer went back to ${parent ? visible(parent) : "the session that started it"}.`}</span>
      <span class="grow" />
      {review && (
        <Button small variant="primary" onClick={() => app.reviewSession(session.id)}>
          Review its branch
        </Button>
      )}
    </div>
  );
}
