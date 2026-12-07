// set-about: the help link, the version and the host's log.
import { useEffect, useState } from "preact/hooks";
import type { HostStatus } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { readAll } from "../net/transport.ts";
import { Row } from "./Row.tsx";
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
      <Row label="Help" help={status && `Flockdeck ${status.version} on ${app.machine}, ${status.os} ${status.arch}`}>
        <kbd>F1</kbd>
        <a class="btn btn-small" href={docs} target="_blank" rel="noreferrer">
          Open help
        </a>
      </Row>
      <Row label="Error log">
        <Button small onClick={() => app.open({ kind: "log" })}>
          Open
        </Button>
        <Button small onClick={download}>
          Download
        </Button>
      </Row>
      {typeof lines === "object" && lines.length > 0 ? (
        <pre class="log-tail">{lines.slice(-8).join("\n")}</pre>
      ) : (
        <p class="muted">{lines === undefined ? "Loading..." : typeof lines === "string" ? lines : "No errors"}</p>
      )}
      <h3>Install elsewhere</h3>
      <table class="table">
        <thead>
          <tr>
            <th>Where</th>
            <th>How</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td>macOS, Linux</td>
            <td>install script or package</td>
          </tr>
          <tr>
            <td>Windows</td>
            <td>installer</td>
          </tr>
          <tr>
            <td>Containers</td>
            <td>Docker image, Helm chart</td>
          </tr>
        </tbody>
      </table>
      <p>
        <a href={docs + "/install"} target="_blank" rel="noreferrer">
          Install Flockdeck on another machine
        </a>
      </p>
    </>
  );
}
