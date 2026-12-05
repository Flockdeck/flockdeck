// set-updates, b-restart, x-update-states and x-quit. Nothing installs by
// itself, and nothing is applied without a verified signature.
import { useEffect, useState } from "preact/hooks";
import type { UpdateStatus } from "../../../proto/ts/proto.ts";
import { Banner, Button, Dialog, Placeholder, Select, Switch } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { quitText, restartText, versionLine } from "./model.ts";

type Asking = { what: "restart" | "install"; version?: string } | { what: "quit" };

export function Updates() {
  const app = useApp();
  const { settings, conn } = useAppState();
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
  const busy = status.phase !== "idle";
  const readOnly = app.readOnly ? "Not available while read only" : busy ? "Wait for the step under way" : undefined;
  const chosen = version || status.latest || "";
  const go = (whenIdle: boolean) => {
    const a = asking!;
    setAsking(undefined);
    if (a.what === "quit") return void app.attempt(() => app.transport.call("host.quit", {}));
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

      <h3>Version</h3>
      <p>{status.phase === "checking" ? "Checking..." : versionLine(status)}</p>
      <div class="settings-actions">
        <Button disabledReason={readOnly} onClick={() => call(() => app.transport.call("host.checkUpdate", {}))}>
          Check now
        </Button>
      </div>
      {status.versions.length > 0 && (
        <>
          <Select
            label="Install a version"
            value={chosen}
            onInput={setVersion}
            options={status.versions.map((v) => ({ value: v, label: v.replace("ide-v", "") }))}
          />
          <div class="settings-actions">
            <Button
              variant="primary"
              disabledReason={readOnly ?? (chosen === status.current ? "That version is running" : undefined)}
              onClick={() => setAsking({ what: "install", version: chosen })}
            >
              Install and restart
            </Button>
          </div>
        </>
      )}
      <Switch
        label="Check once a day"
        checked={settings.updateCheck}
        disabled={app.readOnly}
        onChange={(updateCheck) => void app.saveSettings({ updateCheck })}
      />

      <h3>Restart Flockdeck</h3>
      <p class="muted">Sessions stop and can be resumed.</p>
      <Button disabledReason={readOnly} onClick={() => setAsking({ what: "restart" })}>
        Restart
      </Button>

      {local && (
        <>
          <h3>At this computer only</h3>
          <p class="muted">Close the window and keep sessions running.</p>
          <Button
            onClick={() => {
              window.close();
              // A browser ignores this for a tab the page did not open. If it
              // closed, this never runs.
              setTimeout(() => app.store.set({ toast: { title: "Flockdeck", text: "Close this tab yourself. Sessions keep running." } }), 300);
            }}
          >
            Detach
          </Button>
          <p class="muted">Stop every session and quit. Not offered from other devices.</p>
          <Button variant="danger" onClick={() => setAsking({ what: "quit" })}>
            Quit
          </Button>
        </>
      )}

      {asking && asking.what !== "quit" && (
        <Dialog
          title={`${asking.what === "install" ? `Update ${app.machine} to ${asking.version!.replace("ide-v", "")} and restart` : `Restart ${app.machine}`}?`}
          onCancel={() => setAsking(undefined)}
          actions={
            <>
              <Button variant="primary" onClick={() => go(false)}>
                {asking.what === "install" ? "Update and restart" : "Restart"}
              </Button>
              {status.working > 0 && <Button onClick={() => go(true)}>Wait until idle</Button>}
              <Button onClick={() => setAsking(undefined)}>Cancel</Button>
            </>
          }
        >
          <p>{restartText(status)}</p>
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
          <p>{quitText(status.open)}</p>
        </Dialog>
      )}
    </>
  );
}
