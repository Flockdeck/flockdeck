// The devices, the notification settings, the update and the way out.
import { useContext, useState } from "preact/hooks";
import type { Device } from "../../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button, Dialog, Placeholder, Switch } from "../../controls/index.ts";
import { screenReaderHint } from "../../settings/Row.tsx";
import "../../devices/devices.css";
import { AfterRevoke, DeviceActions, DeviceDialog, useDevices, type Asked } from "../../devices/Devices.tsx";
import { addedByEmail, deviceName, ownerOnly } from "../../devices/model.ts";
import { RemoteContext, Sealed } from "../../devices/Remote.tsx";
import { NotificationSettings, RecentNotices } from "../../notify/Notifications.tsx";
import { RowDot } from "./RowDot.tsx";
import { UpdateRow } from "./UpdateRow.tsx";
import { Providers } from "./Providers.tsx";
import "./more.css";
import { day } from "../../app/time.ts";
import { lazy } from "../../app/lazy.tsx";
import { ReadFailed, Waiting } from "../../app/ReadFailed.tsx";

/** What a Watch device's More leaves out. */
export const watchMoreText = `${ownerOnly}: pair devices, change providers, update Flockdeck.`;

/** What the desktop layout's Settings has that this screen does not. */
/** What the phone's Help and logs row opens, in the desktop layout. */
export const helpText = "the docs, the Flockdeck log and a check of the machine, in the desktop layout";

export const allSettingsText = "appearance, editor, terminal, keys, the project's other settings, Claude and the account, in the desktop layout";

/** The project's provider and model, loaded when More first shows it, outside the phone's first load. */
const RunsOn = lazy(() => import("./RunsOn.tsx").then((m) => m.RunsOn));

const seen = (at: string | undefined) => (at ? day(new Date(at)) : "never");

const describe = (d: Device, self: string | undefined) =>
  [d.id === self ? "this device" : "", d.pending ? "not verified" : d.role, d.needsCode ? addedByEmail : "", d.pending ? "" : d.connected ? "now" : seen(d.lastSeen)]
    .filter(Boolean)
    .join(", ");

export function More(p: { onWhatsNew: () => void }) {
  const app = useApp();
  const { screenReader } = useAppPick("conn", "screenReader");
  const remote = useContext(RemoteContext);
  const devs = useDevices();
  const { list, devices, error, owner } = devs;
  const [picked, setPicked] = useState<string>();
  const [asked, setAsked] = useState<Asked>();
  const device = devices.find((d) => d.id === picked);
  const ask = (a: Asked) => (setPicked(undefined), setAsked(a));

  return (
    <div class="more">
      <h2 class="phone-section">Devices</h2>
      <ReadFailed load={devs.read} title="Cannot list the devices" />
      <AfterRevoke devs={devs} onRevoke={(d) => ask({ kind: "revoke", device: d })} />
      {!list && !error && <Waiting text="Loading..." load={devs.read} />}
      {list && devices.length === 0 && <Placeholder>No paired devices</Placeholder>}
      <div>
        {devices.map((d) => (
          <div key={d.id}>
            <button type="button" class="phone-row" onClick={() => setPicked(d.id)}>
              <RowDot state={d.pending ? "waiting" : d.connected ? "finished" : "idle"} />
              <span class="phone-row-text">
                <b>{deviceName(d)}</b>
                <span class="muted">{describe(d, list?.self)}</span>
              </span>
              <span aria-hidden="true">›</span>
            </button>
            {(d.pending || d.needsCode) && owner && (
              <div class="more-pad">
                <Button variant="danger" onClick={() => ask({ kind: "revoke", device: d })}>
                  {d.pending ? "Revoke..." : "Remove..."}
                </Button>
              </div>
            )}
          </div>
        ))}
      </div>
      {owner && (
        <div class="more-pad">
          <Button onClick={() => setAsked({ kind: "link" })}>Pair a device</Button>
        </div>
      )}

      {/* What is not here on a Watch device, and why. */}
      {app.watchOnly && <p class="more-pad muted">{watchMoreText}</p>}

      <h2 class="phone-section">Notices</h2>
      <div class="more-settings">
        <RecentNotices />
      </div>

      <h2 class="phone-section">Settings</h2>
      <div class="more-settings">
        <NotificationSettings />
        {/* Each device's own, so a phone's screen reader user turns it on here, not in the desktop layout. */}
        <Switch label="Screen reader mode" byDefault={false} hint={screenReaderHint} checked={screenReader} onChange={(on) => app.setScreenReader(on)} />
      </div>

      <Providers />
      <RunsOn />
      {/* The rest of Settings is the desktop layout's: this row says what and takes you there. */}
      <button type="button" class="phone-row" onClick={() => (app.store.set({ fullIde: true }), app.openSettings())}>
        <RowDot state="idle" />
        <span class="phone-row-text">
          <b>All settings</b>
          <span class="muted">{allSettingsText}</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>

      <h2 class="phone-section">{app.machine}</h2>
      {owner && <UpdateRow />}
      <button type="button" class="phone-row" onClick={p.onWhatsNew}>
        <RowDot state="idle" />
        <span class="phone-row-text">
          <b>What's new</b>
          <span class="muted">the release notes of the version {app.machine} runs</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>
      {/* Help and logs is the desktop layout's: this row says what is there and takes you to it. */}
      <button type="button" class="phone-row" onClick={() => (app.store.set({ fullIde: true }), app.openSettings("help"))}>
        <RowDot state="idle" />
        <span class="phone-row-text">
          <b>Help and logs</b>
          <span class="muted">{helpText}</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>
      <button type="button" class="phone-row" onClick={() => app.store.set({ fullIde: true })}>
        <RowDot state="idle" />
        <span class="phone-row-text">
          <b>Open the desktop layout</b>
          <span class="muted">made for wider screens</span>
        </span>
        <span aria-hidden="true">›</span>
      </button>
      <div class="more-pad">
        {remote && <Button onClick={() => remote.leave()}>Choose another machine</Button>}
        <Sealed />
      </div>

      {device && (
        <Dialog key="device" title={deviceName(device)} onCancel={() => setPicked(undefined)} actions={<Button onClick={() => setPicked(undefined)}>Close</Button>}>
          <p class="muted">{describe(device, list?.self)}</p>
          <div class="more-actions">
            <Button onClick={() => ask({ kind: "code", device })}>Safety code</Button>
            {owner && <DeviceActions device={device} onAsk={ask} />}
          </div>
        </Dialog>
      )}
      {asked && <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />}
    </div>
  );
}
