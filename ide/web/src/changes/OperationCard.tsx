// The git operation under way in a checkout, on the desk's Changes and the
// phone's Review.
import type { Operation } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { Card } from "../controls/index.ts";
import { operate, operationText } from "../gitlog/ops.ts";
import { OwnerButton } from "../app/owner.tsx";

/** The merge, cherry-pick, revert or rebase under way, with its way out and, for a rebase, its way on. */
export function OperationCard({ op, branch, base }: { op: Operation; branch: string; base: { projectId: string; checkout: string } }) {
  const app = useApp();
  const { title, text } = operationText(op, branch);
  const what = title.split(" ")[0]!.toLowerCase();
  const abort = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Abort the ${what}?`,
        text: `Puts ${branch || "the checkout"} back as it was. Resolutions made so far are lost.`,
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
  return (
    <Card tone="waiting">
      <b>{title}</b>
      <span>{text}</span>
      {op === "rebase" && (
        <OwnerButton small busyLabel={action.busy ? "Continuing..." : undefined} onClick={() => void action.run(() => operate(app, base.checkout, () => app.transport.call("vcs.continue", base), "The rebase is done."))}>
          Continue rebase
        </OwnerButton>
      )}
      <OwnerButton small onClick={abort}>
        Abort {what}
      </OwnerButton>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}
