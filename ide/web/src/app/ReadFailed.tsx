// What a view shows when a read it needs failed: why, and Try again, so that
// a failed read never looks like an empty view.
import { Banner } from "../controls/Banner.tsx";
import { Button } from "../controls/Button.tsx";
import { ErrorText } from "../controls/Notes.tsx";
import { useState } from "preact/hooks";
import type { FailKind } from "./errors.ts";
import { NotARepo } from "../changes/MakeRepo.tsx";
import { Loading, stillWaitingText } from "./loading.tsx";

/** The part of a load that a failure needs: why it failed, and how to read again. */
export interface Failed {
  error: string | undefined;
  /** Whether a read under way has waited long with no answer. */
  slow?: boolean;
  /** What kind of failure it was: only one that reading again could mend offers Try again. */
  failed?: FailKind;
  again(): Promise<void>;
}

/**
 * Shows why load failed and Try again, or nothing while it has not failed.
 * With title, as a banner that stands in for the whole view.
 */
export function ReadFailed(p: { load: Failed; title?: string }) {
  const [busy, setBusy] = useState(false);
  // A read with no answer yet is not cut off: Try again starts another beside it.
  const waiting = !p.load.error && !!p.load.slow;
  if (!p.load.error && !waiting) return null;
  const retry = () => {
    // A slow read's Try again hides this until the new read is slow or fails too.
    if (waiting) return void p.load.again();
    if (busy) return;
    setBusy(true);
    // again keeps its own failure, for this to show.
    void p.load.again().finally(() => setBusy(false));
  };
  // In a folder with no git, the way on is to make it a repository.
  if (p.load.failed === "notRepo") return <NotARepo />;
  const again = (waiting || (p.load.failed ?? "again") === "again") && (
    <Button small busyLabel={busy ? "Trying again..." : undefined} onClick={retry}>
      Try again
    </Button>
  );
  if (waiting)
    return (
      <div class="read-failed" role="status">
        <p>{stillWaitingText}</p>
        {again}
      </div>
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

/**
 * What a view shows while load reads: text, and once the read has waited
 * long with no answer, that it still waits, with Try again. Apart from
 * Loading, so that the window's first load does not carry it.
 */
export function Waiting(p: { text: string; load: Failed }) {
  return (
    <>
      <Loading text={p.text} waits={false} />
      {p.load.slow && <ReadFailed load={p.load} />}
    </>
  );
}
