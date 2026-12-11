// The commits that changed some lines of a file, newest first, each with
// what it did to those lines.
import { useMemo } from "preact/hooks";
import type { LineChange } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { visible } from "../app/text.ts";
import { PlainRows } from "../changes/DiffRows.tsx";
import { sideBySide } from "../changes/diff.ts";
import { baseOf } from "../files/ops.ts";
import { byline, lineHistoryNote, linesLabel, shortId } from "./model.ts";

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function Change({ c, checkout }: { c: LineChange; checkout: string }) {
  const open = useOpen();
  const rows = useMemo(() => sideBySide(c.diff), [c.diff]);
  return (
    <section class="line-change" aria-label={visible(c.subject)}>
      <div class="crumbs">
        <span class="grow">
          {visible(c.subject)} <span class="muted">{byline(c)}</span>
        </span>
        <Button small variant="link" label={`Show commit ${shortId(c.id)}`} onClick={() => open({ kind: "commit", checkout, commit: c.id })}>
          {shortId(c.id)}
        </Button>
      </div>
      <PlainRows rows={rows} />
    </section>
  );
}

export function LineHistoryTab({ tab }: { tab: Extract<Tab, { kind: "lineHistory" }> }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const log = useLoad(
    () => app.transport.call("vcs.lineLog", { projectId: projectId!, checkout: tab.checkout, path: tab.path, start: tab.start, end: tab.end }),
    [tab.path, tab.checkout, tab.start, tab.end],
  );
  const what = `${linesLabel(tab.start, tab.end)} of ${baseOf(tab.path)}`;
  if (log.error) return <Banner tone="error" title={`Cannot show the history of ${what}`}>{log.error}</Banner>;
  if (!log.value) return <Loading text="Reading the history..." />;
  const { commits, truncated } = log.value;
  if (!log.value.start && log.value.uncommitted) return <Placeholder>{`${capital(what)} ${tab.start === tab.end ? "is" : "are"} not committed yet, so there is no history to show.`}</Placeholder>;
  return (
    <div class="diff line-history">
      <p class="muted compare-notes">
        {lineHistoryNote(tab, log.value)}
        {truncated ? " Only the newest are listed." : ""}
      </p>
      {commits.length === 0 && <Placeholder>No commit has these lines. The file may not be committed yet.</Placeholder>}
      {commits.map((c) => (
        <Change key={c.id} c={c} checkout={tab.checkout} />
      ))}
    </div>
  );
}
