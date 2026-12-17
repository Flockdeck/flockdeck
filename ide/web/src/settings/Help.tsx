// The help link, the version and the host's log.
import { useEffect, useState } from "preact/hooks";
import type { HostStatus } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { readAll } from "../net/transport.ts";
import { Row } from "./Row.tsx";
import { saveFile } from "./download.ts";
import { CheckComputer } from "./Doctor.tsx";
import { errorText } from "../app/errors.ts";

export const docs = "https://docs.flockdeck.ai";

/** The host's log, read when shown: at once, or with later when asked for. */
function useLog(later = false) {
  const app = useApp();
  const [lines, setLines] = useState<string[] | string>();
  const load = () =>
    void app.transport.call("host.logs", {}).then(
      (r) => setLines(r.lines),
      (e: unknown) => setLines(errorText(e, app.machine)),
    );
  useEffect(() => void (later || load()), []);
  return { lines, load };
}

/** The log's lines as a block, or what stands for them. */
function LogLines({ lines, last }: { lines: string[] | string | undefined; last?: number }) {
  if (typeof lines === "object" && lines.length > 0) return <pre class={last ? "log-tail" : undefined} tabIndex={last ? undefined : 0}>{(last ? lines.slice(-last) : lines).join("\n")}</pre>;
  return <Placeholder>{lines === undefined ? "Loading..." : typeof lines === "string" ? lines : "The log is empty"}</Placeholder>;
}

export function LogTab() {
  const app = useApp();
  useAppPick("conn");
  const { lines, load } = useLog();
  return (
    <div class="log-view">
      <div class="log-head">
        <span class="muted">host.log on {app.machine}, read only</span>
        <Button small onClick={load}>
          Reload
        </Button>
      </div>
      <LogLines lines={lines} />
    </div>
  );
}

export function Help() {
  const app = useApp();
  useAppPick("conn");
  // The log's last lines are for whoever asks: most never need them.
  const { lines, load } = useLog(true);
  const [status, setStatus] = useState<HostStatus>();
  useEffect(() => void app.transport.call("host.status", {}).then(setStatus, () => {}), []);
  const version = status && `Flockdeck ${status.version}, ${status.os} ${status.arch}`;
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
      <Row label="What's new" help="The release notes of the version this machine runs">
        <Button small onClick={() => app.showWhatsNew()}>
          Open
        </Button>
      </Row>
      <Row label="Flockdeck log" help="Tokens and keys are hidden in it as it is written. It still names your projects and files, so look it over before you share it.">
        <Button small onClick={() => app.open({ kind: "log" })}>
          Open
        </Button>
        <Button small onClick={download}>
          Download
        </Button>
      </Row>
      <details class="log-last" onToggle={(e) => e.currentTarget.open && lines === undefined && load()}>
        <summary>Last lines of the Flockdeck log</summary>
        <LogLines lines={lines} last={8} />
      </details>
      <CheckComputer version={version} />
      <p>
        <a href={docs + "/install"} target="_blank" rel="noreferrer">
          Install Flockdeck on another machine
        </a>
      </p>
    </>
  );
}
