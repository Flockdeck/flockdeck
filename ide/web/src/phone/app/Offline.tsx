import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/Button.tsx";
import { retryHelps, unreachableText } from "../../devices/trouble.ts";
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

/** How long a first connection takes before the page says more, in milliseconds. */
export const slowMs = 10_000;

/** slow: how long before it says more, slowMs unless given. */
export function Connecting({ slow: after = slowMs }: { slow?: number }) {
  const app = useApp();
  useAppPick("conn");
  // A first connection over the relay can take a while; past slowMs the page
  // says what to check and offers to try again now.
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setSlow(true), after);
    return () => clearTimeout(t);
  }, []);
  return (
    <div class="phone-page" role="status">
      <b>Connecting to {app.machine}...</b>
      {slow && <p class="muted">This is taking longer than usual. Check that Flockdeck is running on {app.machine} and that it is online.</p>}
      {slow && <Button onClick={() => app.transport.retryNow()}>Try again</Button>}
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
    <div class={over ? "phone-lost is-over" : "phone-page phone-lost"}>
      {/* The buttons are outside the alert: Try again turns busy at each retry, which would say it all again. */}
      <div role="alert">
        <h2>{title}</h2>
        <p class="muted">{over ? `${text} What is on screen is as it was when the connection dropped.` : text}</p>
      </div>
      {trouble === "version" && (
        <Button variant="primary" onClick={() => location.reload()}>
          Reload
        </Button>
      )}
      {retryHelps(trouble) && (
        <Button variant="primary" busyLabel={trying ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
          Try again
        </Button>
      )}
      <Elsewhere />
    </div>
  );
}
