// The device list: read, rename and revoke. In milestone 1b roles are read
// only and a device is paired from a shell on the machine.
import { useEffect, useState } from "preact/hooks";
import type { Device, DeviceList, DeviceNotice } from "../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { Banner, Button, Dialog, Input, Placeholder } from "../controls/index.ts";
import { SafetyCode } from "./Code.tsx";
import { cascade, deviceName, dismiss, noticeText, unseen, who } from "./model.ts";

type Asked = { kind: "revoke"; device: Device } | { kind: "rename"; device: Device; name: string } | { kind: "code"; device: Device };

const when = (at: string | undefined) => (at ? new Date(at).toLocaleString() : "never");

export function Devices({ onClose }: { onClose: () => void }) {
  const app = useApp();
  const { conn } = useAppState();
  const [list, setList] = useState<DeviceList>();
  const [error, setError] = useState<string>();
  const [asked, setAsked] = useState<Asked>();
  const [busy, setBusy] = useState(false);
  const [after, setAfter] = useState<{ warning: string; others: Device[] }>();
  const owner = conn.status === "connected" && conn.hello.role === "owner";

  const load = () =>
    app.transport.call("devices.list", {}).then(setList, (e: Error) => setError(e.message));
  useEffect(() => {
    void load();
    return app.transport.on("device.changed", () => void load());
  }, [conn.status]);

  const run = async (act: () => Promise<void>) => {
    setBusy(true);
    setError(undefined);
    try {
      await act();
      setAsked(undefined);
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  };

  const revoke = (device: Device) =>
    run(async () => {
      const r = await app.transport.call("devices.revoke", { id: device.id });
      const gone = new Set(r.removed.map((d) => d.id));
      const warning = r.notSaved ? `${r.warning} The list could not be saved: these devices return if the machine restarts.` : r.warning;
      setAfter((was) => ({
        warning,
        others: [...(was?.others ?? []), ...(r.others ?? [])].filter((d, i, all) => !gone.has(d.id) && all.findIndex((x) => x.id === d.id) === i),
      }));
    });

  const ask = (next: Asked) => {
    setError(undefined);
    setAsked(next);
  };
  const cancel = () => setAsked(undefined);
  const devices = list?.devices ?? [];

  // The keys give each dialog its own mount, so each takes and returns focus.
  if (asked?.kind === "revoke") {
    const d = asked.device;
    const also = cascade(devices, d.id);
    const self = d.id === list?.self || also.some((x) => x.id === list?.self);
    return (
      <Dialog
        key="revoke"
        title={`Revoke "${deviceName(d)}"?`}
        onCancel={cancel}
        actions={
          <>
            <Button variant="danger" busyLabel={busy ? "Revoking..." : undefined} onClick={() => void revoke(d)}>
              Revoke
            </Button>
            <Button initialFocus onClick={cancel}>
              Cancel
            </Button>
          </>
        }
      >
        <div>It is disconnected now.{also.length > 0 && " These devices it added are revoked too:"}</div>
        {also.map((x) => (
          <b key={x.id}>{deviceName(x)}</b>
        ))}
        {self && <div>You will lose this connection.</div>}
        {error && (
          <div class="field-error" role="alert">
            {error}
          </div>
        )}
      </Dialog>
    );
  }

  if (asked?.kind === "rename") {
    const d = asked.device;
    const name = asked.name.trim();
    const save = () => {
      if (name) void run(async () => void (await app.transport.call("devices.rename", { id: d.id, name })));
    };
    return (
      <Dialog
        key="rename"
        title="Rename device"
        onCancel={cancel}
        actions={
          <>
            <Button variant="primary" disabledReason={name ? undefined : "A name is needed"} busyLabel={busy ? "Renaming..." : undefined} onClick={save}>
              Rename
            </Button>
            <Button onClick={cancel}>Cancel</Button>
          </>
        }
      >
        <form onSubmit={(e) => (e.preventDefault(), save())}>
          <Input label="Name" value={asked.name} onInput={(v) => setAsked({ ...asked, name: v })} error={error} />
        </form>
      </Dialog>
    );
  }

  if (asked?.kind === "code") {
    return (
      <Dialog key="code" title={`Safety code of ${deviceName(asked.device)}`} onCancel={cancel} actions={<Button onClick={cancel}>Close</Button>}>
        <SafetyCode code={asked.device.safetyCode} />
      </Dialog>
    );
  }

  return (
    <Dialog key="list" title="Devices" onCancel={onClose} actions={<Button onClick={onClose}>Close</Button>}>
      <div class="devices">
        <div class="muted">
          To pair a device, run <code>flockdeck remote pair</code> on {app.machine}.
        </div>
        {error && <Banner tone="error" title={error} />}
        {after && (
          <Banner tone="warning" title={after.warning}>
            {after.others.length > 0 && <div>These were added, verified or raised since then and are still listed:</div>}
            {after.others.map((d) => (
              <div key={d.id}>
                {deviceName(d)}{" "}
                <Button small disabledReason={owner ? undefined : "This device can only watch"} onClick={() => ask({ kind: "revoke", device: d })}>
                  Revoke
                </Button>
              </div>
            ))}
          </Banner>
        )}
        {!list ? (
          !error && <Placeholder>Loading...</Placeholder>
        ) : devices.length === 0 ? (
          <Placeholder>No paired devices</Placeholder>
        ) : (
          <table>
            <thead>
              <tr>
                <th>Device</th>
                <th>Role</th>
                <th>Verified</th>
                <th>Added by</th>
                <th>Last seen</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.id}>
                  <td>
                    {deviceName(d)}
                    {d.id === list.self && <span class="muted"> (this device)</span>}
                  </td>
                  <td>{d.role === "owner" ? "Owner" : "Watch"}</td>
                  <td>{d.pending ? "no" : "yes"}</td>
                  <td>{who(d.addedBy, devices)}</td>
                  <td>{d.connected ? "now" : when(d.lastSeen)}</td>
                  <td class="devices-actions">
                    <Button small onClick={() => ask({ kind: "code", device: d })}>
                      Safety code
                    </Button>
                    {owner && (
                      <>
                        <Button small onClick={() => ask({ kind: "rename", device: d, name: deviceName(d) })}>
                          Rename
                        </Button>
                        <Button small variant="danger" onClick={() => ask({ kind: "revoke", device: d })}>
                          Revoke
                        </Button>
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </Dialog>
  );
}

/** The notices of section 6.5, and the way to the list. */
export function DevicesButton() {
  const app = useApp();
  const { conn } = useAppState();
  const [open, setOpen] = useState(false);
  const [notices, setNotices] = useState<{ all: DeviceNotice[]; devices: Device[] }>({ all: [], devices: [] });
  useEffect(() => {
    const load = () =>
      void app.transport.call("devices.list", {}).then(
        (r) => setNotices({ all: unseen(r.notices ?? [], localStorage), devices: r.devices ?? [] }),
        () => {}, // a host without remote has no list
      );
    load();
    return app.transport.on("device.changed", load);
  }, [conn.status]);
  const first = notices.all[0];
  return (
    <>
      {first && (
        <span class="status-item is-waiting" role="status">
          {noticeText(first, notices.devices)}{" "}
          <Button
            variant="link"
            onClick={() => {
              dismiss(first.id, localStorage);
              setNotices({ ...notices, all: notices.all.slice(1) });
            }}
          >
            Dismiss
          </Button>
        </span>
      )}
      <button type="button" class="status-item" onClick={() => setOpen(true)}>
        Devices
      </button>
      {open && <Devices onClose={() => setOpen(false)} />}
    </>
  );
}
