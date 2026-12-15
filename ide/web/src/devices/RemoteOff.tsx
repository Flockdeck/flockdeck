// Pairing needs remote access: with it off, Devices says so and leads to where
// it is turned on, instead of a refusal only after Pair a device is pressed.
import { useContext } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { Banner, Button } from "../controls/index.ts";
import { RemoteContext } from "./Remote.tsx";

/** Why Pair a device cannot be used while remote access is off. */
export const remoteOffText = "Remote access is off, so no device can pair or connect. Turn it on under Settings > Remote and account.";

/** Whether remote access is off, as read once from this computer; a remote device is connected through it, so it is on. */
export function useRemoteOff(): boolean {
  const app = useApp();
  const remote = useContext(RemoteContext) !== undefined;
  const { value } = useLoad(() => app.transport.call("remote.get", {}).then((s) => !s.enabled), [], { skip: remote || app.watchOnly });
  return value === true;
}

export function RemoteOffBanner() {
  const app = useApp();
  return (
    <Banner tone="info" title={remoteOffText}>
      <div class="actions">
        <Button variant="primary" onClick={() => app.openSettings("remote")}>
          Remote and account
        </Button>
      </div>
    </Banner>
  );
}
