// "Push to devices": this device's switch, and what each
// subscribed device is told about.
import { useContext, useState } from "preact/hooks";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { Button, Status, Switch } from "../controls/index.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { hostHas } from "../app/hostcaps.ts";
import { noPushText, pushBrowser, pushHere, pushPlace, unsubscribe } from "./push.ts";
import { pushOn } from "./usePush.ts";
/** Why there is no push: remote access is off, or its relay has none. */
export const pushNeedsText = "Push needs remote access, through a relay that supports it.";

const columns = [
  ["waiting", "Waiting"],
  ["finished", "Finished"],
  ["helpers", "Helper done"],
  ["error", "Error"],
  ["limited", "Out of Claude usage"],
] as const;

export function PushDevices() {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const loaded = useLoad(() => app.transport.call("push.status", {}), []);
  const action = useAction();
  const busy = !!action.busy;
  const [note, setNote] = useState<string>();
  const owner = conn.status === "connected" && conn.hello.role === "owner";

  // A host without push answers with an error, and the section stays away.
  const status = loaded.error ? undefined : loaded.value;
  if (!status) return null;

  const mine = status.devices.some((d) => d.id === status.self);
  // Only a remote window is a device of the machine's, and it keeps a subscription for each machine.
  const machine = useContext(RemoteContext)?.machineId;
  const browser = machine ? pushBrowser() : undefined;
  // The switches show the host's state, so it is read again before they move.
  const run = async (act: () => Promise<unknown>, done?: string) => {
    setNote(undefined);
    if (await action.run(() => act().finally(loaded.again))) setNote(done);
  };
  const said = action.error ?? note;
  const here = (on: boolean) =>
    run(async () => {
      if (!on) {
        // The host stops first. A browser that cannot push has no
        // subscription of its own to remove, but the host may still hold one
        // for this device.
        await app.transport.call("push.unsubscribe", {});
        if (browser) await unsubscribe(browser, machine!, app.storage);
        return;
      }
      if (!browser || !machine) return;
      await pushHere(browser, pushOn(app), status.key, machine, app.storage);
    });

  // An older host has no limited sessions to push.
  const shown = columns.filter(([k]) => k !== "limited" || hostHas(app, "limits"));
  return (
    <>
      <h3>Push to devices</h3>
      {status.self && (
        <Switch
          label="Push to this device"
          byDefault={false}
          hint="A notification here when a session needs you, even with this page closed."
          checked={mine}
          saving={busy}
          disabled={!mine && (!status.key || !browser)}
          onChange={(v) => void here(v)}
        />
      )}
      {status.self && !browser && <p class="muted">{noPushText(pushPlace())}</p>}
      {!status.key && (
        <p class="muted">
          {pushNeedsText}
          {/* A remote device is connected through the relay, so remote access is on there already. */}
          {!machine && (
            <>
              {" "}
              <Button variant="link" onClick={() => app.openSettings("remote")}>
                Remote and account
              </Button>
            </>
          )}
        </p>
      )}
      {status.devices.length > 0 && (
        <table class="push-devices">
          <thead>
            <tr>
              <th>Device</th>
              {shown.map(([, label]) => (
                <th key={label}>{label}</th>
              ))}
              <th />
            </tr>
          </thead>
          <tbody>
            {status.devices.map((d) => {
              const may = owner || d.id === status.self;
              return (
                <tr key={d.id}>
                  <td>{d.name}</td>
                  {shown.map(([k, label]) => (
                    <td key={k}>
                      <Switch
                        label={`${label} on ${d.name}`}
                        hideLabel
                        checked={!!d.kinds[k]}
                        disabled={!may || busy}
                        onChange={(v) => void run(() => app.transport.call("push.set", { id: d.id, kinds: { ...d.kinds, [k]: v } }))}
                      />
                    </td>
                  ))}
                  <td>
                    {may && (
                      <Button small onClick={() => void run(() => app.transport.call("push.test", { id: d.id }), "Test sent.")}>
                        Send test
                      </Button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <Status text={said} />
      <p class="muted">A push says only that something needs you. It carries no project, command or session text.</p>
    </>
  );
}
