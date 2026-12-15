// An hour of a lead and five helpers, as the fake host plays it, with every
// notice, system notification and stale notice counted, on the desk and the
// phone. Each helper works six turns; two of them wait for a permission;
// after each of the first five its lead sends the next at once, and the last
// is its work done.
import "./dom.ts";
import { mock, test } from "node:test";
import assert from "node:assert/strict";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { settled, until } from "./dom.ts";

const minute = 60_000;
const pause = (ms: number) => new Promise((r) => setTimeout(r, ms));

interface Step {
  at: number;
  helper: number;
  patch: Partial<Session>;
  /** The lead's next message, at once after: no time for the hold. */
  thenWork?: boolean;
}

function hour(): Step[] {
  const steps: Step[] = [];
  for (let h = 0; h < 5; h++) {
    for (let k = 0; k < 6; k++) {
      const t0 = h * 2 * minute + k * 10 * minute;
      steps.push({ at: t0, helper: h, patch: { state: "working" } });
      if (k === 1 || k === 4) {
        steps.push({ at: t0 + 3 * minute, helper: h, patch: { state: "waiting", waitingFor: "permission" } });
        steps.push({ at: t0 + 3 * minute + 40_000, helper: h, patch: { state: "working" } });
      }
      steps.push({ at: t0 + 9 * minute, helper: h, patch: { state: "finished" }, thenWork: k < 5 });
    }
  }
  return steps.sort((a, b) => a.at - b.at);
}

export interface Counts {
  notices: number;
  alerts: number;
  /** Times a notice said a helper finished while it was at work again. */
  stale: number;
}

export async function playHour(t: { after: (f: () => unknown) => void }, width: number): Promise<Counts> {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "lead", { state: "idle" });
  const helpers = [0, 1, 2, 3, 4].map((i) => host.addSession(p.id, `helper-${i + 1}`, { state: "idle", parentId: lead.id, checkout: `/o-h${i}` }));
  mock.timers.enable({ apis: ["Date"], now: 0 });
  t.after(() => mock.timers.reset());
  const app = deskController(createClient(host.connect), memoryStorage(), width);
  t.after(() => app.dispose());
  let alerts = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (alerts++, true) };
  app.setNotify({ browser: true });
  // Long enough that the lead's next message, sent at once, always comes first.
  app.helperSettleMs = 1500;
  await until(() => app.state.sessions?.length === 6);
  let notices = 0;
  let stale = 0;
  let last = app.state.toast;
  const off = app.store.subscribe(() => {
    const st = app.state;
    if (st.toast === last) return;
    last = st.toast;
    if (!st.toast?.sessionId) return;
    notices++;
  });
  t.after(off);
  const working = (id: string) => app.state.sessions?.find((s) => s.id === id)?.state === "working";
  for (const step of hour()) {
    mock.timers.setTime(step.at);
    const id = helpers[step.helper]!.id;
    const before = notices;
    host.setSession(id, step.patch);
    if (step.thenWork) {
      await settled();
      host.setSession(id, { state: "working" });
    }
    await settled();
    // A wait is told at once, a helper done once the hold is over: waited
    // for, not timed, so a slow machine counts the same.
    if (step.patch.state === "waiting" || (step.patch.state === "finished" && !step.thenWork)) await until(() => notices > before);
    else await pause(20);
    // A finished notice that names a helper at work again.
    const shown = app.state.toast;
    if (shown && !shown.waiting && (shown.burst ?? [shown.sessionId]).some((x) => x && working(x))) stale++;
  }
  return { notices, alerts, stale };
}

for (const [where, width] of [["desk", 1440], ["phone", 390]] as const) {
  test(`an hour of five helpers on the ${where}: a notice for each wait and each helper done, none for a turn its lead goes on from`, { timeout: 60000 }, async (t) => {
    const c = await playHour(t, width);
    console.log(`noise ${where}: ${JSON.stringify(c)}`);
    assert.equal(c.stale, 0, "no notice says a helper finished while it works");
    assert.ok(c.notices <= 15, `${c.notices} notices for 10 waits and 5 helpers done`);
    assert.ok(c.alerts <= c.notices);
  });
}
