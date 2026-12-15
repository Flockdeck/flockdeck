// What a view shows when a read it needs failed: why, and Try again, so that
// a failed read never looks like an empty view.
import { Banner } from "../controls/Banner.tsx";
import { Button } from "../controls/Button.tsx";
import { ErrorText } from "../controls/Notes.tsx";
import { useState } from "preact/hooks";

/** The part of a load that a failure needs: why it failed, and how to read again. */
export interface Failed {
  error: string | undefined;
  /** False when the machine refused, and would again: the message then says what to change, and there is no Try again. */
  retryable?: boolean;
  again(): Promise<void>;
}

/**
 * Shows why load failed and Try again, or nothing while it has not failed.
 * With title, as a banner that stands in for the whole view.
 */
export function ReadFailed(p: { load: Failed; title?: string }) {
  const [busy, setBusy] = useState(false);
  if (!p.load.error) return null;
  const retry = () => {
    if (busy) return;
    setBusy(true);
    // again keeps its own failure, for this to show.
    void p.load.again().finally(() => setBusy(false));
  };
  const again = p.load.retryable !== false && (
    <Button small busyLabel={busy ? "Trying again..." : undefined} onClick={retry}>
      Try again
    </Button>
  );
  if (p.title)
    return (
      <Banner tone="error" title={p.title}>
        <p>{p.load.error}</p>
        {again && <div class="actions">{again}</div>}
      </Banner>
    );
  return (
    <div class="read-failed">
      <ErrorText as="p">{p.load.error}</ErrorText>
      {again}
    </div>
  );
}
