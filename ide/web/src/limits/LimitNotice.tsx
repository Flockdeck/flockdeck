// The notice of a session that ran out of Claude usage: continue it on
// another provider, resuming its conversation, or wait for the reset.
// Nothing moves a session unless the person chooses to.
import { useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Banner, Button, ErrorText, Select } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useProviders } from "../providers/state.ts";
import { continueChoices, limitTitle } from "./model.ts";

/**
 * add: where providers are added in this layout, and the way there; the desk's
 * Settings when left out.
 */
export function LimitNotice(p: { session: Session; add?: { where: string; open: () => void } }) {
  const app = useApp();
  const providers = useProviders();
  const { list, first } = continueChoices(providers, app.project?.provider);
  const [chosen, setChosen] = useState<string>();
  const [waiting, setWaiting] = useState(false);
  const moving = useAction();
  const s = p.session;
  if (s.state !== "limited" || waiting || app.watchOnly) return null;
  const add = p.add ?? { where: "Settings", open: () => app.openSettings("providers") };
  const to = chosen ?? first;
  const name = list.find((x) => x.id === to)?.name;
  return (
    <Banner tone="warning" title={limitTitle({ reason: s.limit?.reason, resetsAt: s.limit?.resetsAt })}>
      {list.length === 0 ? (
        <span>Add a provider in {add.where} to continue this session on another model meanwhile.</span>
      ) : (
        <span>Continue on another provider meanwhile? The session starts again there and resumes its conversation.</span>
      )}
      {list.length > 1 && <Select label="Continue on" value={to ?? ""} options={list.map((x) => ({ value: x.id, label: x.name }))} onInput={setChosen} />}
      <div class="actions">
        {list.length === 0 ? (
          <Button small variant="primary" onClick={add.open}>
            Add a provider
          </Button>
        ) : (
          <OwnerButton
            small
            variant="primary"
            busyLabel={moving.busy ? "Starting..." : undefined}
            onClick={() => void moving.run(() => app.transport.call("sessions.moveTo", { id: s.id, provider: to! }))}
          >
            {list.length === 1 ? `Continue on ${name}` : "Continue locally"}
          </OwnerButton>
        )}
        <Button small onClick={() => setWaiting(true)}>
          Wait
        </Button>
      </div>
      {moving.error && <ErrorText>{moving.error}</ErrorText>}
    </Banner>
  );
}
