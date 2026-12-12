// The git operation under way in a checkout, on the desk's Changes and the
// phone's Review.
import type { Operation, OperationProgress } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { Card } from "../controls/index.ts";
import { goesOn, operate, operationText, progressText } from "../gitlog/ops.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useOpen } from "../app/open.ts";
import { plural } from "../app/text.ts";

/**
 * The merge, cherry-pick, revert or rebase under way, with its way out and,
 * for those that work through commits, where it stopped and its ways on.
 */
/** conflicts: the paths still in conflict, which come before going on. */
export function OperationCard({ op, branch, base, progress, conflicts }: { op: Operation; branch: string; base: { projectId: string; checkout: string }; progress?: OperationProgress | undefined; conflicts: readonly string[] }) {
  const app = useApp();
  const open = useOpen();
  const { title, text } = operationText(op, branch);
  const what = title.split(" ")[0]!.toLowerCase();
  const abort = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Abort the ${what}?`,
        text: `Puts ${branch || "the folder"} back as it was. Resolutions made so far are lost.`,
        action: `Abort ${what}`,
        busy: "Aborting...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.abort", base);
          await app.refreshStatus();
        },
      },
    });
  const action = useAction();
  const where = progressText(progress);
  const skip = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: "Skip this commit?",
        text: `${where ? where + " " : ""}Its changes are left out, and the ${what} goes on with the next commit.`,
        action: "Skip commit",
        busy: "Skipping...",
        // Its changes are dropped, as a revert's are.
        danger: true,
        run: () => operate(app, base.checkout, () => app.transport.call("vcs.skip", base), `The ${what} is done.`),
      },
    });
  return (
    <Card tone="waiting">
      <b>{title}</b>
      {where && <span>{where}</span>}
      <span>{text}</span>
      {conflicts.length > 0 && <span>{plural(conflicts.length, "file")} still {conflicts.length === 1 ? "conflicts" : "conflict"}.</span>}
      {conflicts.length > 0 && (
        <OwnerButton small onClick={() => open({ kind: "conflict", path: conflicts[0]!, checkout: base.checkout })}>
          Resolve next conflict
        </OwnerButton>
      )}
      {goesOn(op) && (
        <OwnerButton small disabledReason={conflicts.length > 0 ? "Resolve the conflicting files first" : undefined} busyLabel={action.busy ? "Continuing..." : undefined} onClick={() => void action.run(() => operate(app, base.checkout, () => app.transport.call("vcs.continue", base), `The ${what} is done.`))}>
          Continue {what}
        </OwnerButton>
      )}
      {goesOn(op) && (
        <OwnerButton small onClick={skip}>
          Skip commit
        </OwnerButton>
      )}
      <OwnerButton small onClick={abort}>
        Abort {what}
      </OwnerButton>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}
