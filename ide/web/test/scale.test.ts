// Many sessions across projects: the Sessions list filters, searches, folds
// and nests helpers, ends finished sessions together; the team folds its
// ended helpers; and notices of sessions that wait or finish together join.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Helper, Session } from "../../proto/ts/proto.ts";
import { TeamTab, TeamTool } from "../src/team/TeamTab.tsx";
import { endable, filterOf, sessionMatches, stateCounts, stateGroups, withHelpers } from "../src/sessions/model.ts";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { tabTitle } from "../src/app/TabStrip.tsx";
import { foldFrom, teamRows, teamSummary, type Node } from "../src/team/model.ts";
import { burstMs, burstText, joinBurst, mayAlert } from "../src/notify/burst.ts";
import { nameList } from "../src/app/text.ts";

const session = (id: string, extra: Partial<Session> = {}): Session =>
  ({ id, name: id, projectId: "p", checkout: "/o", state: "idle", stateSince: "2026-12-12T00:00:00Z", background: 0, filesTouched: [], ...extra }) as Session;

test("the list's state filters, search and helper nesting", () => {
  const list = [session("a", { state: "waiting" }), session("b", { state: "working", parentId: "a" }), session("c", { state: "finished", parentId: "b" }), session("d", { state: "exited" }), session("e")];
  assert.deepEqual(list.map(filterOf), ["waiting", "working", "finished", "finished", undefined]);
  assert.deepEqual(stateCounts(list), { all: 5, waiting: 1, working: 1, finished: 2 });
  assert.ok(sessionMatches(session("Fix flags", { checkout: "/o-wt/fix" }), "flags FIX"));
  assert.ok(sessionMatches(session("x", { checkout: "/o-wt/fix" }), "fix"), "the folder counts");
  assert.ok(!sessionMatches(session("x"), "docs"));
  // Helpers after the session that started them, a step in each.
  assert.deepEqual(withHelpers([list[2]!, list[0]!, list[3]!, list[1]!]).map((r) => `${r.s.id}${r.depth}`), ["a0", "b1", "c2", "d0"]);
  // A helper whose parent is filtered out stays at the first step.
  assert.deepEqual(withHelpers([list[1]!]).map((r) => r.depth), [0]);
  assert.deepEqual(withHelpers([session("x", { parentId: "y" }), session("y", { parentId: "x" })]).map((r) => r.s.id).sort(), ["x", "y"]);
  // Each session's parent is read a few times, not once for every other session.
  let reads = 0;
  const many = Array.from({ length: 1000 }, (_, i) => {
    const parentId = i === 0 ? undefined : `s${Math.floor(i / 10)}`;
    return Object.defineProperty({ id: `s${i}` }, "parentId", { get: () => (reads++, parentId), enumerable: true }) as { id: string; parentId?: string };
  });
  assert.equal(withHelpers(many).length, 1000);
  assert.ok(reads < 5000, `${reads} reads of a parent for 1000 sessions`);
  // End finished ends turns that ended, and clears sessions whose Claude exited; not idle ones.
  assert.deepEqual(endable(list).map((s) => s.id), ["c", "d"]);
  assert.equal(nameList(["a", "b", "c", "d", "e"]), "a, b, c and 2 more");
  assert.equal(nameList(["a", "b"]), "a and b");
});

