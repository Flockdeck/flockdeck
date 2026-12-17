// The choice a session that ran out of Claude usage offers: continue it on
// another provider, resuming its conversation, or wait for the reset.
// Nothing moves a session unless the person chooses to. LimitNotice loads
// it once a session is limited.
import { useState } from "preact/hooks";
import type { LimitNoticeProps } from "./LimitNotice.tsx";
import { Banner, Button, ErrorText, Select } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useProviders } from "../providers/state.ts";
import { continueChoices } from "./model.ts";
import { limitTitle, resetText } from "./text.ts";
import { useProviderStatus } from "../providers/status.ts";
import { ProviderStatusLine } from "../providers/ProviderStatusLine.tsx";
import { DownloadButton } from "../providers/ProviderActions.tsx";
import { needsDownload } from "../providers/setup.ts";
import { runsHere } from "../providers/model.ts";
import { startOrAsk } from "../sessions/memory.ts";
import { SiteLinks } from "../app/sitelinks.tsx";

export function LimitChoice(p: LimitNoticeProps) {
  const app = useApp();
  const providers = useProviders();
  const { list, first } = continueChoices(providers, app.project?.provider);
  const [chosen, setChosen] = useState<string>();
  const [waiting, setWaiting] = useState(false);
  const moving = useAction();
  const s = p.session;
  const to = chosen ?? first;
  const target = list.find((x) => x.id === to);
  // Read before any return: a hook is called on every draw, or on none.
  const st = useProviderStatus(target).value;
  if (s.state !== "limited" || app.watchOnly) return null;
  // Waiting is not a dead end: it says what happens next, and the choice can be had again.
  if (waiting)
    return (
      <p class="muted limit-waiting">
        {s.limit?.resetsAt ? `Waiting for Claude's usage to reset at ${resetText(s.limit.resetsAt)}.` : "Waiting for Claude's usage to reset."} Send the session a message then to carry on.{" "}
        <Button small variant="link" onClick={() => setWaiting(false)}>
          Continue elsewhere instead
        </Button>
      </p>
    );
  const add = p.add ?? { where: "Settings", open: () => app.openSettings("providers") };
  const name = target?.name;
  // A local model not downloaded yet, or downloading, is got from here, not from Settings.
  const missing = needsDownload(st, target?.kind);
  const download = missing || st?.state === "downloading";
  const notYet = st?.state === "downloading" ? "Its model is still downloading" : missing ? "Download its model first" : undefined;
  return (
    <Banner tone="warning" title={limitTitle({ reason: s.limit?.reason, resetsAt: s.limit?.resetsAt })}>
      {list.length === 0 ? (
        <span>Add a provider in {add.where} to continue this session on another model meanwhile.</span>
      ) : (
        <span>Continue on another provider meanwhile? The session starts again there and resumes its conversation.</span>
      )}
      {list.length > 1 && <Select label="Continue on" value={to ?? ""} options={list.map((x) => ({ value: x.id, label: x.name }))} onInput={setChosen} />}
      {runsHere(target?.kind) && <ProviderStatusLine provider={target} named />}
      <div class="actions">
        {download && target && <DownloadButton provider={target} />}
        {list.length === 0 ? (
          <Button small variant="primary" onClick={add.open}>
            Add a provider
          </Button>
        ) : (
          <OwnerButton
            small
            variant="primary"
            disabledReason={notYet}
            busyLabel={moving.busy ? "Starting..." : undefined}
            onClick={() => void moving.run(() => startOrAsk(app, (startAnyway) => app.transport.call("sessions.moveTo", { id: s.id, provider: to!, ...(startAnyway && { startAnyway }) }).then(() => undefined)))}
          >
            {`Continue on ${name}`}
          </OwnerButton>
        )}
        <Button small onClick={() => setWaiting(true)}>
          Wait
        </Button>
      </div>
      {moving.error && (
        <ErrorText>
          <SiteLinks text={moving.error} />
        </ErrorText>
      )}
    </Banner>
  );
}
