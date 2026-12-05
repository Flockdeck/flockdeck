// set-about: the help link, the version and the host's log.
import { useEffect, useState } from "preact/hooks";
import type { HostStatus } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { readAll } from "../net/transport.ts";
import { saveFile } from "./download.ts";

export const docs = "https://docs.flockdeck.ai";

function useLog() {
  const app = useApp();
  const [lines, setLines] = useState<string[] | string>();
  const load = () =>
    void app.transport.call("host.logs", {}).then(
      (r) => setLines(r.lines),
      (e: Error) => setLines(e.message),
    );
  useEffect(load, []);
  return { lines, load };
}

export function LogTab() {
  const app = useApp();
  const { lines, load } = useLog();
  return (
    <div class="log-view">
      <div class="log-head">
        <span class="muted">host.log on {app.machine}, read only</span>
        <Button small onClick={load}>
          Reload
        </Button>
      </div>
      {typeof lines === "object" && lines.length > 0 ? (
        <pre tabIndex={0}>{lines.join("\n")}</pre>
      ) : (
        <Placeholder>{lines === undefined ? "Loading..." : typeof lines === "string" ? lines : "No errors"}</Placeholder>
      )}
    </div>
  );
}

export function Help() {
  const app = useApp();
  const { lines } = useLog();
  const [status, setStatus] = useState<HostStatus>();
  useEffect(() => void app.transport.call("host.status", {}).then(setStatus, () => {}), []);
  const download = () =>
    void app.attempt(async () => {
      const { stream } = await app.transport.call("host.logsDownload", {});
      saveFile("flockdeck-host.log", await readAll(app.transport.stream(stream)));
    });
  return (
    <>
      <h3>Help</h3>
      <p>
        <a href={docs} target="_blank" rel="noreferrer">
          Open help
        </a>{" "}
        <span class="muted">F1 shows the keys.</span>
      </p>
      {status && (
        <p class="muted">
          Flockdeck {status.version} on {app.machine}, {status.os} {status.arch}
        </p>
      )}
      <h3>Error log</h3>
      <div class="settings-actions">
        <Button onClick={() => app.open({ kind: "log" })}>Open</Button>
        <Button onClick={download}>Download</Button>
      </div>
      {typeof lines === "object" && lines.length > 0 ? (
        <pre class="log-tail">{lines.slice(-8).join("\n")}</pre>
      ) : (
        <p class="muted">{lines === undefined ? "Loading..." : typeof lines === "string" ? lines : "No errors"}</p>
      )}
      <h3>Install elsewhere</h3>
      <p>
        <a href={docs + "/install"} target="_blank" rel="noreferrer">
          Install Flockdeck on another machine
        </a>
      </p>
    </>
  );
}
