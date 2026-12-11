// The git operation under way in a checkout, on the desk's Changes and the
// phone's Review.
import type { Operation } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { Button, Card } from "../controls/index.ts";
import { operate, operationText } from "../gitlog/ops.ts";

/** The merge, cherry-pick, revert or rebase under way, with its way out and, for a rebase, its way on. */
export function OperationCard({ op, branch, base }: { op: Operation; branch: string; base: { projectId: string; checkout: string } }) {
  const app = useApp();
  const why = app.whyReadOnly;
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
        <Button small disabledReason={why} busyLabel={action.busy ? "Continuing..." : undefined} onClick={() => void action.run(() => operate(app, base.checkout, () => app.transport.call("vcs.continue", base), "The rebase is done."))}>
          Continue rebase
        </Button>
      )}
      <Button small disabledReason={why} onClick={abort}>
        Abort {what}
      </Button>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}
