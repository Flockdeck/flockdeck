// The dialog over a window that lost its host. It is part of the window's first
// load, not loaded when the host goes, which is when nothing more can load.
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { useNewAddress } from "./newAddress.tsx";
import { Button, Dialog, Status } from "../controls/index.ts";
import { copy } from "./bits.tsx";
import { useApp, useAppPick } from "./ctx.ts";
import { useUnsaved } from "../files/held.ts";
import { inDesktopWindow, lostText, retryHelps } from "../devices/model.ts";
import { ForgetMachine, RemoteContext } from "../devices/Remote.tsx";
import { plural } from "./text.ts";
import { announce } from "./spoken.ts";

export function Disconnected() {
  const app = useApp();
  const { conn, everConnected, quit } = useAppPick("conn", "everConnected", "quit");
  const remote = useContext(RemoteContext);
  const dirty = useUnsaved().length;
  const [copied, setCopied] = useState<boolean>();
  const { connect, field } = useNewAddress(app);
  // A restarted host refuses the old token.
  const refused = useRef(false);
  if (conn.status === "unauthorized") refused.current = true;
  else if (conn.status === "connected") refused.current = false;
  // The dialog going is all a screen reader would notice of the return: it is said.
  const shown = useRef(false);
  const up = conn.status === "connected";
  useEffect(() => {
    if (up && shown.current) announce(`Connected to ${app.machine} again.`);
    if (up) shown.current = false;
  }, [up]);
  // Stays up while a reconnect attempt is in flight.
  if (!everConnected || up || conn.status === "outdated") return null;
  shown.current = true;
  return (
    <Dialog
      title={`Lost connection to ${app.machine}`}
      onCancel={() => {}}
      actions={
        <>
          {(refused.current || retryHelps(remote?.trouble)) && (
            <Button
              variant="primary"
              busyLabel={conn.status === "connecting" ? "Trying again..." : undefined}
              onClick={refused.current ? connect : () => app.transport.retryNow()}
            >
              {refused.current ? "Connect" : "Try again"}
            </Button>
          )}
          {dirty > 0 && <Button onClick={() => void copy(app.buffers.unsavedText()).then(setCopied)}>Copy unsaved text</Button>}
          {remote?.trouble === "version" && <Button onClick={() => location.reload()}>Reload</Button>}
          {remote && <Button onClick={() => remote.leave()}>Choose another machine</Button>}
          {remote && <ForgetMachine machine={app.machine} trouble={remote.trouble} forget={remote.forget} />}
        </>
      }
    >
      {refused.current ? (
        <form onSubmit={(e) => (e.preventDefault(), connect())}>
          <p>Flockdeck was restarted on that machine, so this window's access token no longer works. Paste the new address it printed, or run flockdeck there with no command to open a new window.</p>
          {field}
        </form>
      ) : (
        <div>{lostText(app.machine, remote?.trouble, "attempt" in conn ? conn.attempt : undefined, quit, inDesktopWindow())}</div>
      )}
      {dirty > 0 && (
        <div>
          <b>
            This window holds unsaved changes in {plural(dirty, "file")}. Don't close it.
          </b>
        </div>
      )}
      <Status as="div" text={copied === undefined ? undefined : copied ? "Copied." : "The browser did not allow copying."} />
    </Dialog>
  );
}
