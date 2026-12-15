import { useState } from "preact/hooks";
import { Banner, Button } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";

// "Try again" stays disabled this long, in milliseconds.
const retryHold = 3000;

/** The host is not on the relay. Everything on it still works. */
export function Offline() {
  const app = useApp();
  const { relayDown } = useAppPick("relayDown", "conn");
  const [busy, setBusy] = useState(false);
  if (!relayDown) return null;
  if (relayDown === "refused") {
    // Turning remote access on registers again, or goes on with a sign-in
    // already started, and Settings shows its email step.
    const signIn = async () => {
      setBusy(true);
      await app.attempt(() => app.transport.call("remote.set", { enabled: true }));
      setBusy(false);
      app.openSettings("remote");
    };
    return (
      <Banner tone="warning" title={`Sign in again to reach ${app.machine} from your devices`}>
        <span class="grow">Your paired devices connect again once you have signed in.</span>
        {!app.watchOnly && (
          <Button small busyLabel={busy ? "Signing in..." : undefined} onClick={() => void signIn()}>
            Sign in again
          </Button>
        )}
      </Banner>
    );
  }
  const retry = async () => {
    setBusy(true);
    await app.attempt(() => app.transport.call("remote.retry", {}));
    // The host says nothing about the attempt unless it works.
    setTimeout(() => setBusy(false), retryHold);
  };
  return (
    <Banner tone="warning" title={`${app.machine} cannot reach the relay`}>
      <span class="grow">Other devices cannot connect. Trying again.</span>
      {!app.watchOnly && (
        <Button small busyLabel={busy ? "Trying again..." : undefined} onClick={() => void retry()}>
          Try again
        </Button>
      )}
    </Banner>
  );
}
