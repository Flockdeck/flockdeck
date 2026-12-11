// The device list: read, rename, verify, change roles, revoke and pair. The
// dialogs are shared with the phone companion's More tab.
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Device } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { Banner, Button, Dialog, Input, Placeholder, ErrorText, Switch } from "../controls/index.ts";
import { ago } from "../sessions/model.ts";
import { SafetyCode } from "./Code.tsx";
import { Grant, type GrantAsk } from "./Grant.tsx";
import { cascade, compareThenOwner, deviceName, dismiss, emailPairingAtComputer, emailPairingText, noticeText, ownerAtComputer, ownerOnly, unseen, who } from "./model.ts";
import { RemoteContext } from "./Remote.tsx";

export type Asked =
  | { kind: "revoke"; device: Device }
  | { kind: "rename"; device: Device; name: string }
  | { kind: "code"; device: Device }
  | { kind: "lower"; device: Device }
  | GrantAsk;

export const when = (at: string | undefined) => (at ? new Date(at).toLocaleString() : "never");

export function useDevices() {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const { value: list, error, again: load } = useLoad(() => app.transport.call("devices.list", {}), [], {
    follow: (again) => [app.transport.on("device.changed", again)],
  });
  const [after, setAfter] = useState<{ warning: string; others: Device[] }>();
  const owner = conn.status === "connected" && conn.hello.role === "owner";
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
          {owner && (
            <Button small onClick={() => onRevoke(d)}>
              Revoke
            </Button>
          )}
        </div>
      ))}
    </Banner>
  );
}

/**
 * While the pairing link is shown, a device that opens it appears in the list
 * waiting to be verified (the host says device.changed), and the dialog moves
 * on to checking its safety code.
 */
function useVerifyWhenPaired(asked: Asked, devs: Devs, onAsk: (a: Asked) => void): void {
  const before = useRef<Set<string> | undefined>(undefined);
  const linking = asked.kind === "link";
  useEffect(() => {
    if (!linking || !devs.list) return;
    const waiting = devs.devices.filter((d) => d.pending);
    if (!before.current) {
      before.current = new Set(waiting.map((d) => d.id));
      return;
    }
    const paired = waiting.find((d) => !before.current!.has(d.id));
    if (paired) onAsk({ kind: "verify", device: paired });
  }, [linking, devs.list]);
}

/** The one dialog asked for. The keys give each its own mount, so each takes and returns focus. */
export function DeviceDialog({ asked, devs, onAsk }: { asked: Asked; devs: Devs; onAsk: (a: Asked | undefined) => void }) {
  const app = useApp();
  const action = useAction();
  const { busy, error } = action;
  const cancel = () => onAsk(undefined);

  const run = (act: () => Promise<void>) =>
    action.run(async () => {
      await act();
      cancel();
      await devs.load();
    });
  const failed = error && <ErrorText>{error}</ErrorText>;
  useVerifyWhenPaired(asked, devs, onAsk);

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
  const remote = useContext(RemoteContext) !== undefined;
  const byEmail = d.needsCode && d.role !== "owner";
  return (
    <>
      {d.pending ? (
        <Button small variant="primary" onClick={() => onAsk({ kind: "verify", device: d })}>
          Verify
        </Button>
      ) : (
        <Button
          small
          disabledReason={byEmail && remote ? ownerAtComputer : undefined}
          onClick={() => onAsk({ kind: d.role === "owner" ? "lower" : "owner", device: d })}
        >
          {d.role === "owner" ? "Make watch only" : byEmail ? compareThenOwner : "Make owner"}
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
  useAppPick("conn");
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
      {list && <EmailPairing on={list.emailPairing} owner={owner} onChanged={() => void devs.load()} />}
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

/**
 * "Allow pairing by email" (channel.md 5.7). An Owner turns it off from
 * anywhere; it is turned on only at the computer, which the host checks too.
 */
function EmailPairing({ on, owner, onChanged }: { on: boolean; owner: boolean; onChanged: () => void }) {
  const app = useApp();
  const remote = useContext(RemoteContext) !== undefined;
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const set = (to: boolean) => {
    setSaving(true);
    setError(undefined);
    app.transport.call("devices.setEmailPairing", { on: to }).then(
      () => (setSaving(false), onChanged()),
      (e: Error) => (setSaving(false), setError(e.message)),
    );
  };
  const reason = !owner ? ownerOnly : remote && !on ? emailPairingAtComputer : undefined;
  return (
    <div class="devices-email">
      <Switch label="Allow pairing by email" checked={on} saving={saving} disabledReason={reason} onChange={set} />
      <span class="muted">{emailPairingText(on, app.machine)}</span>
      {error && <ErrorText>{error}</ErrorText>}
    </div>
  );
}

/** The notices of ide/docs/channel.md section 6.5, and the way to the list. */
export function DevicesButton() {
  const app = useApp();
  const [open, setOpen] = useState(false);
  // A host without remote has no list, so a failed read shows nothing.
  const read = useLoad(
    () => app.transport.call("devices.list", {}).then((r) => ({ all: unseen(r.notices ?? [], app.storage), devices: r.devices ?? [] })),
    [],
    { follow: (again) => [app.transport.on("device.changed", again)] },
  );
  const notices = read.value ?? { all: [], devices: [] };
  const first = notices.all[0];
  return (
    <>
      {first && (
        <span class="status-item is-waiting" role="status">
          {noticeText(first, notices.devices)}{" "}
          <Button
            variant="link"
            onClick={() => {
              dismiss(first.id, app.storage);
              read.set({ ...notices, all: notices.all.slice(1) });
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
