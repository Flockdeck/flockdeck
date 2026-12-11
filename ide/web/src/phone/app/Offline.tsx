import { useContext, useRef } from "preact/hooks";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { RemoteContext } from "../../devices/Remote.tsx";
import { clock } from "../../app/time.ts";

const lastSeenLine = (seen: Date | undefined) =>
  (seen ? `Last seen ${clock(seen)}. ` : "") +
  "Check that it is on and online.";

/** The title and line of the unreachable screen. refused: the machine turned
 * this device away, which is what a revoked device sees, so saying the machine
 * may be off would send its user looking in the wrong place. */
export function unreachableText(machine: string, seen: Date | undefined, refused: boolean): [string, string] {
  return refused
    ? [`${machine} refused this device`, "If this device was revoked, pair it again. Still retrying."]
    : [`Cannot reach ${machine}`, lastSeenLine(seen)];
}

export function Connecting() {
  const app = useApp();
  useAppPick("conn");
  return (
    <div class="phone-page" role="status">
      <b>Connecting to {app.machine}...</b>
    </div>
  );
}

export function Unreachable() {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const seen = useRef<Date | undefined>(undefined);
  if (conn.status === "disconnected") seen.current = conn.lastSeen;
  const trying = conn.status === "connecting";
  const [title, text] = unreachableText(app.machine, seen.current, useContext(RemoteContext)?.refused ?? false);
  return (
    <div class="phone-page phone-lost" role="alert">
      <h2>{title}</h2>
      <p class="muted">{text}</p>
      <Button variant="primary" busyLabel={trying ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
        Retry
      </Button>
    </div>
  );
}