async function many(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const q = host.addProject("plum", "/p");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  host.addSession(p.id, "Docs", { state: "waiting", waitingFor: "question" });
  host.addSession(p.id, "fix-flag", { state: "finished", parentId: lead.id, checkout: "/o-fix" });
  host.addSession(q.id, "Moves", { state: "finished" });
  host.addSession(q.id, "Tests", { state: "working" });
  host.addSession(q.id, "Bench", { state: "idle" });
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage, 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 6 && (app.state.projects?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  const titles = () => [...view.root.querySelectorAll(".session-row .list-title")].map((r) => r.textContent);
  return { host, app, storage, view, titles };
}

test("with many sessions the list filters by state and by words, and ends finished ones together", { timeout: 30000 }, async (t) => {
  const { app, view, titles } = await many(t);
  await until(() => titles().length === 6);
  // The helper after the session that started it, a step in.
  assert.deepEqual(titles().slice(0, 3), ["Lead", "fix-flag", "Docs"]);
  assert.ok(view.root.querySelector<HTMLElement>("[data-key] .list-title")?.textContent === "Lead");
  await settled(() => button(view.root, "Waiting 1").click());
  assert.deepEqual(titles(), ["Docs"]);
  await settled(() => button(view.root, "Finished 2").click());
  assert.deepEqual(titles(), ["fix-flag", "Moves"]);
  await settled(() => button(view.root, "All 6").click());
  const field = view.root.querySelector<HTMLInputElement>(".session-filter input")!;
  await settled(() => {
    field.value = "mov";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.deepEqual(titles(), ["Moves"]);
  await settled(() => {
    field.value = "nothing here";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.match(view.root.textContent!, /No sessions match\./);
  await settled(() => {
    field.value = "";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => button(view.root, "End finished...").click());
  const dialog = app.store.get().dialog;
  assert.ok(dialog?.kind === "confirm");
  assert.equal(dialog.title, "End 2 finished sessions?");
  assert.match(dialog.text ?? "", /^fix-flag and Moves\./);
  await dialog.run();
  await until(() => !app.state.sessions!.some((s) => s.state === "finished"));
  assert.equal(app.state.sessions!.length, 4);
});

test("a project's sessions fold under its heading, which counts them, and stay folded", { timeout: 30000 }, async (t) => {
  const { app, view, titles, storage } = await many(t);
  await until(() => titles().length === 6);
  const head = () => [...view.root.querySelectorAll<HTMLButtonElement>(".session-fold")].find((b) => b.textContent!.includes("orchard"))!;
  assert.match(head().textContent!, /1 waiting, 3$/);
  await settled(() => head().click());
  assert.equal(head().getAttribute("aria-expanded"), "false");
  assert.deepEqual(titles(), ["Moves", "Tests", "Bench"]);
  view.unmount();
  const again = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => again.unmount());
  assert.equal(again.root.querySelectorAll(".session-row").length, 3, "folded in this window until unfolded");
  assert.ok(storage.getItem("flockdeck.sessionsFolded")?.includes("orchard") === false, "kept by project id, not name");
});

const node = (id: string, depth: number, extra: Partial<Node> = {}): Node => ({ id, name: id, state: "working", depth, unread: 0, finished: false, open: true, files: 0, checkout: "", worktrees: [], waitingOn: [], running: 0, holding: [], places: "", ...extra });

test("a team with many helpers folds a session's ended helpers into one row and says what they all do", () => {
  const gone = (id: string) => node(id, 1, { state: "exited", finished: true, open: false });
  const nodes = [node("lead", 0), gone("h1"), node("h2", 1, { state: "waiting" }), gone("h3"), gone("h4"), node("h5", 1), node("h6", 2)];
  const drawn = (open = new Set<string>()) => teamRows(nodes, open).map((r) => ("fold" in r ? `fold${r.fold.count}${r.fold.open ? "open" : ""}` : r.node.id));
  assert.equal(foldFrom, 3);
  // Running helpers keep their order; the ended ones fold after them.
  assert.deepEqual(drawn(), ["lead", "h2", "h5", "h6", "fold3"]);
  assert.deepEqual(drawn(new Set(["lead"])), ["lead", "h2", "h5", "h6", "h1", "h3", "h4", "fold3open"]);
  // Fewer than three are not folded, nor one with helpers of its own.
  assert.deepEqual(teamRows([node("lead", 0), gone("h1"), gone("h2")], new Set()).length, 3);
  assert.deepEqual(teamRows([node("lead", 0), gone("h1"), node("x", 2), gone("h2"), gone("h3")], new Set()).map((r) => ("fold" in r ? "fold" : r.node.id)), ["lead", "h1", "x", "h2", "h3"]);
  assert.equal(teamSummary(nodes), "6 helpers: 1 waiting, 2 working, 3 finished");
  // One that ended with no answer stopped, or failed: it is not counted as finished.
  assert.equal(teamSummary([...nodes, node("h7", 1, { state: "exited", open: false })]), "7 helpers: 1 waiting, 2 working, 3 finished, 1 stopped");
  assert.equal(teamSummary([node("lead", 0)]), "");
  // Every state is counted: one that may be stuck is not said to be working, one out of usage waits on the person, and one whose turn ended with no answer is idle.
  assert.equal(
    teamSummary([node("lead", 0), node("a", 1, { stuck: true }), node("b", 1, { state: "limited" }), node("c", 1, { state: "idle" }), node("d", 1, { state: "idle", finished: true })]),
    "4 helpers: 1 waiting, 1 may be stuck, 1 idle, 1 finished",
  );
});

test("notices moments apart join into one that names them, and a system notification shows once", () => {
  let b = joinBurst(undefined, "finished", { id: "a", name: "A" }, 0);
  b = joinBurst(b, "finished", { id: "b", name: "B" }, 1000);
  b = joinBurst(b, "finished", { id: "c", name: "C" }, 2000);
  assert.equal(burstText(b), "3 sessions have finished: A, B and C");
  assert.deepEqual(joinBurst(b, "waiting", { id: "d", name: "D" }, 2500).ids, ["d"], "another kind starts again");
  assert.deepEqual(joinBurst(b, "finished", { id: "d", name: "D" }, 2000 + burstMs).ids, ["d"], "and so does a quiet spell");
  assert.ok(mayAlert(undefined, 0));
  assert.ok(!mayAlert(0, burstMs - 1));
  assert.ok(mayAlert(0, burstMs));
});

test("helpers finishing together are one notice, one entry in Notifications, and one system notification", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const helpers = ["one", "two", "three"].map((n) => host.addSession(p.id, n, { state: "working", parentId: lead.id }));
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  app.helperSettleMs = 0;
  await until(() => (app.state.sessions?.length ?? 0) === 4);
  app.setNotify({ browser: true });
  for (const s of helpers) {
    host.setSession(s.id, { state: "finished" });
    await until(() => app.state.sessions!.find((x) => x.id === s.id)!.state === "finished");
  }
  assert.equal(app.state.toast?.text, "3 sessions have finished: one, two and three");
  assert.equal(app.state.toast?.sessionId, helpers[0]!.id);
  assert.equal(app.state.notices.filter((n) => n.text.includes("finished")).length, 1);
  assert.equal(shown, 1);
});

test("the Team window folds ended helpers into a row that shows them, and folds them again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const live = host.addSession(p.id, "live", { state: "working", parentId: lead.id });
  const helper = (sessionId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId: lead.id, name: sessionId, state: "working", finished: false, readByParent: true, ...patch });
  host.team = { helpers: [helper(live.id, { name: "live" }), ...["g1", "g2", "g3", "g4"].map((id) => helper(id, { state: "exited", finished: true }))], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTool, {})));
  t.after(() => view.unmount());
  const lines = () => [...view.root.querySelectorAll(".team-line")].map((b) => b.textContent);
  await until(() => lines().includes("4 ended helpers"));
  assert.deepEqual(lines(), ["Lead", "live", "4 ended helpers"]);
  assert.match(view.root.querySelector(".team-summary")!.textContent!, /^5 helpers: 1 working, 4 finished$/);
  await settled(() => button(view.root, "4 ended helpers").click());
  assert.deepEqual(lines(), ["Lead", "live", "g1", "g2", "g3", "g4", "Fold 4 ended helpers"]);
  await settled(() => button(view.root, "Fold 4 ended helpers").click());
  assert.equal(lines().length, 3);

  // An ended helper has no session to open: it is shown in the team tab, picked.
  await settled(() => button(view.root, "4 ended helpers").click());
  await settled(() => button(view.root, "g2").click());
  assert.equal(app.activeTab()?.kind, "team");
  const tab = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => tab.unmount());
  await until(() => !!tab.root.querySelector(".team-node[aria-pressed=true]"));
  assert.match(tab.root.querySelector(".team-node[aria-pressed=true]")!.textContent!, /^g2/);
  assert.equal(app.state.teamPick, undefined, "taken once");
});

