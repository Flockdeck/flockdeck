// The merge card and its confirmation (d-review, x-merge, p-review). The host
// says whether the branch may be merged, and merges only the commits shown.
import { useEffect, useState } from "preact/hooks";
import type { MergeState } from "../../../../proto/ts/proto.ts";
import { Button, Card, Placeholder } from "../../controls/index.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { conflictWarning, selfMerge } from "../model.ts";
import "../review.css";

const short = (commit: string) => commit.slice(0, 7);

export function MergeCard({ checkout, withDiff }: { checkout: string; withDiff?: boolean }) {
  const app = useApp();
  const { projectId, conn, status } = useAppState();
  const [merge, setMerge] = useState<MergeState>();
  const [error, setError] = useState<string>();
  const [done, setDone] = useState<string>();
  const at = { projectId: projectId!, checkout };

  const read = async () => {
    try {
      setMerge(await app.transport.call("vcs.mergePreview", at));
      setError(undefined);
    } catch (e) {
      setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    void read();
    return app.transport.on("check.changed", (r) => r.projectId === projectId && void read());
  }, [projectId, checkout, conn.status, status]);

  // Merging is the Owner's.
  if (app.watchOnly) return null;
  if (!merge) return error ? <div class="field-error">{error}</div> : <Placeholder>Loading...</Placeholder>;
  if (selfMerge(merge)) return null;
  const warning = conflictWarning(merge);

  const confirm = () => {
    const shown = merge;
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Merge ${shown.branch} into ${shown.into}?`,
        text: [
          `Commit: ${short(shown.commit)} ${shown.subject}`,
          `Checks: ${shown.passed ? `${shown.passed} passed on this commit` : "none for this project"}`,
          `Into: ${shown.into} at ${short(shown.intoCommit)}`,
          `Confirming from: this device, on ${app.machine}`,
          ...(conflictWarning(shown) ? [`${conflictWarning(shown)}. The conflicts are left in the project folder to resolve.`] : []),
        ].join("\n"),
        action: "Merge",
        busy: "Merging...",
        run: async () => {
          let result;
          try {
            result = await app.transport.call("vcs.merge", { ...at, commit: shown.commit, intoCommit: shown.intoCommit });
          } catch (e) {
            // A refusal means what was shown is old: the dialog closes, so
            // that merging is asked again about what is there now.
            await read();
            setError((e as Error).message);
            return;
          }
          await read();
          const conflict = result.conflicts?.[0];
          if (conflict) {
            setDone(`The merge has ${result.conflicts!.length} conflicting file(s). Resolve them in the project folder, then commit.`);
            // The phone has no editor for it.
            if (app.state.width !== "phone") {
              app.setCheckout("");
              app.open({ kind: "conflict", path: conflict.path, checkout: "" });
            }
          } else setDone(`Merged as ${short(result.commit!)}.`);
        },
      },
    });
  };

  return (
    <>
      <Card>
        <div class="merge-card">
        <b>
          Merge {merge.branch || "HEAD"} into {merge.into || "HEAD"}
        </b>
        <span class="muted">
          Commits {merge.commits}, files {merge.files}, +{merge.added} −{merge.removed}
        </span>
        {merge.blocked && <span>Blocked: {merge.blocked}</span>}
        {warning && (
          <span class="field-error" role="alert">
            {warning}
          </span>
        )}
        {done && <span role="status">{done}</span>}
        {error && (
          <span class="field-error" role="alert">
            {error}
          </span>
        )}
        <div class="actions">
          <Button variant="primary" disabledReason={app.readOnly ? "Not available while read only" : merge.blocked} onClick={confirm}>
            Approve merge
          </Button>
        </div>
        <span class="muted">You are asked again at the moment of merging, with the exact commit shown.</span>
        </div>
      </Card>
      {withDiff && merge.diff && <pre class="review-diff">{merge.diff}</pre>}
      {withDiff && merge.diffCut && <span class="muted">The diff is too large to show.</span>}
    </>
  );
}
