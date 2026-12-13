// Gaps found in the pass over the Sessions list and Needs you: many sessions
// grouped by state, a filter that knows the project, a waiting card that
// says where the session works, a restart that says what it loses, and a
// page title that counts who waits.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { NeedsYou, SessionsTool, whereLine } from "../src/sessions/Sessions.tsx";
import { sessionMatches, stateGroups } from "../src/sessions/model.ts";
import { restartText } from "../src/sessions/actions.ts";
import { followTitle, titleFor } from "../src/app/favicon.ts";
import { createStore } from "../src/app/store.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";

const session = (id: string, extra: Partial<Session>): Session =>
  ({ id, name: id, projectId: "p1", checkout: "/o", state: "idle", stateSince: "2026-12-13T10:00:00Z", ...extra }) as Session;

test("grouped by state, what needs you comes first, longest waiting first, pinned first, and closed projects are left out", () => {
  const list = [
    session("idle", {}),
    session("late", { state: "waiting", stateSince: "2026-12-13T10:05:00Z" }),
    session("early", { state: "waiting", stateSince: "2026-12-13T10:01:00Z" }),
    session("busy", { state: "working" }),
    session("pinned", { state: "working", pinned: true }),
    session("done", { state: "exited" }),
    session("unknown", { state: "unknown" }),
    session("closed", { state: "waiting", projectId: "gone" }),
  ];
  const groups = stateGroups(list, [{ id: "p1" }]);
  assert.deepEqual(
    groups.map((g) => [g.state, g.list.map((s) => s.id)]),
    [
      ["waiting", ["early", "late"]],
      ["working", ["pinned", "busy"]],
      ["idle", ["idle", "unknown"]],
      ["finished", ["done"]],
    ],
  );
});

test("the session filter matches the project's name, and a row names its project only where it adds something", () => {
  const s = session("Fix login", { checkout: "/work/orchard-fix" });
  assert.ok(sessionMatches(s, "orchard", "orchard"));
  assert.ok(!sessionMatches(s, "lemons", "orchard"));
  assert.ok(sessionMatches(s, "fix lemons", "lemons"));
  assert.equal(whereLine("orchard", "orchard-fix"), "orchard, orchard-fix");
  assert.equal(whereLine("orchard", "orchard"), "orchard");
  assert.equal(whereLine(undefined, "orchard-fix"), "orchard-fix");
});

test("Group by State lists every open project's sessions under their state, names each row's project, and is kept", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  host.addSession(a.id, "Fix login", { state: "waiting", waitingFor: "question" });
  host.addSession(b.id, "Docs", { state: "working" });
  host.addSession(b.id, "Tests", { state: "waiting", waitingFor: "plan" });
  for (const name of ["Lint", "Release"]) host.addSession(a.id, name);
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) >= 5 && (app.state.projects?.length ?? 0) >= 2);
  await settled(() => app.switchProject(a.id));
  const show = async () => {
    const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
    t.after(() => view.unmount());
    await until(() => view.root.querySelectorAll(".session-row").length === 5);
    return view;
  };
  const heads = (root: Element) => [...root.querySelectorAll(".session-fold .grow")].map((x) => x.textContent);
  const view = await show();
  assert.deepEqual(heads(view.root), ["orchard", "lemons"]);
  const byState = [...view.root.querySelectorAll<HTMLButtonElement>('[aria-label="Group by"] button')].find((x) => x.textContent === "State")!;
  await settled(() => byState.click());
  assert.deepEqual(heads(view.root), ["Waiting", "Working", "Idle"]);
  const rows = [...view.root.querySelectorAll(".session-row")].map((r) => r.querySelector(".list-title")!.textContent + ": " + r.querySelectorAll(".list-line")[0]!.textContent);
  assert.deepEqual(rows.slice(0, 3), ["Fix login: orchard", "Tests: lemons", "Docs: lemons"]);
  // A state's heading does not count its waiting sessions again.
  assert.equal(view.root.querySelector(".session-group-count")!.textContent, "2");
  // Filtering by a project's name keeps that project's sessions.
  const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Filter sessions")!;
  const field = window.document.getElementById(label.getAttribute("for")!) as unknown as HTMLInputElement;
  await settled(() => {
    field.value = "lemons";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.deepEqual([...view.root.querySelectorAll(".session-row .list-title")].map((x) => x.textContent), ["Tests", "Docs"]);
  view.unmount();
  const again = await show();
  assert.deepEqual(heads(again.root), ["Waiting", "Working", "Idle"], "the grouping is kept in this window");
});

test("Needs you says which project and folder each waiting session works in", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  host.addSession(a.id, "Session 1", { state: "waiting", waitingFor: "question", checkout: "/work/orchard-wt/session-1" });
  host.addSession(b.id, "Session 1", { state: "waiting", waitingFor: "plan" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2 && (app.state.projects?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(NeedsYou, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".card").length === 2);
  const where = [...view.root.querySelectorAll(".card")].map((c) => c.querySelector(".needs-line")!.textContent);
  assert.deepEqual(where.sort(), ["lemons", "orchard, session-1"]);
});

test("restarting a session says what it loses: an unanswered question when it waits, the turn when it works", () => {
  assert.match(restartText({ state: "waiting" }), /^Claude is waiting for your answer\. The question goes unanswered/);
  assert.match(restartText({ state: "working" }), /^Claude is working\./);
});

test("the page's title starts with how many sessions wait, for a browser tab or window list", () => {
  assert.equal(titleFor(undefined), "Flockdeck");
  assert.equal(titleFor([{ state: "working" }]), "Flockdeck");
  assert.equal(titleFor([{ state: "waiting" }, { state: "idle" }, { state: "waiting" }]), "(2) Flockdeck");
  const store = createStore<{ sessions: { state: Session["state"] }[] | undefined }>({ sessions: undefined });
  const doc = { title: "Flockdeck" };
  const off = followTitle(store, doc);
  store.set({ sessions: [{ state: "waiting" }] });
  assert.equal(doc.title, "(1) Flockdeck");
  store.set({ sessions: [{ state: "idle" }] });
  assert.equal(doc.title, "Flockdeck");
  off();
  store.set({ sessions: [{ state: "waiting" }] });
  assert.equal(doc.title, "Flockdeck", "not once stopped");
});
