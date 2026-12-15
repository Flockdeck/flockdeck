// Several sessions picked in the desk's Sessions list, with Ctrl/Shift+click
// or Space and Shift+arrows, then ended, removed from the list or moved to
// another provider after one confirmation that names those left out.
import { button, isOff, mount, settled, until } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Session } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { confirmDialog } from "./fakedesk.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { pick, nonePicked } from "../src/sessions/pick.ts";
import { endPlan, movePlan, removePlan } from "../src/sessions/PickedBar.tsx";

const order = ["a", "b", "c", "d", "e"];

test("a pick turns one over, a run takes the rows from the last one picked, and Ctrl+Shift keeps the rest", () => {
  let p = pick(order, nonePicked, "b", {});
  assert.deepEqual(p, { ids: ["b"], anchor: "b" });
  p = pick(order, p, "d", { run: true });
  assert.deepEqual(p.ids, ["b", "c", "d"]);
  // A run again from the same anchor replaces the last one.
  assert.deepEqual(pick(order, p, "a", { run: true }).ids, ["a", "b"]);
  p = pick(order, { ids: ["e"], anchor: "a" }, "b", { run: true, add: true });
  assert.deepEqual(p.ids, ["a", "b", "e"]);
  assert.deepEqual(pick(order, p, "e", {}).ids, ["a", "b"], "picking one again lets it go");
  // Shift+arrow with nothing picked runs from the row it left.
  assert.deepEqual(pick(order, nonePicked, "c", { run: true, from: "b" }), { ids: ["b", "c"], anchor: "b" });
});

const session = (name: string, extra: Partial<Session> = {}): Session => ({ id: name, name, projectId: "p", checkout: "/o", state: "idle", stateSince: "", background: 0, filesTouched: [], ...extra }) as Session;

test("each action takes the picked sessions it fits and names the others with why", () => {
  const list = [session("Lead", { state: "working" }), session("Docs", { state: "exited" }), session("Bench", { provider: "loc" }), session("Old", { state: "exited" })];
  const end = endPlan(list);
  assert.deepEqual(end.apply.map((s) => s.name), ["Lead", "Bench"]);
  assert.equal(end.left, "Docs and Old have exited: remove them from the list instead.");
  const remove = removePlan(list);
  assert.deepEqual(remove.apply.map((s) => s.name), ["Docs", "Old"]);
  assert.equal(remove.left, "Lead and Bench still run: end them instead.");
  // A move waits for the turn to end, as Move back does: one in a turn, working or waiting on you, stays.
  const move = movePlan([...list, session("Ask", { state: "waiting" }), session("Out", { state: "limited" })], "loc", "Local");
  assert.deepEqual(move.apply.map((s) => s.name), ["Out"]);
  assert.equal(move.left, "Docs and Old have exited. Bench is on Local already. Lead and Ask are in a turn: they can move once their turns end.");
  assert.equal(movePlan([list[0]!], "anthropic", "Anthropic").left, "Lead is on Anthropic already.");
});

async function desk(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  for (const [name, state] of [["Lead", "working"], ["Docs", "waiting"], ["Gone", "exited"], ["Bench", "idle"]] as const) host.addSession(p.id, name, { state });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 4);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  const row = (name: string) => [...view.root.querySelectorAll<HTMLElement>(".session-row")].find((r) => r.querySelector(".list-title")!.textContent!.startsWith(name))!;
  const picked = () => [...view.root.querySelectorAll(".session-row.is-picked .list-title")].map((r) => r.firstChild!.textContent);
  const click = (name: string, mods: MouseEventInit = {}) => settled(() => row(name).dispatchEvent(new MouseEvent("click", { bubbles: true, ...mods })));
  const key = (name: string, k: string, shiftKey = false) => settled(() => row(name).dispatchEvent(new KeyboardEvent("keydown", { key: k, shiftKey, bubbles: true })));
  return { host, app, view, row, picked, click, key };
}

