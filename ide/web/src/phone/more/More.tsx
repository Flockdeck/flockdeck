// p-more: the devices, the notification settings and the way out. Update and
// restart come with milestone 5.
import { useContext, useState } from "preact/hooks";
import type { Device } from "../../../../proto/ts/proto.ts";
import { useApp } from "../../app/ctx.ts";
import { Banner, Button, Dialog, Placeholder } from "../../controls/index.ts";
import "../../devices/devices.css";
import { AfterRevoke, DeviceActions, DeviceDialog, useDevices, when, type Asked } from "../../devices/Devices.tsx";
import { deviceName } from "../../devices/model.ts";
import { RemoteContext, Sealed } from "../../devices/Remote.tsx";
import { NotificationSettings } from "../../notify/Notifications.tsx";
import "./more.css";

const describe = (d: Device, self: string | undefined) =>
  [d.id === self ? "this device" : "", d.pending ? "not verified" : d.role, d.pending ? "" : d.connected ? "now" : when(d.lastSeen)]
    .filter(Boolean)
    .join(", ");

export function More(p: { onFullIde: () => void }) {
  const app = useApp();
  const remote = useContext(RemoteContext);
  const devs = useDevices();
  const { list, devices, error, owner } = devs;
  const [picked, setPicked] = useState<string>();
  const [asked, setAsked] = useState<Asked>();
  const device = devices.find((d) => d.id === picked);
  const ask = (a: Asked) => (setPicked(undefined), setAsked(a));

  return (
    <div class="phone-page">
      <h2>Devices</h2>
      {error && <Banner tone="error" title={error} />}
      <AfterRevoke devs={devs} onRevoke={(d) => ask({ kind: "revoke", device: d })} />
      {!list && !error && <Placeholder>Loading...</Placeholder>}
      {list && devices.length === 0 && <Placeholder>No paired devices</Placeholder>}
      <div>
        {devices.map((d) => (
          <button key={d.id} type="button" class="phone-row" onClick={() => setPicked(d.id)}>
            <span class="phone-row-text">
              <b>{deviceName(d)}</b>
              <span class="muted">{describe(d, list?.self)}</span>
            </span>
            <span aria-hidden="true">›</span>
          </button>
        ))}
      </div>
      {owner && <Button onClick={() => setAsked({ kind: "link" })}>Pair a device</Button>}

      <h2>Settings</h2>
      <div class="more-settings">
        <NotificationSettings />
      </div>

      <h2>{app.machine}</h2>
      <Button onClick={p.onFullIde}>Open the full IDE</Button>
      <p class="muted">It is not designed for narrow screens.</p>
      {remote && <Button onClick={() => remote.leave()}>Choose another machine</Button>}
      <Sealed />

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
