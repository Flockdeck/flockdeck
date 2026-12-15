// Who did what to the devices of this machine, and a copy of it.
import { Loading } from "../app/bits.tsx";
import { useState } from "preact/hooks";
import type { AuditEntry } from "../../../proto/ts/proto.ts";
import { Button, Options, Placeholder } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { DeviceDialog, useDevices, type Asked } from "../devices/Devices.tsx";
import { deviceName, who, ownerOnly } from "../devices/model.ts";
import { saveToBrowser } from "../files/download.ts";
import { readAll } from "../net/transport.ts";
import { actions, matches, revocable, whatText, whenText } from "./audit.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

export function AuditLog() {
  const app = useApp();
  useAppPick("conn");
  const devs = useDevices();
  const { devices, owner } = devs;
  const [asked, setAsked] = useState<Asked>();
  const [filter, setFilter] = useState("");
  const [action, setAction] = useState("");
  // A revoke adds an entry, so the log is read again as a device dialog opens and closes.
  const audit = useLoad(
    () => app.transport.call("devices.audit", { action: action || undefined, limit: 200 }).then((r) => r.entries),
    [action, asked],
    { skip: app.watchOnly },
  );

  const { value: entries, error } = audit;
  if (app.watchOnly) return <p class="muted">{ownerOnly}.</p>;

  const download = () =>
    void app.attempt(async () => {
      const r = await app.transport.call("devices.auditDownload", {});
      saveToBrowser("audit.jsonl", await readAll(app.transport.stream(r.stream)));
    });
  const actor = (e: AuditEntry) => (e.deviceId === "shell" ? `${app.machine} shell` : e.deviceId ? who(e.deviceId, devices) : "");
  const shown = entries?.filter((e) => matches(e, actor(e), filter));

  return (
    <>
      <div class="audit-bar">
        <input class="input" aria-label="Filter" placeholder="Filter" value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
        <select class="input" aria-label="Events" value={action} onInput={(e) => setAction(e.currentTarget.value)}>
          <Options options={actions} value={action} />
        </select>
        <Button onClick={download}>Download</Button>
      </div>
      <ReadFailed load={audit} />
      {!shown ? (
        !error && <Loading text="Loading..." load={audit} />
      ) : shown.length === 0 ? (
        <Placeholder action={entries!.length === 0 && !action ? undefined : { label: "Clear filters", run: () => (setFilter(""), setAction("")) }}>
          {entries!.length === 0 && !action ? "Nothing logged yet." : "No events match."}
        </Placeholder>
      ) : (
        <table class="table audit">
          <thead>
            <tr>
              <th>Time</th>
              <th>Who</th>
              <th>What</th>
              <th>
                <span class="sr">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((e, i) => (
              <tr key={e.time + i}>
                <td title={new Date(e.time).toLocaleString()}>{whenText(e.time)}</td>
                <td>{actor(e)}</td>
                <td>{whatText(e)}</td>
                <td class="table-actions">
                  {owner && revocable(e, devices, deviceName) && (
                    <Button small onClick={() => setAsked({ kind: "revoke", device: revocable(e, devices, deviceName)! })}>
                      Revoke...
                    </Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {asked && <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />}
    </>
  );
}