test("End finished clears sessions whose Claude has exited too, and says which only leave the list", { timeout: 30000 }, async (t) => {
  const { host, app, view } = await many(t);
  const p = app.state.projects![0]!.id;
  host.emit("session.changed", host.addSession(p, "Gone", { state: "exited" }));
  await until(() => app.state.sessions!.length === 7);
  assert.deepEqual(endable(app.state.sessions!).map((s) => s.name).sort(), ["Gone", "Moves", "fix-flag"]);
  await until(() => !!button(view.root, "Finished 3"));
  await settled(() => button(view.root, "End finished...").click());
  const dialog = app.store.get().dialog;
  assert.ok(dialog?.kind === "confirm");
  assert.equal(dialog.title, "End 3 finished sessions?");
  assert.match(dialog.text ?? "", /Claude has already exited in 1 of them, which only leave the list\./);
  await dialog.run();
  await until(() => !app.state.sessions!.some((s) => s.state === "finished" || s.state === "exited"));
  assert.equal(app.state.sessions!.length, 4);
});

test("sessions that may be stuck are a group of their own after Waiting, and a project's heading counts them", { timeout: 30000 }, async (t) => {
  const list = [session("a", { state: "working" }), session("b", { state: "working", stuckSince: "2026-12-12T00:00:00Z" }), session("c", { state: "waiting" })];
  assert.deepEqual(stateGroups(list, [{ id: "p" }]).map((g) => `${g.state}:${g.list.map((s) => s.id)}`), ["waiting:c", "stuck:b", "working:a"]);

  const { host, app, view, titles } = await many(t);
  assert.equal(button(view.root, "All 6") && [...view.root.querySelectorAll("button")].some((b) => b.textContent!.startsWith("May be stuck")), false, "offered only while a session may be stuck");
  const lead = app.state.sessions!.find((s) => s.name === "Lead")!;
  host.setSession(lead.id, { stuckSince: new Date().toISOString() });
  const head = () => [...view.root.querySelectorAll<HTMLButtonElement>(".session-fold")].find((b) => b.textContent!.includes("orchard"))!;
  await until(() => /1 waiting, 1 may be stuck, 3$/.test(head().textContent!));
  await settled(() => button(view.root, "May be stuck 1").click());
  assert.deepEqual(titles(), ["Lead"]);
  await settled(() => button(view.root, "All 6").click());
  await settled(() => button(view.root, "State").click());
  assert.deepEqual([...view.root.querySelectorAll(".session-fold .grow")].map((x) => x.textContent), ["Waiting", "May be stuck", "Working", "Idle", "Finished"]);
});

test("a session's tab is marked when it waits, may be stuck or has exited, and only the first two want you", { timeout: 30000 }, async (t) => {
  const { host, app } = await many(t);
  const id = (name: string) => app.state.sessions!.find((s) => s.name === name)!.id;
  host.setSession(id("Lead"), { stuckSince: new Date().toISOString() });
  host.setSession(id("Bench"), { state: "exited" });
  await until(() => app.state.sessions!.some((s) => s.stuckSince) && app.state.sessions!.some((s) => s.state === "exited"));
  const marks = ["Docs", "Lead", "Bench", "Tests"].map((n) => tabTitle(app, { kind: "session", sessionId: id(n) }));
  assert.deepEqual(marks.map((m) => [m.mark, !!m.waiting]), [["waiting", true], ["may be stuck", true], ["exited", false], [undefined, false]]);
});
