// Updates, restart and quit. Nothing installs by
// itself, and nothing is applied without a verified signature.
import { Loading } from "../app/bits.tsx";
import { useEffect, useState } from "preact/hooks";
import type { UpdateStatus } from "../../../proto/ts/proto.ts";
import { Banner, Button, Dialog, Switch } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { Row } from "./Row.tsx";
import { busyCounts, defaults, quitText, restartText, restartTitle, updateFailedText, versionLine, waitingText } from "./model.ts";
import { versionName } from "../app/text.ts";
import { errorText } from "../app/errors.ts";
import { useUnsaved } from "../files/held.ts";

type Asking = { what: "restart" | "install"; version?: string } | { what: "quit" };

export function Updates() {
  const app = useApp();
  const { settings, conn } = useAppPick("settings", "conn");
  // Counted from the live list, so the dialog says what is busy as it is now.
  const live = useSelect(app.store, (st) => busyCounts(st.sessions ?? []));
  const unsaved = useUnsaved().length;
  const [status, setStatus] = useState<UpdateStatus>();
  const [local, setLocal] = useState(false);
  const [version, setVersion] = useState("");
  const [asking, setAsking] = useState<Asking | undefined>(() => (app.takeQuitAsk() ? { what: "quit" } : undefined));
  // Why the first read failed, said in place of the page until a read works.
  const [failed, setFailed] = useState<string>();
  const read = () => {
    setFailed(undefined);
    app.transport.call("host.updateStatus", {}).then(take, (e: unknown) => setFailed(errorText(e, app.machine)));
  };

  const take = (s: UpdateStatus) => {
    setStatus(s);
    setLocal(s.local);
  };
  const call = (what: () => Promise<UpdateStatus>) => void app.attempt(async () => take(await what()));
  useEffect(() => {
    // Read again on every connection: the host that restarted sends nothing to
    // say it is back.
    if (conn.status !== "connected") return;
    read();
    // A broadcast does not know who it is for, so local stays as it was.
    return app.transport.on("host.update", setStatus);
  }, [conn.status]);

  if (!status)
    return failed ? (
      <Banner
        tone="error"
        title="Could not read the version and updates"
        actions={
          <>
            <div class="actions">
              <Button small onClick={read}>
                Try again
              </Button>
            </div>
          </>
        }
      >
        <span>{failed}</span>
      </Banner>
    ) : (
      <Loading text="Loading..." />
    );
  const busy = status.phase !== "idle";
  const readOnly = app.whyReadOnly ?? (busy ? "Wait for the current step to finish" : undefined);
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
          <Banner
            tone="warning"
            title="Will restart when idle"
            actions={
              <Button small onClick={() => call(() => app.transport.call("host.restart", { cancel: true }))}>
                Cancel
              </Button>
            }
          >
            <span>{waitingText(status.staged)}</span>
          </Banner>
        )}
        {status.phase === "installing" && <Banner tone="info" title={`Downloading and verifying ${versionName(chosen)}...`} />}
        {status.phase === "restarting" && <Banner tone="info" title="Restarting..." />}
        {status.error && (
          <Banner tone="error" title="Update failed">
            {updateFailedText(status.error)}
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
        <Switch
          label="Check once a day"
          hint="Says when a release is ready to install. Nothing installs by itself."
          byDefault={defaults.updateCheck}
          checked={settings.updateCheck}
          disabledReason={app.whyReadOnly}
          onChange={(updateCheck) => void app.saveSettings({ updateCheck })}
        />
        {status.versions.length > 0 && (
          <Row label="Install a version">
            <select class="input" aria-label="Install a version" value={chosen} onInput={(e) => setVersion(e.currentTarget.value)}>
              {status.versions.map((v) => (
                <option key={v} value={v}>
                  {versionName(v)}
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
        <Row label="Restart Flockdeck" help="Open sessions start again once Flockdeck is back.">
          <Button disabledReason={readOnly} onClick={() => setAsking({ what: "restart" })}>
            Restart
          </Button>
        </Row>

        {local && (
          <>
            <h3>This machine</h3>
            <Row label="Detach">
              <Button
                small
                onClick={() => {
                  window.close();
                  // A browser ignores this for a tab the page did not open. If it
                  // closed, this never runs.
                  setTimeout(() => app.say("Close this tab yourself. Sessions keep running."), 300);
                }}
              >
                Close window, keep sessions running
              </Button>
            </Row>
            <Row label="Quit">
              <Button small variant="danger" onClick={() => setAsking({ what: "quit" })}>
                Quit Flockdeck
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
                <Button initialFocus onClick={() => setAsking(undefined)}>
                  Cancel
                </Button>
              </>
            }
          >
            <p>{restartText(live)}</p>
          </Dialog>
        )}
        {asking?.what === "quit" && (
          <Dialog
            title="Quit Flockdeck on this machine?"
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
            <p>{quitText(live, unsaved)}</p>
          </Dialog>
        )}
    </>
  );
}
