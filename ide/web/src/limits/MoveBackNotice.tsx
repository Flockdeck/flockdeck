// Once Claude's limit has reset, offers to move the sessions that left
// Anthropic when it ran out back onto it.
import { useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Banner, Button, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { nameList, plural } from "../app/text.ts";
import { anthropicId } from "../providers/model.ts";
import { movedOff } from "./model.ts";
import { useLimits } from "./state.ts";

export function MoveBackNotice(p: { sessions: readonly Session[] }) {
  const app = useApp();
  const limits = useLimits();
  const [later, setLater] = useState(false);
  const moving = useAction();
  const moved = movedOff(p.sessions);
  if (!limits || limits.limited || moved.length === 0 || later || app.watchOnly) return null;
  const back = () =>
    moving.run(async () => {
      for (const s of moved) await app.transport.call("sessions.moveTo", { id: s.id, provider: anthropicId });
    });
  return (
    <Banner tone="info" title="Claude's usage limit has reset">
      <span>
        {nameList(moved.map((s) => s.name))} {moved.length === 1 ? "is" : "are"} still on another provider. Move {moved.length === 1 ? "it" : "them"} back to Anthropic? Each starts again and resumes its conversation.
      </span>
      <div class="actions">
        <OwnerButton small variant="primary" busyLabel={moving.busy ? "Moving..." : undefined} onClick={() => void back()}>
          Move {plural(moved.length, "session")} back
        </OwnerButton>
        <Button small onClick={() => setLater(true)}>
          Not now
        </Button>
      </div>
      {moving.error && <ErrorText>{moving.error}</ErrorText>}
    </Banner>
  );
}
