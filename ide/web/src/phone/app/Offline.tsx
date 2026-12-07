// x-p-connect and p-offline.
import { useRef } from "preact/hooks";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";

export const lastSeenLine = (seen: Date | undefined) =>
  (seen ? `Last seen ${seen.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}. ` : "") +
  "It may be off or without internet. Its sessions may still be running.";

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
  return (
    <div class="phone-page phone-lost" role="alert">
      <h2>Cannot reach {app.machine}</h2>
      <p class="muted">{lastSeenLine(seen.current)}</p>
      <Button variant="primary" busyLabel={trying ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
        Try again
      </Button>
    </div>
  );
}
