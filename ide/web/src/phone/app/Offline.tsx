import { useContext, useRef } from "preact/hooks";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { retryHelps, unreachableText } from "../../devices/model.ts";
import { ForgetMachine, RemoteContext } from "../../devices/Remote.tsx";

/** A remote window can always go back to its machines, whatever this one does. */
function Elsewhere() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  if (!remote) return null;
  return (
    <>
      <Button onClick={() => remote.leave()}>Choose another machine</Button>
      <ForgetMachine machine={app.machine} trouble={remote.trouble} forget={remote.forget} />
    </>
  );
}

export function Connecting() {
  const app = useApp();
  useAppPick("conn");
  return (
    <div class="phone-page" role="status">
      <b>Connecting to {app.machine}...</b>
      <Elsewhere />
    </div>
  );
}

/**
 * The machine cannot be reached. over: the page had connected, so this is a
 * band above the screen it was on, which stays, rather than a page of its own.
 */
export function Unreachable({ over }: { over?: boolean }) {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const trouble = useContext(RemoteContext)?.trouble;
  const seen = useRef<Date | undefined>(undefined);
  if (conn.status === "disconnected") seen.current = conn.lastSeen;
  const trying = conn.status === "connecting";
  const [title, text] = unreachableText(app.machine, seen.current, trouble);
  return (
    <div class={over ? "phone-lost is-over" : "phone-page phone-lost"} role="alert">
      <h2>{title}</h2>
      <p class="muted">{over ? `${text} What is on screen is as it was when the connection dropped.` : text}</p>
      {trouble === "version" && (
        <Button variant="primary" onClick={() => location.reload()}>
          Reload
        </Button>
      )}
      {retryHelps(trouble) && (
        <Button variant="primary" busyLabel={trying ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
          Retry
        </Button>
      )}
      <Elsewhere />
    </div>
  );
}
