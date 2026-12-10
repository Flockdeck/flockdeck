// The device list: read, rename, verify, change roles, revoke and pair. The
// dialogs are shared with the phone companion's More tab.
import { useEffect, useState } from "preact/hooks";
import type { Device, DeviceList, DeviceNotice } from "../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { Banner, Button, Dialog, Input, Placeholder, ErrorText } from "../controls/index.ts";
import { ago } from "../sessions/model.ts";
import { SafetyCode } from "./Code.tsx";
import { Grant, type GrantAsk } from "./Grant.tsx";
import { cascade, deviceName, dismiss, noticeText, readDevices, unseen, who } from "./model.ts";

export type Asked =
  | { kind: "revoke"; device: Device }
  | { kind: "rename"; device: Device; name: string }
  | { kind: "code"; device: Device }
  | { kind: "lower"; device: Device }
  | GrantAsk;

export const when = (at: string | undefined) => (at ? new Date(at).toLocaleString() : "never");

export function useDevices() {
  const app = useApp();
  const { conn } = useAppState();
  const [list, setList] = useState<DeviceList>();
  const [error, setError] = useState<string>();
  const [after, setAfter] = useState<{ warning: string; others: Device[] }>();
  const owner = conn.status === "connected" && conn.hello.role === "owner";
  const load = () => readDevices(app.transport, setList, setError);
  useEffect(() => {
    // Asked while away it only fails; the list is read again on reconnect.
    if (conn.status !== "connected") return;
    void load();
    return app.transport.on("device.changed", () => void load());
  }, [conn.status]);
  const revoked = (r: { removed: Device[]; others?: Device[]; warning: string; notSaved?: boolean }) => {
    const gone = new Set(r.removed.map((d) => d.id));
    const warning = r.notSaved ? `${r.warning} The list could not be saved: these devices return if the machine restarts.` : r.warning;
    setAfter((was) => ({
      warning,
      others: [...(was?.others ?? []), ...(r.others ?? [])].filter((d, i, all) => !gone.has(d.id) && all.findIndex((x) => x.id === d.id) === i),
    }));
  };
  return { list, devices: list?.devices ?? [], error, after, owner, load, revoked };
}

type Devs = ReturnType<typeof useDevices>;

/** What the last revoke could not undo, and what else it offers to remove. */
export function AfterRevoke({ devs, onRevoke }: { devs: Devs; onRevoke: (d: Device) => void }) {
  const { after, owner } = devs;
  if (!after) return null;
  return (
    <Banner tone="warning" title={after.warning}>
      {after.others.length > 0 && <div>These were added, verified or raised since then and are still listed:</div>}
      {after.others.map((d) => (
        <div key={d.id}>
          {deviceName(d)}{" "}
          <Button small disabledReason={owner ? undefined : "This device can only watch"} onClick={() => onRevoke(d)}>
            Revoke
          </Button>
        </div>
      ))}
    </Banner>
  );
}

/** The one dialog asked for. The keys give each its own mount, so each takes and returns focus. */
export function DeviceDialog({ asked, devs, onAsk }: { asked: Asked; devs: Devs; onAsk: (a: Asked | undefined) => void }) {
  const app = useApp();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const cancel = () => onAsk(undefined);

  const run = async (act: () => Promise<void>) => {
    setBusy(true);
    setError(undefined);
    try {
      await act();
      cancel();
      await devs.load();
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  };
  const failed = error && (
    <ErrorText>
      {error}
    </ErrorText>
  );

  if (asked.kind === "link" || asked.kind === "owner" || asked.kind === "verify") {
    return <Grant key={asked.kind} ask={asked} onClose={() => (cancel(), void devs.load())} />;
  }
  const d = asked.device;

  if (asked.kind === "revoke") {
    const also = cascade(devs.devices, d.id);
    const self = d.id === devs.list?.self || also.some((x) => x.id === devs.list?.self);
    const revoke = () => run(async () => devs.revoked(await app.transport.call("devices.revoke", { id: d.id })));
    return (
      <Dialog
        key="revoke"
        title={`Revoke "${deviceName(d)}"?`}
        onCancel={cancel}
        actions={
          <>
            <Button variant="danger" busyLabel={busy ? "Revoking..." : undefined} onClick={() => void revoke()}>
              Revoke
            </Button>
            <Button initialFocus onClick={cancel}>
              Cancel
            </Button>
          </>
        }
      >
        <div>It disconnects at once.{also.length > 0 && " These devices it added are revoked too:"}</div>
        {also.map((x) => (
          <b key={x.id}>{deviceName(x)}</b>
        ))}
        {self && <div>You will lose this connection.</div>}
        {failed}
      </Dialog>
    );
  }

  if (asked.kind === "lower") {
    const lower = () => run(async () => void (await app.transport.call("devices.setRole", { id: d.id, role: "watch" })));
    return (
      <Dialog
        key="lower"
        title={`Make "${deviceName(d)}" watch only?`}
        onCancel={cancel}
        actions={
          <>
            <Button variant="danger" busyLabel={busy ? "Changing..." : undefined} onClick={() => void lower()}>
              Make watch only
            </Button>
            <Button initialFocus onClick={cancel}>
              Cancel
            </Button>
          </>
        }
      >
        <div>It disconnects and reconnects as watch only.</div>
        {d.id === devs.list?.self && <div>This is the device you are using.</div>}
        {failed}
      </Dialog>
    );
  }

  if (asked.kind === "rename") {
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
            <Button variant="primary" disabledReason={name ? undefined : "Enter a name"} busyLabel={busy ? "Renaming..." : undefined} onClick={save}>
              Rename
            </Button>
            <Button onClick={cancel}>Cancel</Button>
          </>
        }
      >
        <form onSubmit={(e) => (e.preventDefault(), save())}>
          <Input label="Name" value={asked.name} onInput={(v) => onAsk({ ...asked, name: v })} error={error} />
        </form>
      </Dialog>
    );
  }

  return (
    <Dialog key="code" title={`Safety code for ${deviceName(d)}`} onCancel={cancel} actions={<Button onClick={cancel}>Close</Button>}>
      <SafetyCode code={d.safetyCode} />
    </Dialog>
  );
}

