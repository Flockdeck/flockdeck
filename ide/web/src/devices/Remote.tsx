// What a remote window shows that a local one does not.
import { createContext } from "preact";
import { useContext } from "preact/hooks";
import { useApp, useAppState } from "../app/ctx.ts";
import { Banner, Button, Chip } from "../controls/index.ts";
import type { Granting } from "../net/remote/grant.ts";

export const sealedText =
  "Terminal, file and git traffic is sealed end to end. The browser client's code comes from our web host, so a hostile or compromised web host could change it.";

export interface RemoteInfo {
  /** Back to the list of machines. */
  leave(): void;
  /** The machine refused the last attempt to reconnect. */
  refused: boolean;
  /** Grants need this device's passkey and keys. */
  granting?: Granting;
}

export const RemoteContext = createContext<RemoteInfo | undefined>(undefined);

export function RemoteChip() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  const { conn } = useAppState();
  if (!remote) return null;
  const role = conn.status === "connected" ? conn.hello.role : undefined;
  return (
    <span>
      <Chip remote onClick={() => remote.leave()}>
        Remote: {app.machine}
        {role && `, sealed, ${role}`}
      </Chip>
    </span>
  );
}

/** The two sentences, as text: a tooltip is not seen on a touch screen. */
export function Sealed() {
  const remote = useContext(RemoteContext);
  if (!remote) return null;
  return <p class="muted remote-sealed">{sealedText}</p>;
}

export function ViewOnly() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  useAppState();
  if (!remote || !app.watchOnly) return null;
  return (
    <Banner tone="info" title="View only">
      <span class="grow">This device can watch. An owner device can raise its role.</span>
      {app.state.width !== "phone" && (
        <Button variant="link" onClick={() => app.openSettings("devices")}>
          Devices
        </Button>
      )}
    </Banner>
  );
}
