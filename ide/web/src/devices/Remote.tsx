// What a remote window shows that a local one does not.
import { createContext } from "preact";
import { useContext } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Button } from "../controls/Button.tsx";
import { Chip } from "../controls/Buttons.tsx";
import { Banner } from "../controls/Banner.tsx";
import { forgetHelps, raiseText } from "./trouble.ts";
import type { Trouble } from "../net/remote/connect.ts";
import type { Granting } from "../net/remote/grant.ts";

export const sealedText =
  "Terminal, file and git traffic is encrypted end to end.";

interface RemoteInfo {
  /** The paired machine's id, as the vault keeps it. */
  machineId: string;
  /** Back to the list of machines. */
  leave(): void;
  /** Asks, then deletes this machine's keys here and goes back to the list. */
  forget(): void;
  /** What the last attempt to reconnect ran into. */
  trouble: Trouble;
  /** Grants need this device's passkey and keys. */
  granting?: Granting;
}

export const RemoteContext = createContext<RemoteInfo | undefined>(undefined);

/**
 * Forget, as a quiet link beside Try again, once the machine has turned this
 * device away for a while. The machine may yet take it back, so it is never
 * the headline.
 */
export function ForgetMachine(p: { machine: string; trouble: Trouble; forget: () => void }) {
  if (!forgetHelps(p.trouble)) return null;
  return (
    <Button variant="link" onClick={p.forget}>
      Forget {p.machine}
    </Button>
  );
}

export function RemoteChip() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  const { conn } = useAppPick("conn");
  if (!remote) return null;
  const role = conn.status === "connected" ? conn.hello.role : undefined;
  return (
    <span>
      <Chip remote title={`Leave ${app.machine} and choose another machine`} onClick={() => remote.leave()}>
        Remote: {app.machine}
        {role && `, encrypted, ${role}`}
      </Chip>
    </span>
  );
}

/** The sealed line as text, because a tooltip is not seen on a touch screen. */
export function Sealed() {
  const remote = useContext(RemoteContext);
  if (!remote) return null;
  return <p class="muted remote-sealed">{sealedText}</p>;
}

export function ViewOnly() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  useAppPick("conn", "width");
  if (!remote || !app.watchOnly) return null;
  return (
    <Banner tone="info" title="Watch only">
      <span class="grow">{raiseText(app.machine)}</span>
      {app.state.width !== "phone" && (
        <Button variant="link" onClick={() => app.openSettings("devices")}>
          Devices
        </Button>
      )}
    </Banner>
  );
}
