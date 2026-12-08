// x-p-connect and p-offline.
import { useContext, useRef } from "preact/hooks";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { RemoteContext } from "../../devices/Remote.tsx";

export const lastSeenLine = (seen: Date | undefined) =>
  (seen ? `Last seen ${seen.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}. ` : "") +
  "It may be off or without internet. Its sessions may still be running.";

/** The title and line of the unreachable screen. refused: the machine turned
 * this device away, which is what a revoked device sees, so saying the machine
 * may be off would send its user looking in the wrong place. */
export function unreachableText(machine: string, seen: Date | undefined, refused: boolean): [string, string] {
  return refused
    ? [`${machine} refused this device`, "It may have been revoked. Retrying meanwhile."]
    : [`Cannot reach ${machine}`, lastSeenLine(seen)];
}

export function Connecting() {
  const app = useApp();
  return (
    <div class="phone-page" role="status">
      <b>Connecting to {app.machine}...</b>
      <p class="muted">Setting up encryption.</p>
    </div>
  );
}

export function Unreachable() {
  const app = useApp();
  const { conn } = useAppState();
  const seen = useRef<Date | undefined>(undefined);
  if (conn.status === "disconnected") seen.current = conn.lastSeen;
  const trying = conn.status === "connecting";
  const [title, text] = unreachableText(app.machine, seen.current, useContext(RemoteContext)?.refused ?? false);
  return (
    <div class="phone-page phone-lost" role="alert">
      <h2>{title}</h2>
      <p class="muted">{text}</p>
      <Button variant="primary" busyLabel={trying ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
        Try again
      </Button>
    </div>
  );
}
