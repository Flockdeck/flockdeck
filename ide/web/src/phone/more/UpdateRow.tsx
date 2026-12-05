// p-more's "Update and restart" row, shown when the machine has a newer
// version. The confirmation says what the desk's says.
import { useEffect, useState } from "preact/hooks";
import type { UpdateStatus } from "../../../../proto/ts/proto.ts";
import { StateDot } from "../../app/bits.tsx";
import { useApp } from "../../app/ctx.ts";
import { Button, Dialog } from "../../controls/index.ts";
import { restartText } from "../../settings/model.ts";

const plain = (v: string) => v.replace("ide-v", "");

export function UpdateRow() {
  const app = useApp();
  const [status, setStatus] = useState<UpdateStatus>();
  const [asking, setAsking] = useState(false);
  useEffect(() => {
    app.transport.call("host.updateStatus", {}).then(setStatus, () => setStatus(undefined));
    return app.transport.on("host.update", setStatus);
  }, []);
  if (!status?.available || !status.latest) return null;
  const version = status.latest;
  const go = (whenIdle: boolean) => {
    setAsking(false);
    void app.attempt(async () => setStatus(await app.transport.call("host.install", { version, whenIdle })));
  };
  const busy = status.phase !== "idle";
  return (
    <>
      <button type="button" class="phone-row" disabled={busy || app.readOnly} onClick={() => setAsking(true)}>
        <StateDot state="finished" />
        <span class="phone-row-text">
          <b>Update and restart</b>
          <span class="muted">{busy ? `${status.phase}...` : `${plain(version)} available`}</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>
      {asking && (
        <Dialog
          title={`Update ${app.machine} to ${plain(version)} and restart?`}
          onCancel={() => setAsking(false)}
          actions={
            <>
              <Button variant="primary" onClick={() => go(false)}>
                Update and restart
              </Button>
              {status.working > 0 && <Button onClick={() => go(true)}>Wait until idle</Button>}
              <Button onClick={() => setAsking(false)}>Cancel</Button>
            </>
          }
        >
          <p>{restartText(status)}</p>
        </Dialog>
      )}
    </>
  );
}
