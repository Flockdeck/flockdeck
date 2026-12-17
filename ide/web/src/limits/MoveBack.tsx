// The offer to move the sessions that left Anthropic when Claude ran out
// back onto it, once Claude can be used again, or while a limit with no
// reset time waits for the person to end it. MoveBackNotice loads it once a
// session has moved off.
import { useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Banner, Button, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { OwnerButton } from "../app/owner.tsx";
import { nameList, plural } from "../app/text.ts";
import { anthropicId } from "../providers/model.ts";
import { betweenTurns, movedOff } from "./model.ts";
import { errorText } from "../app/errors.ts";
import { announce } from "../app/spoken.ts";
import { focusNearWhenGone } from "../controls/opener.ts";
import { busyText, limitTitle } from "./words.ts";
import { useLimits } from "./state.ts";

export function MoveBack(p: { sessions: readonly Session[] }) {
  const app = useApp();
  const limits = useLimits();
  // Not now puts off the one question it was pressed on: Claude being back
  // is another, and is asked once it is.
  const [later, setLater] = useState<boolean>();
  const moving = useAction();
  const ending = useAction();
  // One with a reset time ends on its own.
  if (!limits || (limits.limited && (limits.resetsAt || !hostHas(app, "clearLimit")))) return null;
  const limited = limits.limited;
  // One already waiting for its turn to end says so on its own line.
  const all = movedOff(p.sessions).filter((s) => !s.movingTo);
  // One in a turn is not cut short: the host moves it once the turn ends, or
  // an older host's is offered then.
  const afterTurn = hostHas(app, "moveAfterTurn");
  const moved = afterTurn ? all : all.filter(betweenTurns);
  const busy = all.filter((s) => !betweenTurns(s));
  if (later === limited || (limited ? all : moved).length === 0) return null;
  // Each way out takes the notice away: the focus goes to the nearest control left.
  const leave = () => focusNearWhenGone(document.activeElement?.closest(".banner"));
  const notNow = (
    <Button small onClick={() => (leave(), setLater(limited))}>
      Not now
    </Button>
  );
  if (limited) {
    // Credit comes back when it is added, which only the person knows.
    const credit = limits.reason === "billing";
    const one = all.length === 1;
    const end = () => void ending.run(() => app.transport.call("limits.clear", {}));
    return (
      <Banner tone="info" title={limitTitle(limits)}>
        <span>
          {nameList(all.map((s) => s.name))} {one ? "is" : "are"} on another provider meanwhile. {credit ? "Once you've added credit" : "Once Claude's usage is back"}, move {one ? "it" : "them"} back to Anthropic from here.
        </span>
        {/* The same place as Move back's, so the focus stays on the button as it becomes that. */}
        <div class="actions">
          <OwnerButton small variant="primary" onClick={end}>
            {credit ? "I've added credit" : "Claude's usage is back"}
          </OwnerButton>
          {notNow}
        </div>
        {ending.error && <ErrorText>{ending.error}</ErrorText>}
      </Banner>
    );
  }
  const back = async () => {
    const now = moved.filter(betweenTurns).map((s) => s.name);
    const later = moved.filter((s) => !betweenTurns(s)).map((s) => s.name);
    const all = await moving.run(async () => {
      // Each is tried: one refused leaves the others to move, and is named.
      const refused: string[] = [];
      for (const s of moved)
        await app.transport
          .call("sessions.moveTo", { id: s.id, provider: anthropicId, ...(!betweenTurns(s) && { afterTurn: true }) })
          .catch((e: unknown) => refused.push(`${s.name} was not moved back. ${errorText(e, app.machine)}.`));
      if (refused.length > 0) throw new Error(refused.join(" "));
    });
    if (!all) return;
    leave();
    announce([now.length > 0 && `${nameList(now)} ${now.length === 1 ? "is" : "are"} back on Anthropic.`, later.length > 0 && busyText(later, true)].filter(Boolean).join(" "));
  };
  return (
    <Banner tone="info" title="Claude can be used again">
      <span>
        {nameList(moved.map((s) => s.name))} {moved.length === 1 ? "is" : "are"} still on another provider. Move {moved.length === 1 ? "it" : "them"} back to Anthropic? Each starts again and resumes its conversation.
        {busy.length > 0 && ` ${busyText(busy.map((s) => s.name), afterTurn)}`}
      </span>
      <div class="actions">
        <OwnerButton small variant="primary" busyLabel={moving.busy ? "Moving..." : undefined} onClick={() => void back()}>
          Move {plural(moved.length, "session")} back
        </OwnerButton>
        {notNow}
      </div>
      {moving.error && <ErrorText>{moving.error}</ErrorText>}
    </Banner>
  );
}
