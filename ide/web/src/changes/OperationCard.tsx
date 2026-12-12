// The git operation under way in a checkout, on the desk's Changes and the
// phone's Review.
import type { Operation, OperationProgress } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { Card } from "../controls/index.ts";
import { goesOn, operate, operationText, progressText, underWay } from "../gitlog/ops.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useOpen } from "../app/open.ts";
import type { Tab } from "../app/layout.ts";
import { plural } from "../app/text.ts";
import type { Controller } from "../app/controller.ts";

/**
 * Commits the merge under way in checkout, with every file it holds and the
 * message typed, or the one git prepared. False when it did not commit.
 */
export async function commitMerge(app: Controller, checkout: string): Promise<boolean> {
  const s = app.statusOf(checkout);
  if (!s || underWay(s) !== "merge") return false;
  if (!app.state.commitMessage.trim()) app.store.set({ commitMessage: s.mergeMessage || "Merge" });
  await app.commit(s.changes);
  const now = app.statusOf(checkout);
  const done = !now || underWay(now) !== "merge";
  if (done) app.say("The merge is committed.");
  return done;
}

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
  const done = `The ${what} is done.`;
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
        run: () => operate(app, base.checkout, () => app.transport.call("vcs.skip", base), done),
      },
    });
  // The commit it stopped at is the last to apply, so once it goes on, that
  // commit is the new HEAD, and its message can be read again with Amend.
  const last = !!progress?.commit && (progress.total ? progress.step === progress.total : progress.left === 0);
  const review = { label: "Edit its message", run: () => void app.amend(true).then(() => document.querySelector<HTMLTextAreaElement>('textarea[aria-label="Commit message"]')?.focus()) };
  // Only once it is done: a stop for more conflicts is said plainly.
  const going = { open: (t: Tab) => app.open(t), refreshStatus: () => app.refreshStatus(), say: (t: string) => app.say(t, t === done && last && !app.readOnly ? review : undefined) };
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
        <OwnerButton small disabledReason={conflicts.length > 0 ? "Resolve the conflicting files first" : undefined} busyLabel={action.busy ? "Continuing..." : undefined} onClick={() => void action.run(() => operate(going, base.checkout, () => app.transport.call("vcs.continue", base), done))}>
          Continue {what}
        </OwnerButton>
      )}
      {goesOn(op) && (
        <OwnerButton small onClick={skip}>
          Skip commit
        </OwnerButton>
      )}
      {/* A merge is finished by its commit, which Changes also offers. */}
      {op === "merge" && conflicts.length === 0 && (
        <OwnerButton small variant="primary" busyLabel={action.busy ? "Committing..." : undefined} onClick={() => void action.run(() => commitMerge(app, base.checkout))}>
          Commit merge
        </OwnerButton>
      )}
      <OwnerButton small onClick={abort}>
        Abort {what}
      </OwnerButton>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}
