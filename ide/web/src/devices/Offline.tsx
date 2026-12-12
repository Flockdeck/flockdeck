import { useState } from "preact/hooks";
import { Banner, Button } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";

// "Retry" stays disabled this long, in milliseconds.
const retryHold = 3000;

/** The host is not on the relay. Everything on it still works. */
export function Offline() {
  const app = useApp();
  const { relayDown } = useAppPick("relayDown", "conn");
  const [busy, setBusy] = useState(false);
  if (!relayDown) return null;
  if (relayDown === "refused") {
    return (
      <Banner tone="warning" title={`The relay refused ${app.machine}`}>
        <span class="grow">Other devices cannot connect. On that desktop, open Settings {">"} Remote and account, and turn remote access off and on.</span>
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
      <span class="grow">Other devices cannot connect. Retrying.</span>
      {!app.watchOnly && (
        <Button small busyLabel={busy ? "Retrying..." : undefined} onClick={() => void retry()}>
          Retry
        </Button>
      )}
    </Banner>
  );
}
