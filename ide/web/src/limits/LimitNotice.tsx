// The notice of a session that ran out of Claude usage. Its choices load
// the first time a session is limited, not with the first paint.
import type { Session } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";

/**
 * add: where providers are added in this layout, and the way there; the desk's
 * Settings when left out.
 */
export type LimitNoticeProps = { session: Session; add?: { where: string; open: () => void } };

const LimitChoice = lazy(() => import("./LimitChoice.tsx").then((m) => m.LimitChoice), "");

export function LimitNotice(p: LimitNoticeProps) {
  const app = useApp();
  if (p.session.state !== "limited" || app.watchOnly) return null;
  return <LimitChoice key={p.session.id} {...p} />;
}
