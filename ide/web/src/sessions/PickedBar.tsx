// What can be done to the sessions picked in the desk's list: end them,
// remove the exited ones from the list, or move them to another provider.
// Each asks once for the set, and names the picked sessions it leaves out.
import { useEffect, useRef, useState, type Dispatch, type StateUpdater } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Button, Select } from "../controls/index.ts";
import type { Controller } from "../app/controller.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { errorText } from "../app/errors.ts";
import { nameList, plural } from "../app/text.ts";
import { whyHostCannot } from "../app/hostcaps.ts";
import { anthropicId, providerName } from "../providers/model.ts";
import { useProviders } from "../providers/state.ts";
import { queuedLost } from "./actions.ts";
import { betweenTurns } from "../limits/model.ts";

export { pickIn } from "./pick.ts";
import type { Picked } from "./pick.ts";

/** The picked sessions an action applies to, and a sentence naming those it leaves out and why, or "". */
export interface Plan {
  apply: Session[];
  left: string;
}

const names = (list: readonly Session[]) => nameList(list.map((s) => s.name), 8);

/** Says why some are left out: "A and B have exited", as one sentence per reason. */
function leftOut(groups: [readonly Session[], string, string][]): string {
  return groups
    .filter(([list]) => list.length > 0)
    .map(([list, one, many]) => `${names(list)} ${list.length === 1 ? one : many}.`)
    .join(" ");
}

const exited = (s: Session) => s.state === "exited";

/** End stops the sessions that still run; one whose Claude has exited is removed instead. */
export function endPlan(picked: readonly Session[]): Plan {
  const gone = picked.filter(exited);
  return { apply: picked.filter((s) => !exited(s)), left: leftOut([[gone, "has exited: remove it from the list instead", "have exited: remove them from the list instead"]]) };
}

/** Remove from list takes only sessions whose Claude has exited. */
export function removePlan(picked: readonly Session[]): Plan {
  const running = picked.filter((s) => !exited(s));
  return { apply: picked.filter(exited), left: leftOut([[running, "still runs: end it instead", "still run: end them instead"]]) };
}

/**
 * Moving starts a session again on to. One that has exited, or is on to
 * already, stays; so does one in a turn, as Move back waits for it, since a
 * move would cut the turn short.
 */
export function movePlan(picked: readonly Session[], to: string, toName: string): Plan {
  const on = (s: Session) => (s.provider || anthropicId) === to;
  const gone = picked.filter(exited);
  const there = picked.filter((s) => !exited(s) && on(s));
  const rest = picked.filter((s) => !exited(s) && !on(s));
  return {
    apply: rest.filter(betweenTurns),
    left: leftOut([
      [gone, "has exited", "have exited"],
      [there, `is on ${toName} already`, `are on ${toName} already`],
      [rest.filter((s) => !betweenTurns(s)), "is in a turn: it can move once its turn ends", "are in a turn: they can move once their turns end"],
    ]),
  };
}

/** Runs call on each session after one confirmation, then names those it failed for, with the host's reason. */
function confirmEach(app: Controller, plan: Plan, d: { title: string; text: string; action: string; busy: string; danger?: boolean; failed: string }, call: (s: Session) => Promise<unknown>, done: () => void) {
  app.store.set({
    dialog: {
      kind: "confirm",
      title: d.title,
      text: `${names(plan.apply)}. ${d.text}`,
      note: plan.left ? `Left out: ${plan.left}` : undefined,
      action: d.action,
      busy: d.busy,
      danger: d.danger,
      run: async () => {
        const results = await Promise.allSettled(plan.apply.map(call));
        const failed = plan.apply.flatMap((s, i) => {
          const r = results[i]!;
          return r.status === "rejected" ? [`${s.name} ${d.failed}: ${errorText(r.reason, app.machine)}.`] : [];
        });
        if (failed.length) app.say(failed.join(" "));
        done();
      },
    },
  });
}

/**
 * The bar over the list while ids are picked. Esc in the list or the bar lets
 * them go, and a session a filter, a search or a fold hides is let go too:
 * nothing is done to a session that cannot be seen.
 */
export function PickedBar(p: { ids: readonly string[]; set: Dispatch<StateUpdater<Picked>> }) {
  const app = useApp();
  const { sessions } = useAppPick("sessions");
  const picked = (sessions ?? []).filter((s) => p.ids.includes(s.id));
  const providers = useProviders();
  const [to, setTo] = useState("");
  const bar = useRef<HTMLDivElement>(null);
  const clear = () => p.set({ ids: [] });
  useEffect(() => {
    const rows = bar.current?.parentElement?.querySelectorAll<HTMLElement>(".tool-body .session-row");
    const shown = new Set([...(rows ?? [])].map((e) => e.dataset.key));
    if (rows && p.ids.some((id) => !shown.has(id))) p.set((was) => ({ ...was, ids: was.ids.filter((id) => shown.has(id)) }));
  });
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && (e.target as Element).closest?.(".session-row, .session-picked") && p.set({ ids: [] });
    document.addEventListener("keydown", esc);
    return () => document.removeEventListener("keydown", esc);
  }, []);
  if (picked.length === 0) return null;
  const toName = providerName(providers, to);
  const ending = endPlan(picked);
  const removing = removePlan(picked);
  const moving = to ? movePlan(picked, to, toName) : undefined;
  const end = (s: Session) => app.transport.call("sessions.end", { id: s.id });
  const n = (plan: Plan) => plural(plan.apply.length, "session");
  return (
    <div ref={bar} class="tool-bar session-picked" role="group" aria-label="Selected sessions">
      <span class="muted">{plural(picked.length, "session")} selected</span>
      <OwnerButton
        small
        variant="danger"
        disabledReason={ending.apply.length ? undefined : ending.left}
        onClick={() =>
          confirmEach(app, ending, { title: `End ${n(ending)}?`, text: `Each process stops and a running turn is lost. Its conversation can be resumed from Earlier.${queuedLost(ending.apply)}`, action: "End sessions", busy: "Ending...", danger: true, failed: "was not ended" }, end, clear)
        }
      >
        End...
      </OwnerButton>
      <OwnerButton
        small
        disabledReason={removing.apply.length ? undefined : removing.left}
        onClick={() => confirmEach(app, removing, { title: `Remove ${n(removing)} from the list?`, text: "Claude has exited in each. Its conversation can be resumed from Earlier.", action: "Remove", busy: "Removing...", failed: "was not removed" }, end, clear)}
      >
        Remove from list...
      </OwnerButton>
      {providers.length > 1 && (
        <>
          <Select label="Move to" value={to} options={[{ value: "", label: "Choose a provider" }, ...providers.map((x) => ({ value: x.id, label: x.name }))]} onInput={setTo} />
          <OwnerButton
            small
            disabledReason={whyHostCannot(app, "providers") ?? (!moving ? "Choose a provider" : moving.apply.length ? undefined : moving.left)}
            onClick={() =>
              moving &&
              confirmEach(
                app,
                moving,
                { title: `Move ${n(moving)} to ${toName}?`, text: "Each starts again there and resumes its conversation.", action: "Move sessions", busy: "Moving...", failed: "was not moved" },
                (s) => app.transport.call("sessions.moveTo", { id: s.id, provider: to }),
                clear,
              )
            }
          >
            Move...
          </OwnerButton>
        </>
      )}
      <Button small variant="link" onClick={clear}>
        Clear selection
      </Button>
    </div>
  );
}
