// The Push dialog: where the push goes, the commits it sends, and for a new
// branch whether to track it. When the remote branch has commits this branch
// no longer has, after an amend or a rebase, the push replaces them, and only
// with force-with-lease on the commit the plan saw.
import { useState } from "preact/hooks";
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import { Button, Checkbox, Dialog } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { visible } from "../app/text.ts";
import { shortId } from "../gitlog/model.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

export function PushDialog({ close }: { close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId", "checkout", "repos", "repo");
  // In a project folder that holds repositories, the one picked.
  const checkout = app.gitCheckout();
  const plan = useLoad(() => app.transport.call("vcs.pushPlan", { projectId: projectId!, checkout }), [projectId, checkout]);
  const [track, setTrack] = useState(true);
  const p = plan.value;
  const target = p ? `${visible(p.remote)}/${visible(p.target)}` : "";
  const replacing = !!p && p.replaced.length > 0;
  const why = app.whyReadOnly ?? (!p ? "Loading..." : p.commits.length === 0 && !replacing ? "Nothing to push" : undefined);
  const push = () => {
    close();
    void app.git("push", { ...(replacing ? { lease: p!.lease } : {}), ...(p!.newBranch && !track ? { noUpstream: true } : {}) });
  };

  return (
    <Dialog
      title={p ? `Push ${visible(p.branch)}` : "Push"}
      onCancel={close}
      actions={
        <>
          <Button onClick={close}>Cancel</Button>
          <Button variant={replacing ? "danger" : "primary"} disabledReason={why} onClick={push}>
            {replacing ? "Force push with lease" : "Push"}
          </Button>
        </>
      }
    >
      <ReadFailed load={plan} />
      {!p && !plan.error && <Loading text="Working out what would go..." load={plan} />}
      {p && (
        <>
          <p>
            To <b>{target}</b>
            {p.newBranch ? ", a branch the remote does not have yet." : "."}
          </p>
          {replacing && (
            <div class="push-warning" role="alert">
              <p>
                <b>This replaces commits on {target}.</b> The branch no longer has {p.replaced.length === 1 && !p.moreReplaced ? "this commit" : "these commits"}, after an amend or a rebase. Anyone who already has them keeps the old ones, and their next pull will not
                go cleanly. The push is refused if {target} has moved since the last fetch.
              </p>
              <Commits list={p.replaced} more={p.moreReplaced} label={`Commits the push replaces on ${target}`} />
            </div>
          )}
          {p.commits.length === 0 ? <p class="muted">No new commits to send.</p> : <Commits list={p.commits} more={p.more} label="Commits the push sends" />}
          {p.newBranch && <Checkbox label={`Track ${target} as this branch's upstream`} checked={track} onChange={setTrack} />}
          <p class="muted">As of the last fetch.</p>
        </>
      )}
    </Dialog>
  );
}

function Commits({ list, more, label }: { list: CommitInfo[]; more?: boolean; label: string }) {
  return (
    <ul class="push-commits" aria-label={label}>
      {list.map((c) => (
        <li key={c.id}>
          <code>{shortId(c.id)}</code> {visible(c.subject)}
        </li>
      ))}
      {more && <li class="muted">and more</li>}
    </ul>
  );
}