/** What an Owner may do with one device. */
export function DeviceActions({ device: d, onAsk }: { device: Device; onAsk: (a: Asked) => void }) {
  return (
    <>
      {d.pending ? (
        <Button small variant="primary" onClick={() => onAsk({ kind: "verify", device: d })}>
          Verify
        </Button>
      ) : (
        <Button small onClick={() => onAsk({ kind: d.role === "owner" ? "lower" : "owner", device: d })}>
          {d.role === "owner" ? "Make watch only" : "Make owner"}
        </Button>
      )}
      <Button small onClick={() => onAsk({ kind: "rename", device: d, name: deviceName(d) })}>
        Rename
      </Button>
      <Button small variant="danger" onClick={() => onAsk({ kind: "revoke", device: d })}>
        Revoke
      </Button>
    </>
  );
}

export function Devices({ onClose }: { onClose: () => void }) {
  const devs = useDevices();
  const [asked, setAsked] = useState<Asked>();

  if (asked) return <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />;

  return (
    <Dialog key="list" title="Devices" onCancel={onClose} actions={<Button onClick={onClose}>Close</Button>}>
      <DeviceTable devs={devs} onAsk={setAsked} />
    </Dialog>
  );
}

/** The Devices page of settings: the same list, in the page. */
export function DevicesPage() {
  const devs = useDevices();
  const [asked, setAsked] = useState<Asked>();
  return (
    <>
      <DeviceTable devs={devs} onAsk={setAsked} />
      {asked && <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />}
    </>
  );
}

function DeviceTable({ devs, onAsk }: { devs: Devs; onAsk: (a: Asked) => void }) {
  const app = useApp();
  const { list, devices, error, owner } = devs;
  return (
    <div class="devices">
      <div class="actions">
        {owner && (
          <Button variant="primary" onClick={() => onAsk({ kind: "link" })}>
            Pair a device
          </Button>
        )}
        <span class="muted">
          {owner ? "Shows a one-time link. " : ""}You can also run <code>flockdeck remote pair</code> on {app.machine}.
        </span>
      </div>
      {error && <Banner tone="error" title={error} />}
      <AfterRevoke devs={devs} onRevoke={(device) => onAsk({ kind: "revoke", device })} />
      {!list ? (
        !error && <Placeholder>Loading...</Placeholder>
      ) : devices.length === 0 ? (
        <Placeholder>
          No paired devices. Run <code>flockdeck remote pair</code> on this computer.
        </Placeholder>
      ) : (
        <table class="table">
          <thead>
            <tr>
              <th>Device</th>
              <th>Role</th>
              <th>Verified</th>
              <th>Added by</th>
              <th>Last seen</th>
              <th>
                <span class="sr">Actions</span>
              </th>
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
                <td>
                  {d.pending ? (
                    <span class="is-waiting">no</span>
                  ) : (
                    <>
                      <span class="dot dot-finished" aria-hidden="true" /> yes
                    </>
                  )}
                </td>
                <td>{who(d.addedBy, devices)}</td>
                <td title={when(d.lastSeen)}>{d.connected ? "now" : d.lastSeen ? ago(d.lastSeen) : "never"}</td>
                <td class="devices-actions">
                  <Button small onClick={() => onAsk({ kind: "code", device: d })}>
                    Safety code
                  </Button>
                  {owner && <DeviceActions device={d} onAsk={onAsk} />}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {owner && devices.length > 0 && <p class="muted">Verifying a device or making it an owner asks you to confirm.</p>}
    </div>
  );
}

/** The notices of ide/docs/channel.md section 6.5, and the way to the list. */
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
