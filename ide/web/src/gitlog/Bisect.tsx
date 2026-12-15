// A bisect under way: the commit checked out to test, marked good, bad or
// skipped by hand until the first bad commit is found. A command is never run
// to mark them.
import type { BisectMark, BisectState } from "../../../proto/ts/proto.ts";
import { useEffect, useRef } from "preact/hooks";
import type { Transport } from "../net/transport.ts";
import { Button, Card } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { plural, visible } from "../app/text.ts";
import { shortId } from "./model.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

type Base = { projectId: string; checkout: string };

/** What the card says of the bisect. */
export function bisectText(st: BisectState): string {
  if (st.terms && st.terms.length > 0)
    return `This bisect calls commits ${visible(st.terms[0]!)} and ${visible(st.terms[1]!)}. Mark them in a terminal, or end it here.`;
  if (st.firstBad) return `The first bad commit is ${shortId(st.firstBad)}.`;
  if (!st.bad || st.good.length === 0) return "Mark a bad and a good commit to start narrowing it down.";
  return `Testing ${st.current ? shortId(st.current) : "the commit checked out"}. ${plural(st.remaining, "commit")} left to look at. Test it, then mark it.`;
}

export function BisectCard({ base, revision }: { base: Base; revision: unknown }) {
  const app = useApp();
  const state = useLoad(() => app.transport.call("vcs.bisect", base), [base.projectId, base.checkout, revision]);
  const action = useAction();
  // One step at a time: a second press while a mark is sent would mark the
  // next commit too.
  const why = app.whyReadOnly ?? (action.busy ? "Wait for the bisect to take the last step" : undefined);
  const st = state.value;
  const mark = (m: BisectMark) =>
    action.run(async () => {
      try {
        await app.transport.call("vcs.bisectMark", { ...base, mark: m });
      } finally {
        await app.refreshStatus();
      }
    });
  const end = () =>
    action.run(async () => {
      await app.transport.call("vcs.abort", base);
      app.say("Ended the bisect.");
      await app.refreshStatus();
    });
  const markable = st && !st.firstBad && !(st.terms && st.terms.length > 0);
  // The mark that found the first bad commit goes with the other marks, so
  // the focus moves to the commit found rather than being lost.
  const said = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (st?.firstBad && document.activeElement === document.body) said.current?.parentElement?.querySelector<HTMLElement>("button")?.focus();
  }, [st?.firstBad]);
  return (
    <Card tone="waiting">
      <b>Bisect in progress</b>
      {/* Live, so each step and the commit found are heard as they come. */}
      <span role="status" ref={said}>
        {st ? bisectText(st) : state.error ? "" : "Reading the bisect..."}
      </span>
      {!st && <ReadFailed load={state} />}
      {st?.firstBad && (
        <Button small variant="link" onClick={() => app.open({ kind: "commit", checkout: base.checkout, commit: st.firstBad! })}>
          Show commit {shortId(st.firstBad)}
        </Button>
      )}
      {markable && (
        <>
          <Button small disabledReason={why} onClick={() => void mark("good")}>
            Good
          </Button>
          <Button small disabledReason={why} onClick={() => void mark("bad")}>
            Bad
          </Button>
          <Button small disabledReason={why} onClick={() => void mark("skip")}>
            Skip
          </Button>
        </>
      )}
      <Button small disabledReason={why} onClick={() => void end()}>
        End bisect
      </Button>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}

/** Starts a bisect from HEAD, which has the fault, back to good, which has not. */
export async function startBisect(w: { transport: Pick<Transport, "call">; say(t: string): void; refreshStatus(): Promise<void> }, base: Base, good: string): Promise<void> {
  try {
    const st = await w.transport.call("vcs.bisectStart", { ...base, good });
    w.say(bisectText(st));
  } finally {
    await w.refreshStatus();
  }
}
