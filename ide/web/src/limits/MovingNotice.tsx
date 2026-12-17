// What a session waiting to move to another provider says, in its desk tab
// and on the phone, until its turn ends and the host moves it. Move now moves
// it at once, after asking: that stops its turn part way.
import type { Session } from "../../../proto/ts/proto.ts";
import { Banner } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { providerName } from "../providers/model.ts";
import { useProviders } from "../providers/state.ts";
import { moveNowText, movingText } from "./words.ts";

export function MovingNotice(p: { session: Session }) {
  const app = useApp();
  const providers = useProviders();
  const s = p.session;
  if (!s.movingTo) return null;
  const to = providerName(providers, s.movingTo);
  const moveNow = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Move "${s.name}" to ${to} now?`,
        text: moveNowText(to),
        action: "Move now",
        busy: "Moving...",
        danger: true,
        run: async () => {
          await app.transport.call("sessions.moveTo", { id: s.id, provider: s.movingTo! });
        },
      },
    });
  return (
    <Banner tone="info" title={`Waiting to move to ${to}`}>
      <span>{movingText}</span>
      <div class="actions">
        <OwnerButton small onClick={moveNow}>
          Move now...
        </OwnerButton>
      </div>
    </Banner>
  );
}
