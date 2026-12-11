// The interactive rebase dialog: the commits after the one picked in the git
// log, oldest first, to reorder and to pick, reword, squash, fix up or drop.
import { useState } from "preact/hooks";
import type { CommitInfo, RebaseAction } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Select, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { visible } from "../app/text.ts";
import { HostError } from "../net/transport.ts";
import { operate } from "./ops.ts";
import { shortId } from "./model.ts";
import { actionLabels, moved, planOf, planProblem, stepsOf } from "./rebaseplan.ts";

export interface RebaseSpec {
  checkout: string;
  /** The commit the rebase starts from, below the oldest listed. */
  onto: string;
  /** HEAD as the log showed it. */
  head: string;
  /** The commits after onto, newest first, as the log lists them. */
  commits: CommitInfo[];
}

const actions = (Object.keys(actionLabels) as RebaseAction[]).map((value) => ({ value, label: actionLabels[value] }));

export function RebaseDialog({ spec, close }: { spec: RebaseSpec; close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const [plan, setPlan] = useState(() => planOf(spec.commits));
  const order = [...spec.commits].reverse().map((c) => c.id);
  const run = useAction();
  const problem = planProblem(plan, order);
  const set = (i: number, change: Partial<(typeof plan)[number]>) => setPlan(plan.map((s, j) => (j === i ? { ...s, ...change } : s)));

  const start = (rewrite: boolean): Promise<void> =>
    operate(
      app,
      spec.checkout,
      () => app.transport.call("vcs.rebase", { projectId: projectId!, checkout: spec.checkout, onto: spec.onto, steps: stepsOf(plan), expectedHead: spec.head, ...(rewrite ? { rewrite } : {}) }),
      "Rebased the branch.",
    );
  const go = () =>
    run.run(async () => {
      try {
        await start(false);
        close();
      } catch (e) {
        if (!(e instanceof HostError && e.code === "conflict" && e.detail === "rewrite")) throw e;
        // Asked a second time, in place of this dialog.
        app.store.set({
          dialog: {
            kind: "confirm",
            title: "Rewrite commits that are pushed?",
            text: `${e.message}. Anyone who has them keeps the old ones, and a plain push of this branch is refused afterwards.`,
            action: "Rewrite them",
            busy: "Rebasing...",
            danger: true,
            run: () => start(true),
          },
        });
      }
    });

  return (
    <Dialog
      title={`Rebase from ${shortId(spec.onto)}`}
      onCancel={close}
      actions={
        <>
          <Button onClick={close}>Cancel</Button>
          <Button variant="primary" disabledReason={app.whyReadOnly ?? problem} busyLabel={run.busy ? "Rebasing..." : undefined} onClick={() => void go()}>
            Rebase
          </Button>
        </>
      }
    >
      <p class="muted">Oldest first. Each commit is applied in this order, after {shortId(spec.onto)}.</p>
      <ol class="rebase-steps">
        {plan.map((s, i) => {
          const name = visible(s.commit.subject);
          return (
            <li key={s.commit.id} class={"rebase-step" + (s.action === "drop" ? " is-dropped" : "")}>
              <div class="rebase-head">
                <span class="grow">
                  <code>{shortId(s.commit.id)}</code> {name}
                </span>
                <Button small variant="link" label={`Move ${name} earlier`} disabledReason={i === 0 ? "It is first" : undefined} onClick={() => setPlan(moved(plan, i, -1))}>
                  Up
                </Button>
                <Button small variant="link" label={`Move ${name} later`} disabledReason={i === plan.length - 1 ? "It is last" : undefined} onClick={() => setPlan(moved(plan, i, 1))}>
                  Down
                </Button>
              </div>
              <Select label={`What to do with ${name}`} value={s.action} options={actions} onInput={(v) => set(i, { action: v as RebaseAction })} />
              {s.action === "reword" && <TextArea label={`New message for ${name}`} rows={3} value={s.message} onInput={(message) => set(i, { message })} />}
            </li>
          );
        })}
      </ol>
      {problem && <p class="muted">{problem}.</p>}
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
