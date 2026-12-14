// The interactive rebase dialog: the commits after the one picked in the git
// log, oldest first, to reorder and to pick, reword, squash, fix up or drop.
import { useEffect, useRef, useState } from "preact/hooks";
import type { CommitInfo, RebaseAction } from "../../../proto/ts/proto.ts";
import { Announce, Button, Dialog, ErrorText, Select, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { visible } from "../app/text.ts";
import { HostError } from "../net/transport.ts";
import { operate } from "./ops.ts";
import { shortId } from "./model.ts";
import { actionLabels, moved, planOf, planProblem, stepsOf, type PlannedStep } from "./rebaseplan.ts";
import { OwnerButton } from "../app/owner.tsx";
import { usable } from "../controls/opener.ts";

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
  // A move is said, and when it takes a commit to the top or the bottom, the
  // button that moved it is disabled, so the focus goes to the other one.
  const [said, setSaid] = useState("");
  const steps = useRef<HTMLOListElement>(null);
  const [refocus, setRefocus] = useState<{ id: string; n: number }>();
  useEffect(() => {
    const row = refocus && steps.current?.querySelector<HTMLElement>(`[data-key="${refocus.id}"]`);
    const at = document.activeElement as HTMLButtonElement | null;
    // Only a focus the move lost is put back: one on another control stays.
    const lost = !at || at === document.body || at.getAttribute("role") === "dialog" || !usable(at);
    if (!row || !lost) return;
    [...row.querySelectorAll<HTMLButtonElement>(".rebase-head button")].find(usable)?.focus();
  }, [refocus]);
  const move = (i: number, by: -1 | 1) => {
    const s = plan[i]!;
    setPlan(moved(plan, i, by));
    setSaid(`Moved ${visible(s.commit.subject)} to ${i + by + 1} of ${plan.length}.`);
    setRefocus((r) => ({ id: s.commit.id, n: (r?.n ?? 0) + 1 }));
  };
  const set = (id: string, change: Partial<PlannedStep>) => setPlan((now) => now.map((s) => (s.commit.id === id ? { ...s, ...change } : s)));
  // A reword starts from the whole message, body included, which the log
  // does not list; until it is read, the subject stands in.
  // One that could not be read says so, as rewording it would drop the body,
  // and is read again when reword is chosen again.
  const read = useRef(new Set<string>());
  const [unread, setUnread] = useState<Record<string, string>>({});
  const choose = (s: PlannedStep, action: RebaseAction) => {
    set(s.commit.id, { action });
    if (action !== "reword" || read.current.has(s.commit.id)) return;
    read.current.add(s.commit.id);
    const id = s.commit.id;
    setUnread(({ [id]: _, ...rest }) => rest);
    void app.transport.call("vcs.show", { projectId: projectId!, checkout: spec.checkout, commit: id }).then(
      (d) => setPlan((now) => now.map((x) => (x.commit.id === id && x.message === s.commit.subject ? { ...x, message: d.body } : x))),
      (e) => {
        read.current.delete(id);
        setUnread((now) => ({ ...now, [id]: errorText(e, app.machine) }));
      },
    );
  };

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
          <OwnerButton variant="primary" disabledReason={problem} busyLabel={run.busy ? "Rebasing..." : undefined} onClick={() => void go()}>
            Rebase
          </OwnerButton>
        </>
      }
    >
      <p class="muted">Oldest first. Each commit is applied in this order, after {shortId(spec.onto)}.</p>
      <ol class="rebase-steps" ref={steps}>
        {plan.map((s, i) => {
          const name = visible(s.commit.subject);
          return (
            <li key={s.commit.id} data-key={s.commit.id} class={"rebase-step" + (s.action === "drop" ? " is-dropped" : "")}>
              <div class="rebase-head">
                <span class="grow">
                  <code>{shortId(s.commit.id)}</code> {name}
                </span>
                <Button small variant="link" label={`Up: move ${name} earlier`} disabledReason={i === 0 ? "It is first" : undefined} onClick={() => move(i, -1)}>
                  Up
                </Button>
                <Button small variant="link" label={`Down: move ${name} later`} disabledReason={i === plan.length - 1 ? "It is last" : undefined} onClick={() => move(i, 1)}>
                  Down
                </Button>
              </div>
              <Select label={`What to do with ${name}`} value={s.action} options={actions} onInput={(v) => choose(s, v as RebaseAction)} />
              {s.action === "reword" && <TextArea label={`New message for ${name}`} rows={3} value={s.message} onInput={(message) => set(s.commit.id, { message })} />}
              {s.action === "reword" && unread[s.commit.id] && (
                <ErrorText>The rest of its message could not be read, so only what is shown here is kept: {unread[s.commit.id]}</ErrorText>
              )}
            </li>
          );
        })}
      </ol>
      {problem && <p class="muted">{problem}.</p>}
      <Announce text={said} />
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
