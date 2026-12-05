// set-audit: who did what to the devices of this machine, and a copy of it.
import { useEffect, useState } from "preact/hooks";
import type { AuditEntry, Device } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { who } from "../devices/model.ts";
import { saveToBrowser } from "../files/download.ts";
import { readAll } from "../net/transport.ts";
import { actions, matches, whatText, whenText } from "./audit.ts";

export function AuditLog() {
  const app = useApp();
  const { conn } = useAppState();
  const [entries, setEntries] = useState<AuditEntry[]>();
  const [devices, setDevices] = useState<Device[]>([]);
  const [error, setError] = useState<string>();
  const [filter, setFilter] = useState("");
  const [action, setAction] = useState("");

  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    app.transport.call("devices.audit", { action: action || undefined, limit: 200 }).then(
      (r) => (setEntries(r.entries), setError(undefined)),
      (e: Error) => setError(e.message),
    );
    app.transport.call("devices.list", {}).then(
      (r) => setDevices(r.devices ?? []),
      () => {},
    );
  }, [conn.status, action]);

  if (app.watchOnly) return <p class="muted">This device can only watch.</p>;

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
          {actions.map((a) => (
            <option key={a.value} value={a.value}>
              {a.label}
            </option>
          ))}
        </select>
        <Button onClick={download}>Download</Button>
      </div>
      {error && <div class="field-error">{error}</div>}
      {!shown ? (
        !error && <Placeholder>Loading...</Placeholder>
      ) : shown.length === 0 ? (
        <Placeholder>No events</Placeholder>
      ) : (
        <table class="table audit">
          <thead>
            <tr>
              <th>Time</th>
              <th>Who</th>
              <th>What</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((e, i) => (
              <tr key={e.time + i}>
                <td title={new Date(e.time).toLocaleString()}>{whenText(e.time)}</td>
                <td>{actor(e)}</td>
                <td>{whatText(e)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  );
}
