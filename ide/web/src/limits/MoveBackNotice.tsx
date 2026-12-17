// Once Claude can be used again, offers to move the sessions that left
// Anthropic when it ran out back onto it. The offer loads only then, not
// with the first paint.
import type { Session } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";
import { movedOff } from "./model.ts";
import { useLimits } from "./state.ts";

const MoveBack = lazy(() => import("./MoveBack.tsx").then((m) => m.MoveBack), "");

export function MoveBackNotice(p: { sessions: readonly Session[] }) {
  const app = useApp();
  const limits = useLimits();
  if (!limits || limits.limited || app.watchOnly || movedOff(p.sessions).length === 0) return null;
  return <MoveBack sessions={p.sessions} />;
}
