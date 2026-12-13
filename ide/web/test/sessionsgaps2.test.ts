// The second pass over the Sessions list and Needs you: an earlier
// conversation read in a tab, how long each session has waited, Next session
// in the grouped order, one waiting count, Fold all, and Interrupt only when
// there is something to stop.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { ConversationTab, speakerChanges, usedLine } from "../src/sessions/Conversation.tsx";
import { SessionInfo, SessionTab } from "../src/sessions/SessionTab.tsx";
import { sessionMenu } from "../src/sessions/actions.ts";
import { keepGrouping } from "../src/sessions/grouping.ts";
import { listOrder, waitingCount } from "../src/sessions/model.ts";
import { tick, timersRunning } from "../src/app/now.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";

const turns = [
  { text: "Add a Retry button" },
  { claude: true, text: "I'll read the form.", tools: ["Read"] },
  { claude: true, tools: ["Edit"], text: "" },
  { claude: true, text: "Done." },
  { text: "Thanks" },
];

test("a conversation's messages are headed where the speaker changes, with the tools Claude used", () => {
  assert.deepEqual(speakerChanges(turns), [true, true, false, false, true]);
  assert.equal(usedLine(["Read", "Edit"]), "Used Read, Edit.");
  assert.equal(usedLine(undefined), "");
});

test("Read opens an earlier conversation in a tab, a page at a time, with Resume, Fork and Export", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.turns.set("c-old", turns);
  host.pageTurns = 3;
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled(() => app.switchProject(p.id));
  const list = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => list.unmount());
  await settled(() => button(list.root, "Earlier").click());
  await until(() => !!list.root.querySelector(".earlier"));
  await settled(() => button(list.root.querySelector(".earlier")!, "Read").click());
  assert.deepEqual(app.activeTab(), { kind: "conversation", projectId: p.id, conversationId: "c-old", title: "Upload form" });

  const view = await mount(h(App.Provider, { value: app }, h(ConversationTab, { projectId: p.id, conversationId: "c-old" })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 3);
  assert.equal(view.root.querySelector(".page-title")!.textContent, "Upload form");
  assert.deepEqual([...view.root.querySelectorAll(".conversation-who")].map((x) => x.textContent), ["You", "Claude"]);
  assert.equal(view.root.querySelector(".conversation-tools")!.textContent, "Used Read.");
  // The next page comes when asked for, and the last leaves nothing to ask.
  await settled(() => button(view.root, "More").click());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 5);
  assert.deepEqual([...view.root.querySelectorAll(".conversation-who")].map((x) => x.textContent), ["You", "Claude", "You"]);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "More"));
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.turns").map((c) => c.params.after), [undefined, 3]);

  await settled(() => button(view.root, "Fork").click());
  await until(() => host.calls.some((c) => c.method === "sessions.resume"));
  assert.equal(host.calls.find((c) => c.method === "sessions.resume")!.params.fork, true);
  await settled(() => button(view.root, "Resume").click());
  // Once a session holds it, the tab opens that session instead.
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Open session"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Resume"));
});

test("a conversation that is not stored says so in its tab", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ConversationTab, { projectId: p.id, conversationId: "none" })));
  t.after(() => view.unmount());
  await until(() => /not stored/.test(view.root.textContent!));
});

test("Session info's earlier conversations can be read, resumed, forked and exported", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionInfo, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  const row = view.root.querySelector<HTMLElement>("tbody tr")!;
  assert.deepEqual([...row.querySelectorAll("button")].map((b) => b.getAttribute("aria-label")), ["Read Upload form", "Resume Upload form", "Fork Upload form", "Export Upload form"]);
  await settled(() => button(row, "Read").click());
  assert.equal(app.activeTab()?.kind, "conversation");
});

test("views at the same pace share one timer, which stops with the last of them", () => {
  const before = timersRunning();
  const a = tick(12_345, () => {});
  const b = tick(12_345, () => {});
  assert.equal(timersRunning(), before + 1);
  a();
  assert.equal(timersRunning(), before + 1);
  b();
  assert.equal(timersRunning(), before);
});

test("a waiting session's row says how long it has waited", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Builder", { state: "waiting", waitingFor: "question", stateSince: new Date(Date.now() - 4 * 60_000).toISOString() });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".list-line.is-waiting"));
  assert.equal(view.root.querySelector(".list-line.is-waiting")!.textContent, "waiting: question, 4 min ago");
});

const session = (id: string, extra: Partial<Session>): Session =>
  ({ id, name: id, projectId: "p1", checkout: "/o", state: "idle", stateSince: "2026-12-13T10:00:00Z", ...extra }) as Session;

test("Next session goes through the list in its grouped order", { timeout: 20000 }, async (t) => {
  const list = [session("a", {}), session("b", { state: "waiting" }), session("c", { state: "working" })];
  assert.deepEqual(listOrder(list, [{ id: "p1" }], "project").map((s) => s.id), ["a", "b", "c"]);
  assert.deepEqual(listOrder(list, [{ id: "p1" }], "state").map((s) => s.id), ["b", "c", "a"]);
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Idle");
  const waits = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question" });
  const storage = memoryStorage();
  keepGrouping(storage, "state");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 2);
  await settled(() => app.switchProject(p.id));
  await settled(() => app.nextSession(1));
  assert.deepEqual(app.activeTab(), { kind: "session", sessionId: waits.id });
});

test("one waiting count: Next waiting counts a closed project's session too, and reaches it once no open one waits", { timeout: 20000 }, async (t) => {
  assert.equal(waitingCount(undefined), 0);
  assert.equal(waitingCount([{ state: "waiting" }, { state: "idle" }, { state: "waiting" }]), 2);
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Builder", { state: "working" });
  host.addSession("closed", "Elsewhere", { state: "waiting", waitingFor: "question" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 2);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => /^Next waiting 1/.test(b.textContent!)));
  await settled(() => app.nextWaiting(1));
  await until(() => host.calls.some((c) => c.method === "projects.closed") && !!app.state.toast);
  assert.match(app.state.toast!.text, /Elsewhere/);
});

test("Fold all folds every group and Unfold all opens them again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  for (const name of ["One", "Two", "Three"]) host.addSession(a.id, name);
  for (const name of ["Four", "Five"]) host.addSession(b.id, name);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 5 && app.state.projects?.length === 2);
  await settled(() => app.switchProject(a.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".session-row").length === 5);
  await settled(() => button(view.root, "Fold all").click());
  assert.equal(view.root.querySelectorAll(".session-row").length, 0);
  assert.deepEqual([...view.root.querySelectorAll(".session-fold")].map((x) => x.getAttribute("aria-expanded")), ["false", "false"]);
  await settled(() => button(view.root, "Unfold all").click());
  assert.equal(view.root.querySelectorAll(".session-row").length, 5);
});

test("Interrupt is dimmed with a reason while Claude is not working, in the header and the menu", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Builder");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  const interrupt = () => button(view.root, "Interrupt");
  await until(() => !!view.root.querySelector(".session-head"));
  assert.equal(interrupt().getAttribute("aria-disabled"), "true");
  assert.equal(interrupt().title, "Claude is not working");
  assert.ok(sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Interrupt")!.disabled);
  host.setSession(s.id, { state: "working" });
  await until(() => interrupt().getAttribute("aria-disabled") === null);
  assert.ok(!sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Interrupt")!.disabled);
});
