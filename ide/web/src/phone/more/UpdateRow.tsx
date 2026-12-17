// The "Update and restart" row, shown when the machine has a newer
// version. The confirmation says what the desk's says.
import { useEffect, useState } from "preact/hooks";
import type { UpdateStatus } from "../../../../proto/ts/proto.ts";
import { RowDot } from "./RowDot.tsx";
import { useApp } from "../../app/ctx.ts";
import { useSelect } from "../../app/store.ts";
import { Button, Dialog } from "../../controls/index.ts";
import { busyCounts, restartText, restartTitle } from "../../settings/model.ts";
import { sentence, versionName } from "../../app/text.ts";

const phases: Record<string, string> = {
  checking: "Checking...",
  waiting: "Waiting for sessions to be idle...",
  installing: "Installing...",
  restarting: "Restarting...",
};


export function UpdateRow() {
  const app = useApp();
  const [status, setStatus] = useState<UpdateStatus>();
  const [asking, setAsking] = useState(false);
  const live = useSelect(app.store, (st) => busyCounts(st.sessions ?? []));
  useEffect(() => {
    // Only an Owner may read the update or install it.
    if (app.watchOnly) return;
    app.transport.call("host.updateStatus", {}).then(setStatus, () => setStatus(undefined));
    return app.transport.on("host.update", setStatus);
  }, [app.watchOnly]);
  if (app.watchOnly || !status?.available || !status.latest) return null;
  const version = status.latest;
  const go = (whenIdle: boolean) => {
    setAsking(false);
    void app.attempt(async () => setStatus(await app.transport.call("host.install", { version, whenIdle })));
  };
  const busy = status.phase !== "idle";
  return (
    <>
      <button type="button" class="phone-row" disabled={busy || app.readOnly} onClick={() => setAsking(true)}>
        <RowDot state="finished" />
        <span class="phone-row-text">
          <b>Update and restart</b>
          <span class="muted">{busy ? (phases[status.phase] ?? "Working...") : status.error ? `Not updated: ${sentence(status.error)} Nothing was changed. Try again.` : `${versionName(version)} available`}</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>
      {asking && (
        <Dialog
          title={restartTitle(app.machine, version)}
          onCancel={() => setAsking(false)}
          actions={
            <>
              <Button variant="primary" onClick={() => go(false)}>
                Update and restart
              </Button>
              {live.working + live.waiting > 0 && <Button onClick={() => go(true)}>Wait until idle</Button>}
              <Button onClick={() => setAsking(false)}>Cancel</Button>
            </>
          }
        >
          <p>{restartText(live)}</p>
        </Dialog>
      )}
    </>
  );
}
