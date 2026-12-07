// set-updates, b-restart, x-update-states and x-quit. Nothing installs by
// itself, and nothing is applied without a verified signature.
import { useEffect, useState } from "preact/hooks";
import type { UpdateStatus } from "../../../proto/ts/proto.ts";
import { Banner, Button, Dialog, Placeholder, Switch } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { Row } from "./Row.tsx";
import { busyCounts, quitText, restartText, restartTitle, versionLine } from "./model.ts";

type Asking = { what: "restart" | "install"; version?: string } | { what: "quit" };

export function Updates() {
  const app = useApp();
  const { settings, conn, sessions } = useAppState();
  const [status, setStatus] = useState<UpdateStatus>();
  const [local, setLocal] = useState(false);
  const [version, setVersion] = useState("");
  const [asking, setAsking] = useState<Asking>();

  const take = (s: UpdateStatus) => {
    setStatus(s);
    setLocal(s.local);
  };
  const call = (what: () => Promise<UpdateStatus>) => void app.attempt(async () => take(await what()));
  useEffect(() => {
    // Read again on every connection: the host that restarted sends nothing to
    // say it is back.
    if (conn.status !== "connected") return;
    call(() => app.transport.call("host.updateStatus", {}));
    // A broadcast does not know who it is for, so local stays as it was.
    return app.transport.on("host.update", setStatus);
  }, [conn.status]);

  if (!status) return <Placeholder>Loading...</Placeholder>;
  // Counted from the live list, so the dialog says what is busy as it is now.
  const live = busyCounts(sessions ?? []);
  const busy = status.phase !== "idle";
  const readOnly = app.readOnly ? "Not available while read only" : busy ? "Wait for the step under way" : undefined;
  const chosen = version || status.latest || "";
  const go = (whenIdle: boolean) => {
    const a = asking!;
    setAsking(undefined);
    if (a.what === "quit") {
      // The lost-connection dialog that follows must not say sessions are running.
      return void app.attempt(async () => {
        await app.transport.call("host.quit", {});
        app.store.set({ quit: true });
      });
    }
    call(() =>
      a.what === "install"
        ? app.transport.call("host.install", { version: a.version, whenIdle })
        : app.transport.call("host.restart", { whenIdle }),
    );
  };
  return (
    <>
      {status.phase === "waiting" && (
        <Banner tone="warning" title="Will restart when idle">
          <Button small onClick={() => call(() => app.transport.call("host.restart", { cancel: true }))}>
            Cancel
          </Button>
        </Banner>
      )}
      {status.phase === "installing" && <Banner tone="info" title={`Downloading and verifying ${chosen}...`} />}
      {status.phase === "restarting" && <Banner tone="info" title="Restarting..." />}
      {status.error && (
        <Banner tone="error" title="Update failed">
          {status.error} Nothing was changed.
        </Banner>
      )}

      <Row label="Version">
        <span>{status.phase === "checking" ? "Checking..." : versionLine(status)}</span>
      </Row>
      <Row label="Check for updates">
        <Button small disabledReason={readOnly} onClick={() => call(() => app.transport.call("host.checkUpdate", {}))}>
          Check now
        </Button>
      </Row>
      {status.versions.length > 0 && (
        <Row label="Install a version">
          <select class="input" aria-label="Install a version" value={chosen} onInput={(e) => setVersion(e.currentTarget.value)}>
            {status.versions.map((v) => (
              <option key={v} value={v}>
                {v.replace("ide-v", "")}
              </option>
            ))}
          </select>
          <Button
            variant="primary"
            disabledReason={readOnly ?? (chosen === status.current ? "That version is running" : undefined)}
            onClick={() => setAsking({ what: "install", version: chosen })}
          >
            Install and restart
          </Button>
        </Row>
      )}
      <Switch
        label="Check once a day"
        checked={settings.updateCheck}
        disabled={app.readOnly}
        onChange={(updateCheck) => void app.saveSettings({ updateCheck })}
      />
      <Row label="Restart Flockdeck" help="Sessions stop and can be resumed.">
        <Button disabledReason={readOnly} onClick={() => setAsking({ what: "restart" })}>
          Restart
        </Button>
      </Row>

      {local && (
        <>
          <h3>At this computer only</h3>
          <Row label="Detach">
            <Button
              small
              onClick={() => {
                window.close();
                // A browser ignores this for a tab the page did not open. If it
                // closed, this never runs.
                setTimeout(() => app.store.set({ toast: { title: "Flockdeck", text: "Close this tab yourself. Sessions keep running." } }), 300);
              }}
            >
              Close window, keep sessions running
            </Button>
          </Row>
          <Row label="Quit" help="Not offered from other devices.">
            <Button small variant="danger" onClick={() => setAsking({ what: "quit" })}>
              Stop every session and quit
            </Button>
          </Row>
        </>
      )}

      {asking && asking.what !== "quit" && (
        <Dialog
          title={restartTitle(app.machine, asking.what === "install" ? asking.version : undefined)}
          onCancel={() => setAsking(undefined)}
          actions={
            <>
              <Button variant="primary" onClick={() => go(false)}>
                {asking.what === "install" ? "Update and restart" : "Restart"}
              </Button>
              {live.working + live.waiting > 0 && <Button onClick={() => go(true)}>Wait until idle</Button>}
              <Button onClick={() => setAsking(undefined)}>Cancel</Button>
            </>
          }
        >
          <p>{restartText(live)}</p>
        </Dialog>
      )}
      {asking?.what === "quit" && (
        <Dialog
          title="Quit Flockdeck on this computer?"
          onCancel={() => setAsking(undefined)}
          actions={
            <>
              <Button variant="primary-danger" onClick={() => go(false)}>
                Quit
              </Button>
              <Button initialFocus onClick={() => setAsking(undefined)}>
                Cancel
              </Button>
            </>
          }
        >
          <p>{quitText(live.open)}</p>
        </Dialog>
      )}
    </>
  );
}
