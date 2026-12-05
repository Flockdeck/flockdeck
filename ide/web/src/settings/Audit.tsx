// set-audit. The host keeps the log; this window only reads it.
import { useEffect, useState } from "preact/hooks";
import type { AuditEntry } from "../../../proto/ts/proto.ts";
import { Button, Placeholder, Select } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { DeviceDialog, useDevices, type Asked } from "../devices/Devices.tsx";
import { who } from "../devices/model.ts";
import { readAll } from "../net/transport.ts";
import { actionName, actions, auditText, auditTime } from "./auditText.ts";
import { saveFile } from "./download.ts";

export function Audit() {
  const app = useApp();
  const { conn } = useAppState();
  const devs = useDevices();
  const { devices, owner } = devs;
  const [action, setAction] = useState("");
  const [find, setFind] = useState("");
  const [entries, setEntries] = useState<AuditEntry[]>();
  const [error, setError] = useState<string>();
  const [asked, setAsked] = useState<Asked>();

  useEffect(() => {
    if (conn.status !== "connected") return;
    setError(undefined);
    app.transport.call("devices.audit", { action: action || undefined }).then(
      (r) => setEntries(r.entries),
      (e: Error) => setError(e.message),
    );
  }, [conn.status, action, asked]);

  const download = () =>
    void app.attempt(async () => {
      const { stream } = await app.transport.call("devices.auditDownload", {});
      saveFile("flockdeck-audit.jsonl", await readAll(app.transport.stream(stream)));
    });
  // Newest first.
  const lines = [...(entries ?? [])]
    .sort((a, b) => b.time.localeCompare(a.time))
    .filter((e) => `${e.deviceId ? who(e.deviceId, devices) : "relay"} ${auditText(e, devices)}`.toLowerCase().includes(find.toLowerCase()));

  return (
    <>
      <div class="audit-head">
        <input class="input" type="search" aria-label="Filter" placeholder="Filter" value={find} onInput={(e) => setFind(e.currentTarget.value)} />
        <Select
          label="Events"
          value={action}
          options={[{ value: "", label: "All events" }, ...actions.map((a) => ({ value: a, label: actionName(a) }))]}
          onInput={setAction}
        />
        <Button onClick={download}>Download</Button>
      </div>
      {error && <p class="field-error">{error}</p>}
      {!entries && !error && <Placeholder>Loading...</Placeholder>}
      {entries?.length === 0 && <Placeholder>Nothing logged yet</Placeholder>}
      {lines.length > 0 && (
        <table class="table">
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
            {lines.map((e, i) => {
              // A grant can be taken back while the device is still listed.
              const device = (e.action === "role" || e.action === "verify") && e.outcome === "ok" ? devices.find((d) => d.id === e.target) : undefined;
              return (
                <tr key={e.time + i}>
                  <td>{auditTime(e.time)}</td>
                  <td>{e.deviceId ? who(e.deviceId, devices) : "relay"}</td>
                  <td>{auditText(e, devices)}</td>
                  <td class="table-actions">
                    {device && owner && (
                      <Button small onClick={() => setAsked({ kind: "revoke", device })}>
                        Revoke
                      </Button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      {asked && <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />}
    </>
  );
}