test("Ctrl+click and Shift+click pick rows with a count, End asks once for the running ones and names the exited one left out", async (t) => {
  const { host, app, view, picked, click } = await desk(t);
  await click("Lead", { ctrlKey: true });
  await click("Gone", { shiftKey: true });
  assert.deepEqual(picked(), ["Lead", "Docs", "Gone"]);
  assert.equal(app.activeTab(), undefined, "picking opens nothing");
  await until(() => view.root.textContent!.includes("3 sessions selected"));
  assert.ok(view.root.querySelector(".session-row.is-picked .sr")!.textContent === ", selected");

  await settled(() => button(view.root, "End...").click());
  const d = confirmDialog(app);
  assert.equal(d.title, "End 2 sessions?");
  assert.ok(d.text.startsWith("Lead and Docs. Each process stops and a running turn is lost."));
  assert.equal(d.note, "Left out: Gone has exited: remove it from the list instead.");
  await d.run();
  const ended = host.calls.filter((c) => c.method === "sessions.end").map((c) => c.params.id);
  assert.equal(ended.length, 2);
  assert.ok(host.sessions.every((s) => !ended.includes(s.id)) && host.sessions.some((s) => s.name === "Gone"));
  await until(() => !view.root.querySelector(".session-picked"));
});

test("Remove from list is off with the running ones named, and Move takes only those between turns", async (t) => {
  const { host, app, view, click } = await desk(t);
  await click("Lead", { ctrlKey: true });
  await click("Bench", { ctrlKey: true });
  await until(() => !!view.root.querySelector(".session-picked"));
  const remove = button(view.root, "Remove from list...");
  assert.ok(isOff(remove));
  assert.equal(remove.getAttribute("title"), "Lead and Bench still run: end them instead.");

  const to = view.root.querySelector<HTMLSelectElement>(".session-picked select")!;
  assert.ok(isOff(button(view.root, "Move...")), "a provider is chosen first");
  await settled(() => {
    to.value = "loc";
    to.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "Move...").click());
  const d = confirmDialog(app);
  assert.equal(d.title, "Move 1 session to Local?");
  assert.equal(d.text, "Bench. Each starts again there and resumes its conversation.");
  assert.equal(d.note, "Left out: Lead is in a turn: it can move once its turn ends.");
  await d.run();
  assert.deepEqual(
    host.calls.filter((c) => c.method === "sessions.moveTo").map((c) => [c.params.id, c.params.provider]),
    [[host.sessions.find((s) => s.name === "Bench")!.id, "loc"]],
  );
});

test("Space picks the focused row, Shift+arrow picks on from it, Esc lets them go, and a click still opens one", async (t) => {
  const { app, row, picked, key } = await desk(t);
  row("Lead").focus();
  await key("Lead", " ");
  assert.deepEqual(picked(), ["Lead"]);
  assert.equal(app.activeTab(), undefined);
  await key("Lead", "ArrowDown", true);
  await key("Docs", "ArrowDown", true);
  assert.deepEqual(picked(), ["Lead", "Docs", "Gone"]);
  await key("Gone", "Escape");
  assert.deepEqual(picked(), []);
  // A plain click opens the session, as before, and lets the picks go.
  await key("Bench", " ");
  await settled(() => row("Docs").click());
  assert.deepEqual(picked(), []);
  assert.equal(app.activeTab()?.kind, "session");
});

test("a pick a filter or a fold hides is let go, so End acts only on the sessions in view", async (t) => {
  const { host, app, view, picked, click } = await desk(t);
  // A fifth session brings the Show filter.
  host.emit("session.changed", host.addSession(host.projects[0]!.id, "Tests", { state: "working" }));
  await until(() => !!view.root.querySelector(".session-filter"));
  await click("Lead", { ctrlKey: true });
  await click("Docs", { ctrlKey: true });
  await until(() => view.root.textContent!.includes("2 sessions selected"));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".session-filter button")].find((b) => b.textContent!.startsWith("Waiting"))!.click());
  await until(() => view.root.textContent!.includes("1 session selected"));
  assert.deepEqual(picked(), ["Docs"]);
  await settled(() => button(view.root, "End...").click());
  assert.equal(confirmDialog(app).title, "End 1 session?");
  assert.ok(confirmDialog(app).text.startsWith("Docs. "));
  app.store.set({ dialog: undefined });
  // Folded away, the last one goes, and the bar with it.
  await settled(() => view.root.querySelector<HTMLButtonElement>(".session-fold")!.click());
  await until(() => !view.root.querySelector(".session-picked"));
});
