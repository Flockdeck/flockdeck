// What a session the host has marked as maybe stuck says, in its desk tab and
// on the phone, with End and Restart. The host only marks it: nothing happens
// unless the person chooses, and the mark goes at the first sign of life.
import type { Session } from "../../../proto/ts/proto.ts";
import { Banner } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { mayBeStuck, stuckText } from "./model.ts";

// The session actions load when one is chosen: the notice is on the phone's
// first load, which has no other use for them.
const actions = () => import("./actions.ts");

export function StuckNotice(p: { session: Session }) {
  const app = useApp();
  const s = p.session;
  if (!mayBeStuck(s)) return null;
  return (
    <Banner tone="warning" title="This session may be stuck">
      <span>{stuckText}</span>
      <div class="actions">
        <OwnerButton small variant="primary" onClick={() => void actions().then((a) => a.restart(app, s))}>
          Restart
        </OwnerButton>
        <OwnerButton small onClick={() => void actions().then((a) => a.end(app, s))}>
          End session...
        </OwnerButton>
      </div>
    </Banner>
  );
}
